//
//  installer_desktop.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type desktopRepo struct {
	site, component string
	list, keyURL    string
	fingerprint     string
}

var microsoftRepo = desktopRepo{
	site:        "https://packages.microsoft.com/repos/code",
	component:   "main",
	list:        "minted-rice-vscode",
	keyURL:      "https://packages.microsoft.com/keys/microsoft.asc",
	fingerprint: "BC528686B50D79E339D3721CEB3E94ADBE1229CF",
}

var spotifyRepo = desktopRepo{
	site:        "https://repository.spotify.com",
	component:   "non-free",
	list:        "spotify",
	keyURL:      "https://download.spotify.com/debian/pubkey_5384CE82BA52C83A.asc",
	fingerprint: "E1096BCBFF6D418796DE78515384CE82BA52C83A",
}

// SetUpVSCode installs Microsoft's standalone .deb before enabling APT updates.
func SetUpVSCode(wiz *Wizard) error {
	arch, err := query("dpkg", "--print-architecture")
	if err != nil {
		return err
	}
	arch = strings.TrimSpace(arch)
	build := map[string]string{
		"amd64": "x64",
		"arm64": "arm64",
		"armhf": "armhf",
	}[arch]
	if build == "" {
		return fmt.Errorf(
			"VS Code does not publish a Debian package for %s",
			arch,
		)
	}
	if err := requirePackage("code"); err != nil {
		return err
	}
	if err := prepareOptPayload(wiz, "code", "code"); err != nil {
		return err
	}
	if !desktopAppInstalled("code", "code") {
		dir, cleanup, err := installerTempDir()
		if err != nil {
			return err
		}
		defer cleanup()
		deb := filepath.Join(dir, "code.deb")
		url := "https://update.code.visualstudio.com/latest/linux-deb-" +
			build + "/stable"
		if err := downloadVendorFile(url, deb); err != nil {
			return err
		}
		if err := wiz.askSudo(); err != nil {
			return err
		}
		if err := capturePackageDebconf([]string{"code"}); err != nil {
			return err
		}
		preseed := sudo("debconf-set-selections")
		preseed.Stdin = strings.NewReader(
			"code code/add-microsoft-repo boolean true\n",
		)
		if err := run(preseed); err != nil {
			return err
		}
		if err := installVendorDeb("code", arch, deb); err != nil {
			return err
		}
	}

	// Existing installations may have opted out of the vendor repository.
	_, err = microsoftRepo.ensure(wiz, arch)
	return err
}

// SetUpSpotify uses Spotify's signed APT index to select the standalone .deb.
func SetUpSpotify(wiz *Wizard) error {
	arch, err := query("dpkg", "--print-architecture")
	if err != nil {
		return err
	}
	arch = strings.TrimSpace(arch)
	if arch != "amd64" {
		return fmt.Errorf(
			"the Spotify desktop client requires amd64; this machine uses %s",
			arch,
		)
	}
	if err := requirePackage("spotify-client"); err != nil {
		return err
	}
	source, err := spotifyRepo.ensure(wiz, arch)
	if err != nil {
		return err
	}
	if err := prepareOptPayload(
		wiz, "spotify-client", "spotify",
	); err != nil {
		return err
	}
	if desktopAppInstalled("spotify-client", "spotify") {
		return nil
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	options := []string{
		"-o",
		"Dir::Etc::sourcelist=" + source,
		"-o",
		"Dir::Etc::sourceparts=-",
	}
	if err := refreshDesktopRepo(source); err != nil {
		return err
	}
	dir, cleanup, err := installerTempDir()
	if err != nil {
		return err
	}
	defer cleanup()

	download := exec.Command(
		"apt-get",
		append(options, "download", "spotify-client")...)
	download.Dir = dir
	if err := run(download); err != nil {
		return err
	}
	deb := filepath.Join(dir, "spotify-client_*.deb")
	matches, err := filepath.Glob(deb)
	if err != nil || len(matches) != 1 {
		return fmt.Errorf("expected one Spotify .deb in %s", dir)
	}
	deb = matches[0]
	return installVendorDeb("spotify-client", arch, deb)
}

// An interrupted install can leave a dpkg status entry without the binary.
func desktopAppInstalled(pkg, name string) bool {
	if !installed(pkg) {
		return false
	}
	info, err := os.Stat(filepath.Join("/usr/share", name, name))
	return err == nil && info.Mode().IsRegular() &&
		info.Mode().Perm()&0111 != 0
}

// Reuse vendor-managed sources to avoid duplicate entries or conflicting keys.
func (repo desktopRepo) ensure(wiz *Wizard, arch string) (string, error) {
	indexes, err := query(
		"apt-get",
		"indextargets",
		"--no-release-info",
		"--format",
		"$(SITE) $(RELEASE) $(COMPONENT) $(ARCHITECTURE) $(SOURCESENTRY)",
		"Identifier: Packages",
	)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(indexes) {
		fields := strings.Fields(line)
		if len(fields) == 5 &&
			strings.TrimSuffix(fields[0], "/") == repo.site &&
			fields[1] == "stable" &&
			fields[2] == repo.component &&
			fields[3] == arch {
			path, line, _ := strings.Cut(fields[4], ":")
			n, err := strconv.Atoi(line)
			if err != nil {
				return "", fmt.Errorf(
					"unexpected APT source location %q",
					fields[4],
				)
			}
			return path, repo.checkSourceKey(wiz, path, n, arch)
		}
	}

	list := filepath.Join("/etc/apt/sources.list.d", repo.list+".list")
	current, err := readFile(list)
	if err != nil {
		return "", err
	}
	key := repo.keyPath()
	if err := repo.installKey(wiz, key); err != nil {
		return "", err
	}
	if current != "" && !strings.HasSuffix(current, "\n") {
		current += "\n"
	}
	return list, run(sudoWrite(list, current+repo.entry(arch)))
}

func (repo desktopRepo) keyPath() string {
	return filepath.Join(
		"/etc/apt/keyrings",
		repo.list+"-"+repo.fingerprint+".asc",
	)
}

func (repo desktopRepo) entry(arch string) string {
	return fmt.Sprintf(
		"deb [arch=%s signed-by=%s] %s stable %s\n",
		arch,
		repo.keyPath(),
		repo.site,
		repo.component,
	)
}

func (repo desktopRepo) checkSourceKey(
	wiz *Wizard,
	path string,
	line int,
	arch string,
) error {
	content, err := readFile(path)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(content, "\n")
	if line < 1 || line > len(lines) {
		return fmt.Errorf("invalid source line %d in %s", line, path)
	}
	entry := lines[line-1]
	deb822 := filepath.Ext(path) == ".sources"
	if deb822 {
		// indextargets identifies the first line of the deb822 stanza.
		for _, part := range lines[line:] {
			if strings.TrimSpace(part) == "" {
				break
			}
			entry += part
		}
	}

	keys := []string{repo.keyPath()}
	if repo == microsoftRepo {
		keys = append(keys, "/usr/share/keyrings/microsoft.gpg")
	}
	if key := sourceSigningKey(entry, deb822); slices.Contains(keys, key) {
		if repo.hasKey(key) {
			return nil
		}
		return repo.installKey(wiz, key)
	}

	// Legacy sources use APT's global keyring. Repair missing keys with a
	// repository-scoped key.
	if strings.Join(
		strings.Fields(entry),
		" ",
	) == "deb "+repo.site+" stable "+repo.component {
		prefix := "spotify"
		if repo == microsoftRepo {
			prefix = "microsoft"
		}
		paths, err := filepath.Glob(
			"/etc/apt/trusted.gpg.d/" + prefix + "*.gpg",
		)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(paths, repo.hasKey) {
			return nil
		}
		if err := repo.installKey(wiz, repo.keyPath()); err != nil {
			return err
		}
		lines[line-1] = repo.entry(arch)
		return run(sudoWrite(path, strings.Join(lines, "")))
	}

	// Let APT verify administrator-managed and embedded keys.
	if err := wiz.askSudo(); err != nil {
		return err
	}
	return refreshDesktopRepo(path)
}

func sourceSigningKey(entry string, deb822 bool) string {
	if deb822 {
		var value, field string
		for line := range strings.Lines(entry) {
			if strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, " ") ||
				strings.HasPrefix(line, "\t") {
				if strings.EqualFold(field, "Signed-By") {
					value = strings.TrimSpace(
						value + " " + strings.TrimSpace(
							line,
						),
					)
				}
				continue
			}
			var rest string
			field, rest, _ = strings.Cut(line, ":")
			if strings.EqualFold(field, "Signed-By") {
				value = strings.TrimSpace(rest)
			}
		}
		return value
	}
	line, _, _ := strings.Cut(entry, "#")
	prefix, options, ok := strings.Cut(line, "[")
	if !ok || strings.TrimSpace(prefix) != "deb" {
		return ""
	}
	options, _, ok = strings.Cut(options, "]")
	if ok {
		for _, option := range strings.Fields(options) {
			field, value, _ := strings.Cut(option, "=")
			if strings.EqualFold(field, "signed-by") {
				return value
			}
		}
	}
	return ""
}

func refreshDesktopRepo(source string) error {
	// Updating one repository must not discard other repositories' indexes.
	return aptGet(
		"-o",
		"Dir::Etc::sourcelist="+source,
		"-o",
		"Dir::Etc::sourceparts=-",
		"-o",
		"APT::Get::List-Cleanup=false",
		"-o",
		"APT::Update::Error-Mode=any",
		"update",
	)
}

func (repo desktopRepo) hasKey(path string) bool {
	info, err := query(
		"gpg",
		"--no-options",
		"--batch",
		"--homedir",
		"/",
		"--no-keyring",
		"--trust-model",
		"always",
		"--with-colons",
		"--show-keys",
		path,
	)
	if err != nil {
		return false
	}
	var primary []string
	pub := false
	for line := range strings.Lines(info) {
		fields := strings.Split(strings.TrimSpace(line), ":")
		switch fields[0] {
		case "pub":
			if len(fields) < 2 || fields[1] == "r" ||
				fields[1] == "e" {
				return false
			}
			pub = true
		case "fpr":
			if pub && len(fields) > 9 {
				primary = append(primary, fields[9])
				pub = false
			}
		}
	}
	return slices.Equal(primary, []string{repo.fingerprint})
}

func (repo desktopRepo) installKey(wiz *Wizard, key string) error {
	dir, cleanup, err := installerTempDir()
	if err != nil {
		return err
	}
	defer cleanup()
	file := filepath.Join(dir, "signing-key.asc")
	if err := downloadVendorFile(repo.keyURL, file); err != nil {
		return err
	}
	if !repo.hasKey(file) {
		return fmt.Errorf("unexpected signing key from %s", repo.keyURL)
	}
	if filepath.Ext(key) == ".gpg" {
		binary := filepath.Join(dir, "signing-key.gpg")
		if err := run(exec.Command(
			"gpg", "--no-options", "--batch", "--homedir", dir,
			"--dearmor", "-o", binary, file,
		)); err != nil {
			return err
		}
		file = binary
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	if err := ensureParents(key, true); err != nil {
		return err
	}
	if err := capturePath(key, true); err != nil {
		return err
	}
	return run(sudo("install", "-D", "-m", "0644", file, key))
}

func installerTempDir() (string, func(), error) {
	dir, err := os.MkdirTemp("", "minted-rice-installer-")
	return dir, func() { os.RemoveAll(dir) }, err
}

func downloadVendorFile(url, path string) error {
	return run(
		exec.Command(
			"wget",
			"--https-only",
			"--no-verbose",
			"-O",
			path,
			url,
		),
	)
}

func verifyFileSHA256(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", digest.Sum(nil)) != want {
		return fmt.Errorf("SHA-256 mismatch for %s", path)
	}
	return nil
}

func installVendorDeb(pkg, arch, deb string) error {
	name, err := query("dpkg-deb", "-f", deb, "Package")
	if err != nil {
		return err
	}
	target, err := query("dpkg-deb", "-f", deb, "Architecture")
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) != pkg || strings.TrimSpace(target) != arch {
		return fmt.Errorf(
			"%s is not the expected %s package for %s",
			deb,
			pkg,
			arch,
		)
	}
	// APT supplies dependencies for the standalone dpkg install.
	for _, field := range []string{"Pre-Depends", "Depends"} {
		deps, err := query("dpkg-deb", "-f", deb, field)
		if err != nil {
			return err
		}
		if deps = strings.TrimSpace(deps); deps == "" {
			continue
		}
		args := []string{
			"--no-remove",
			"--no-install-recommends",
			"--mark-auto",
			"satisfy",
			deps,
		}
		plan, err := simulate(args...)
		if err != nil {
			if err := aptGet("update"); err != nil {
				return err
			}
			if plan, err = simulate(args...); err != nil {
				return err
			}
		}
		if len(plan.installed) > 0 {
			if err := aptGet(args...); err != nil {
				return err
			}
		}
	}
	if err := captureVendorFiles(pkg, deb); err != nil {
		return err
	}
	if err := recordPackagePlan(
		aptPlan{installed: []string{pkg}}, nil, deb,
	); err != nil {
		return err
	}
	return run(
		sudo(
			"env",
			"DEBIAN_FRONTEND=noninteractive",
			"dpkg",
			"-i",
			deb,
		),
	)
}
