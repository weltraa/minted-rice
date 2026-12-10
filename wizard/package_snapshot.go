// Minted Rice · MIT License.
package wizard

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type ubuntuPocket struct {
	suite, component, indexArch string
}

var pocketName = regexp.MustCompile("^[a-z0-9][a-z0-9-]*$")

func upstreamVersion(version string) string {
	if i := strings.LastIndexByte(version, '-'); i >= 0 {
		return version[:i]
	}
	return version
}

// Use a known Ubuntu pocket for the same upstream release. Mint and PPAs
// also ship packages with the same names as Ubuntu's packages.
func findUbuntuPocket(base, arch, version string) (ubuntuPocket, error) {
	list, err := query("apt-cache", "madison", base+":"+arch)
	if err != nil {
		return ubuntuPocket{}, err
	}
	for line := range strings.Lines(list) {
		fields := strings.Split(line, "|")
		if len(fields) != 3 || upstreamVersion(version) !=
			upstreamVersion(strings.TrimSpace(fields[1])) {
			continue
		}
		source := strings.Fields(fields[2])
		if len(source) != 4 || source[3] != "Packages" {
			continue
		}
		u, err := url.Parse(source[0])
		if err != nil || strings.TrimRight(u.Path, "/") != "/ubuntu" {
			continue
		}
		host := u.Hostname()
		if host != "archive.ubuntu.com" &&
			host != "security.ubuntu.com" &&
			!strings.HasSuffix(host, ".archive.ubuntu.com") {
			continue
		}
		suite, component, ok := strings.Cut(source[1], "/")
		if ok && pocketName.MatchString(suite) &&
			pocketName.MatchString(component) &&
			pocketName.MatchString(source[2]) &&
			(arch == "all" || arch == source[2]) {
			return ubuntuPocket{suite, component, source[2]}, nil
		}
	}
	return ubuntuPocket{}, fmt.Errorf("%w: no matching Ubuntu pocket",
		errArchiveUnavailable)
}

// A later reinstall may have used a cached package; take the oldest
// surviving install or upgrade record for this exact version.
func packageInstallTime(base, arch, version string) (time.Time, error) {
	logs, err := filepath.Glob("/var/log/dpkg.log*")
	if err != nil {
		return time.Time{}, err
	}
	var earliest time.Time
	for _, path := range logs {
		stamp, err := scanInstallLog(path, base+":"+arch, version)
		if err != nil {
			return time.Time{}, err
		}
		if !stamp.IsZero() &&
			(earliest.IsZero() || stamp.Before(earliest)) {
			earliest = stamp
		}
	}
	if earliest.IsZero() {
		return earliest, fmt.Errorf("%w: no dpkg install date",
			errArchiveUnavailable)
	}
	return earliest.UTC(), nil
}

func scanInstallLog(path, pkg, version string) (time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsPermission(err) || os.IsNotExist(err) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	defer f.Close()
	var reader io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return time.Time{}, err
		}
		defer gz.Close()
		reader = gz
	}
	s := bufio.NewScanner(reader)
	for s.Scan() {
		v := strings.Fields(s.Text())
		if len(v) != 6 || v[3] != pkg || v[5] != version ||
			(v[2] != "upgrade" && v[2] != "install") {
			continue
		}
		return time.ParseInLocation(
			time.DateTime, v[0]+" "+v[1], time.Local,
		)
	}
	return time.Time{}, s.Err()
}

const snapshotConfig = `
Dir::Etc "/dev/null";
Dir::Etc::parts "-";
Dir::Etc::main "-";
Dir::Etc::sourceparts "-";
Dir::State::status "/dev/null";
Dir::Cache::pkgcache "";
Dir::Cache::srcpkgcache "";
Acquire::Languages "none";
Acquire::Retries "1";
Acquire::https::Timeout "15";
APT::Update::Error-Mode "any";
`

func snapshotCommand(
	ctx context.Context, cache, dest, name string, args ...string,
) *exec.Cmd {
	source := filepath.Join(cache, "ubuntu.list")
	options := []string{
		"-o", "Dir::State::lists=" + filepath.Join(cache, "lists"),
		"-o", "Dir::Cache=" + cache,
		"-o", "Dir::Log=" + cache,
		"-o", "Dir::Etc::sourcelist=" + source,
	}
	cmd := exec.CommandContext(ctx, name, append(options, args...)...)
	cmd.Dir = dest
	cmd.Env = append(os.Environ(), "LC_ALL=C",
		"APT_CONFIG="+filepath.Join(cache, "apt.conf"))
	return cmd
}

func snapshotRun(cache, dest, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := run(snapshotCommand(ctx, cache, dest, name, args...))
	if err == nil {
		return nil
	}
	for _, problem := range []string{
		"No space left on device", "Permission denied",
		"Read-only file system", "Input/output error",
	} {
		if strings.Contains(err.Error(), problem) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", errArchiveUnavailable, err)
}

// Ubuntu's live pool can still hold a file after its version leaves the
// current index. Trust its bytes only against the signed historical index.
func snapshotPoolFile(
	cache, dest, base, arch, version string,
) (string, error) {
	pkg := base + ":" + arch + "=" + version
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := snapshotCommand(ctx, cache, dest, "apt-cache", "show", pkg)
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: snapshot has no record for %s",
			errArchiveUnavailable, pkg)
	}
	rows, err := parseStanzas(strings.NewReader(string(data)))
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r["Package"] != base || r["Architecture"] != arch ||
			r["Version"] != version {
			continue
		}
		path, hash := r["Filename"], r["SHA256"]
		digest, err := hex.DecodeString(hash)
		if !fs.ValidPath(path) || !strings.HasPrefix(path, "pool/") ||
			!strings.HasSuffix(path, ".deb") ||
			strings.ContainsAny(path, "%?#\\") ||
			err != nil || len(digest) != 32 {
			return "", errors.New("invalid signed package record")
		}
		u := url.URL{Scheme: "https", Host: "archive.ubuntu.com",
			Path: "/ubuntu/" + path}
		file := filepath.Join(dest, "pool.deb")
		err = snapshotRun(cache, dest, "/usr/lib/apt/apt-helper",
			"-o", "Acquire::https::AllowRedirect=false",
			"download-file", u.String(), file, "SHA256:"+hash)
		if err != nil {
			return "", err
		}
		if !matchesPackage(file, base, arch, version) {
			return "", errors.New("unexpected Ubuntu pool package")
		}
		return file, nil
	}
	return "", fmt.Errorf("%w: missing snapshot record for %s",
		errArchiveUnavailable, pkg)
}

func recoverUbuntuArchive(
	work, temp, base, arch, version string,
) (string, error) {
	p, err := findUbuntuPocket(base, arch, version)
	if err != nil {
		return "", err
	}
	stamp, err := packageInstallTime(base, arch, version)
	if err != nil {
		return "", err
	}
	// Packages often come from the same installation transaction.
	cache := filepath.Join(work, stamp.Format(time.DateOnly),
		p.suite, p.component, p.indexArch)
	failed := filepath.Join(cache, "unavailable")
	if reason, err := os.ReadFile(failed); err == nil {
		return "", fmt.Errorf("%w: %s", errArchiveUnavailable, reason)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	ready := filepath.Join(cache, "ready")
	if _, err := os.Stat(ready); os.IsNotExist(err) {
		lists := filepath.Join(cache, "lists", "partial")
		if err := os.MkdirAll(lists, 0700); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(cache, "apt.conf"),
			[]byte(snapshotConfig), 0600); err != nil {
			return "", err
		}
		const key = "/usr/share/keyrings/ubuntu-archive-keyring.gpg"
		const service = "https://snapshot.ubuntu.com/ubuntu/"
		uri := service + stamp.Format("20060102T150405Z")
		source := fmt.Sprintf(
			"deb [arch=%s signed-by=%s] %s/ %s %s\n",
			p.indexArch, key, uri, p.suite, p.component,
		)
		if err := os.WriteFile(filepath.Join(cache, "ubuntu.list"),
			[]byte(source), 0600); err != nil {
			return "", err
		}
		err = snapshotRun(cache, temp, "apt-get", "update")
		if err != nil {
			if errors.Is(err, errArchiveUnavailable) {
				msg := []byte(err.Error())
				e := os.WriteFile(failed, msg, 0600)
				if e != nil {
					return "", e
				}
			}
			return "", err
		}
		if err := os.WriteFile(ready, nil, 0600); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	dest, err := os.MkdirTemp(temp, "snapshot-")
	if err != nil {
		return "", err
	}
	pkg := base + ":" + arch + "=" + version
	err = snapshotRun(cache, dest, "apt-get", "download", pkg)
	if errors.Is(err, errArchiveUnavailable) {
		return snapshotPoolFile(cache, dest, base, arch, version)
	}
	if err != nil {
		return "", err
	}
	files, err := filepath.Glob(filepath.Join(dest, "*.deb"))
	if err != nil {
		return "", err
	}
	if len(files) != 1 || !matchesPackage(files[0], base, arch, version) {
		return "", errors.New("unexpected Ubuntu snapshot package")
	}
	return files[0], nil
}
