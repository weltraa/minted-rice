// Minted Rice Wizard · MIT License.
package wizard

import (
	"archive/tar"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type packageBefore struct {
	Name, Version, Arch, Status, Want string
	Auto, Changed                     bool
	Archive                           string // SHA-256 archive basename
}

func requirePackage(name string) error {
	base, _, _ := strings.Cut(name, ":")
	return rememberAction(undoAction{Kind: "apt-package", Key: base})
}

// An unreadable dpkg database cannot establish that a package was absent.
func packageInventory() (map[string]packageBefore, error) {
	native, err := query("dpkg", "--print-architecture")
	if err != nil {
		return nil, err
	}
	const format = `${Package}\t${Architecture}\t${Version}\t${db:Status-Status}\t${db:Status-Want}\t${db:Status-Eflag}\n`
	data, err := query("dpkg-query", "-W", "-f="+format)
	if err != nil {
		return nil, err
	}
	marks, err := query("apt-mark", "showauto")
	if err != nil {
		return nil, err
	}
	auto := map[string]bool{}
	for _, name := range strings.Fields(marks) {
		auto[name] = true
	}
	inventory := map[string]packageBefore{}
	for line := range strings.Lines(data) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(f) != 6 {
			return nil, fmt.Errorf("invalid dpkg status record")
		}
		name := f[0]
		qualified := name + ":" + f[1]
		if f[1] != strings.TrimSpace(native) && f[1] != "all" {
			name = qualified
		}
		status := f[3]
		if f[5] != "ok" {
			status = f[5] + "/" + status
		}
		state := packageBefore{
			Name:    name,
			Arch:    f[1],
			Version: f[2],
			Status:  status,
			Want:    f[4],
			Auto:    auto[name] || auto[qualified],
		}
		inventory[name], inventory[qualified] = state, state
	}
	return inventory, nil
}

func recordPackagePlan(plan aptPlan, explicit []string, localDeb string) error {
	changed := map[string]bool{}
	for _, name := range slices.Concat(plan.installed, plan.removed) {
		changed[name] = true
	}
	names := slices.Concat(plan.installed, plan.removed, explicit)
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		return nil
	}
	inventory, err := packageInventory()
	if err != nil {
		return err
	}
	dir, err := journalArtifactDir()
	if err != nil {
		return err
	}
	var records []packageBefore
	var previous, owners []string
	for _, name := range names {
		state, found := inventory[name]
		if !found {
			state = packageBefore{
				Name:   name,
				Status: "not-installed",
			}
		}
		if err := requirePackage(state.Name); err != nil {
			return err
		}
		// An explicit install can mark an existing dependency manual.
		state.Changed = changed[name]
		if !state.Changed && !state.Auto {
			continue
		}
		switch state.Status {
		case "installed", "config-files":
			if state.Changed {
				state.Archive, err = recoveryArchive(dir, state)
				if err != nil {
					return err
				}
				if err := capturePackagePaths(
					state,
				); err != nil {
					return err
				}
				previous = append(previous, state.Name)
			}
		case "not-installed":
		default:
			return fmt.Errorf(
				"repair %s's existing dpkg state (%s) before applying changes",
				name,
				state.Status,
			)
		}
		if slices.Contains(plan.installed, name) {
			if err := captureIncomingPackage(
				state, plan.versions[name], localDeb,
			); err != nil {
				return err
			}
		}
		if state.Changed {
			owners = append(owners, state.Name)
		}
		records = append(records, state)
	}
	if len(records) == 0 {
		return nil
	}
	if err := capturePackageAlternatives(previous); err != nil {
		return err
	}
	if err := capturePackageDebconf(owners); err != nil {
		return err
	}
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	// One action per resolver batch, even when a package changes twice.
	return rememberAction(
		undoAction{
			Kind:   "apt-transaction",
			Key:    rand.Text(),
			Value:  string(data),
			System: true,
		},
	)
}

var errArchiveUnavailable = errors.New("installed archive unavailable")

func (s packageBefore) exactPackage() string {
	base, _, _ := strings.Cut(s.Name, ":")
	return base + ":" + s.Arch + "=" + s.Version
}

func recoveryArchive(dir string, state packageBefore) (string, error) {
	digest := active.current.archives[state.exactPackage()]
	if digest != "" {
		path := filepath.Join(dir, digest+".deb")
		return digest, verifyFileSHA256(path, digest)
	}
	if active.current.archives != nil {
		return "", fmt.Errorf("package state changed since preflight: %s",
			state.exactPackage())
	}
	return retainPackage(dir, state, "")
}

func retainPackage(
	dir string, state packageBefore, snapshots string,
) (string, error) {
	base, _, _ := strings.Cut(state.Name, ":")
	matches, err := filepath.Glob(
		"/var/cache/apt/archives/" + base + "_*.deb",
	)
	if err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(dir, "apt-download-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	var source string
	for _, file := range matches {
		if matchesPackage(file, base, state.Arch, state.Version) {
			source = file
			break
		}
	}
	if source == "" {
		source, err = fetchRecoveryDeb(temp, snapshots, base, state)
		if err != nil {
			return "", err
		}
		if !matchesPackage(source, base, state.Arch, state.Version) {
			return "", fmt.Errorf("unexpected recovery archive for %s",
				state.exactPackage())
		}
	}
	input, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer input.Close()
	out, err := os.CreateTemp(temp, "retained-")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(h, out), input)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	// Verify the whole archive before allowing a purge.
	check := exec.Command("dpkg-deb", "--fsys-tarfile", out.Name())
	check.Stdout = io.Discard
	if err := run(check); err != nil {
		return "", err
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if err := os.Rename(
		out.Name(), filepath.Join(dir, digest+".deb"),
	); err != nil {
		return "", err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	return digest, parent.Sync()
}

func fetchRecoveryDeb(
	temp, snapshots, base string, state packageBefore,
) (string, error) {
	spec := state.exactPackage()
	cmd := exec.Command("apt-get", "download", spec)
	cmd.Dir = temp
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if err := run(cmd); err != nil {
		msg := err.Error()
		const missing = "Can't find a source to download version"
		if !strings.Contains(msg, missing) &&
			!strings.Contains(msg, "was not found") &&
			!strings.Contains(msg, "404  Not Found") {
			return "", fmt.Errorf("download %s: %w", spec, err)
		}
		if snapshots == "" {
			snapshots = filepath.Join(temp, "indexes")
		}
		path, err := recoverUbuntuArchive(
			snapshots, temp, base, state.Arch, state.Version,
		)
		if err != nil {
			return "", fmt.Errorf("%s: %w", spec, err)
		}
		return path, nil
	}
	files, err := filepath.Glob(filepath.Join(temp, "*.deb"))
	if err != nil || len(files) != 1 {
		return "", fmt.Errorf("expected one recovery archive for %s", spec)
	}
	return files[0], nil
}

func matchesPackage(file, name, arch, version string) bool {
	data, err := query(
		"dpkg-deb",
		"-f",
		file,
		"Package",
		"Architecture",
		"Version",
	)
	if err != nil {
		return false
	}
	entries, err := parseStanzas(strings.NewReader(data))
	return err == nil && len(entries) == 1 &&
		entries[0]["Package"] == name &&
		(arch == "" || entries[0]["Architecture"] == arch) &&
		entries[0]["Version"] == version
}

var conffileRecord = regexp.MustCompile(`^ (/.+) [[:xdigit:]]{32}(?: .*)?$`)

func capturePackagePaths(state packageBefore) error {
	confs, err := query("dpkg-query", "-W", "-f=${Conffiles}", state.Name)
	if err != nil {
		return err
	}
	paths := map[string]bool{}
	for line := range strings.Lines(confs) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := conffileRecord.FindStringSubmatch(
			strings.TrimSuffix(line, "\n"),
		)
		if m == nil {
			return fmt.Errorf(
				"unrecognized conffile record for %s",
				state.Name,
			)
		}
		paths[m[1]] = true
		// dpkg may write these files beside a modified conffile.
		for _, suffix := range []string{
			".dpkg-dist", ".dpkg-old", ".dpkg-new", ".dpkg-tmp",
		} {
			paths[m[1]+suffix] = true
		}
	}
	if state.Status == "installed" {
		verified, err := query(
			"sudo",
			"-n",
			"dpkg",
			"--verify",
			state.Name,
		)
		if err != nil {
			return err
		}
		for line := range strings.Lines(verified) {
			_, path, ok := strings.Cut(
				strings.TrimSuffix(line, "\n"),
				" /",
			)
			if !ok {
				return fmt.Errorf(
					"unrecognized dpkg verification record for %s",
					state.Name,
				)
			}
			paths["/"+path] = true
		}
	}
	// Maintainer scripts also store state outside the conffile database.
	base, _, _ := strings.Cut(state.Name, ":")
	for _, root := range []string{"/etc", "/var/lib", "/var/cache"} {
		path := filepath.Join(root, base)
		if _, err := os.Lstat(path); err == nil {
			paths[path] = true
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	var ordered []string
	for path := range paths {
		ordered = append(ordered, path)
	}
	slices.Sort(ordered)
	for _, path := range topmost(ordered) {
		if err := capturePath(path, true); err != nil {
			return err
		}
	}
	return nil
}

func capturePackageAlternatives(pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	list, err := query("dpkg-query", append([]string{"-L"}, pkgs...)...)
	if err != nil {
		return err
	}
	owned := map[string]bool{}
	for path := range strings.Lines(list) {
		owned[strings.TrimSuffix(path, "\n")] = true
	}
	alternatives, err := query("update-alternatives", "--get-selections")
	if err != nil {
		return err
	}
	for line := range strings.Lines(alternatives) {
		fields := strings.Fields(line)
		if len(fields) >= 3 && owned[strings.Join(fields[2:], " ")] {
			if err := captureAlternative(fields[0]); err != nil {
				return err
			}
		}
	}
	return nil
}

type debconfBefore struct {
	Owners                        []string
	Directory, Answers, Templates string
}

// Keep debconf answers in root-only storage. Only identifiers and hashes enter
// the user journal.
func capturePackageDebconf(names []string) error {
	if len(names) == 0 {
		return nil
	}
	if active == nil || active.current == nil {
		return errors.New(
			"debconf capture requires an active component",
		)
	}
	var owners, pattern []string
	for _, name := range names {
		base, _, _ := strings.Cut(name, ":")
		if !slices.Contains(owners, base) {
			owners = append(owners, base)
			pattern = append(pattern, regexp.QuoteMeta(base))
		}
	}
	slices.Sort(owners)
	key := strings.Join(owners, ",")
	for _, a := range active.current.Actions {
		if a.Kind == "apt-debconf" && a.Key == key {
			return nil
		}
	}
	if !active.current.RootFiles {
		active.current.RootFiles = true
		if err := active.save(); err != nil {
			return err
		}
	}
	root := filepath.Join(rootArtifactDir(), "debconf")
	if err := run(sudo(
		"install", "-d", "-m", "0700", "--", root,
	)); err != nil {
		return err
	}
	dir, err := query(
		"sudo",
		"-n",
		"mktemp",
		"-d",
		"--",
		filepath.Join(root, "capture-XXXXXXXXXX"),
	)
	if err != nil {
		return err
	}
	dir = strings.TrimSpace(dir)
	store := func(db, selector, name string) (string, error) {
		path := filepath.Join(dir, name)
		cmd := sudo(
			"debconf-copydb",
			db,
			"mintedfile",
			"--config=Name:mintedfile",
			"--config=Driver:File",
			"--config=Filename:"+path,
			"--config=Mode:0600",
			"--config=Backup:false",
			selector,
		)
		if err := run(cmd); err != nil {
			return "", err
		}
		sum, err := query("sudo", "-n", "sha256sum", "--", path)
		if err != nil {
			return "", err
		}
		fields := strings.Fields(sum)
		if len(fields) != 2 {
			return "", errors.New(
				"invalid debconf snapshot checksum",
			)
		}
		return fields[0], nil
	}
	state := debconfBefore{Owners: owners, Directory: filepath.Base(dir)}
	state.Answers, err = store(
		"configdb",
		"--owner-pattern=^(?:"+strings.Join(pattern, "|")+")$",
		"answers",
	)
	if err != nil {
		return err
	}
	// Keep answer values out of the wizard process.
	namesOnly, err := query(
		"sudo",
		"-n",
		"sed",
		"-n",
		"s/^Template: //p",
		filepath.Join(dir, "answers"),
	)
	if err != nil {
		return err
	}
	var templates []string
	for _, name := range strings.Fields(namesOnly) {
		templates = append(templates, regexp.QuoteMeta(name))
	}
	if len(templates) > 0 {
		state.Templates, err = store(
			"templatedb",
			"--pattern=^(?:"+strings.Join(templates, "|")+")$",
			"templates",
		)
		if err != nil {
			return err
		}
	}
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return rememberAction(
		undoAction{
			Kind:   "apt-debconf",
			Key:    key,
			Value:  string(b),
			System: true,
		},
	)
}

func restoreDebconf(a undoAction) error {
	var state debconfBefore
	if err := json.Unmarshal([]byte(a.Value), &state); err != nil {
		return err
	}
	if filepath.Base(state.Directory) != state.Directory ||
		!strings.HasPrefix(state.Directory, "capture-") {
		return errors.New("invalid debconf snapshot path")
	}
	dir := filepath.Join(rootArtifactDir(), "debconf", state.Directory)
	files := []struct{ name, db, sum string }{
		{"templates", "templatedb", state.Templates},
		{"answers", "configdb", state.Answers},
	}
	// Validate every snapshot before clearing the first answer.
	for _, f := range files {
		if f.sum == "" {
			continue
		}
		text, err := query(
			"sudo",
			"-n",
			"sha256sum",
			"--",
			filepath.Join(dir, f.name),
		)
		if err != nil {
			return err
		}
		if fields := strings.Fields(text); len(fields) != 2 ||
			fields[0] != f.sum {
			return fmt.Errorf(
				"debconf snapshot %s failed its checksum",
				f.name,
			)
		}
	}
	for _, owner := range state.Owners {
		cmd := sudo(
			"env",
			"DEBIAN_FRONTEND=noninteractive",
			"debconf-communicate",
			owner,
		)
		cmd.Stdin = strings.NewReader("PURGE\n")
		if err := run(cmd); err != nil {
			return err
		}
	}
	for _, f := range files {
		if f.sum == "" {
			continue
		}
		cmd := sudo(
			"debconf-copydb",
			"mintedfile",
			f.db,
			"--config=Name:mintedfile",
			"--config=Driver:File",
			"--config=Filename:"+filepath.Join(dir, f.name),
			"--config=Readonly:true",
		)
		if err := run(cmd); err != nil {
			return err
		}
	}
	return nil
}

func captureVendorFiles(pkg, deb string) error {
	var paths []string
	switch pkg {
	case "code":
		paths = []string{
			"/etc/apt/sources.list.d/vscode.sources",
			"/etc/apt/sources.list.d/vscode.list",
			"/usr/share/keyrings/microsoft.gpg",
			"/etc/apt/trusted.gpg.d/microsoft.gpg",
			"/usr/local/bin/code",
			"/usr/bin/code",
			"/usr/bin/copilot",
		}
		if err := captureExistingAlternative("editor"); err != nil {
			return err
		}
	case "spotify-client":
		paths = []string{
			"/etc/apt/sources.list.d/spotify.list",
			"/usr/share/applications/spotify.desktop",
			"/usr/local/share/applications/spotify.desktop",
		}
		// Spotify's postinst creates unlisted signing keys and icons.
		err := walkDebArchive(deb, "--fsys-tarfile", func(
			h *tar.Header, _ io.Reader,
		) error {
			path := filepath.Clean(h.Name)
			file := filepath.Base(path)
			switch filepath.Dir(path) {
			case "usr/share/spotify/apt-keys":
				if filepath.Ext(file) == ".gpg" {
					paths = append(paths, filepath.Join(
						"/etc/apt/trusted.gpg.d", file,
					))
				}
			case "usr/share/spotify/icons":
				size, ok := strings.CutPrefix(
					file, "spotify-linux-",
				)
				size, ok2 := strings.CutSuffix(size, ".png")
				if ok && ok2 && size != "" &&
					strings.Trim(size, "0123456789") == "" {
					for _, root := range []string{
						"/usr/share/icons",
						"/usr/local/share/icons",
					} {
						paths = append(paths,
							filepath.Join(
								root, "hicolor",
								size+"x"+size,
								"apps",
								"spotify-client.png",
							),
						)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, path := range paths {
		if err := capturePath(path, true); err != nil {
			return err
		}
	}
	return nil
}

func captureExistingAlternative(name string) error {
	choices, err := query("update-alternatives", "--get-selections")
	if err != nil {
		return err
	}
	for line := range strings.Lines(choices) {
		if fields := strings.Fields(line); len(fields) > 0 &&
			fields[0] == name {
			return captureAlternative(name)
		}
	}
	return nil // dpkg unregisters a newly created group on removal
}

func restorePackageAction(a undoAction) error {
	switch a.Kind {
	case "apt-package":
		return nil
	case "apt-directory":
		return restorePackageDirectory(a)
	case "apt-debconf":
		return restoreDebconf(a)
	case "apt-layout":
		return restoreOptLayout(a)
	case "apt-transaction":
		var records []packageBefore
		if err := json.Unmarshal(
			[]byte(a.Value), &records,
		); err != nil {
			return err
		}
		return restorePackageBatch(records)
	default:
		return fmt.Errorf("unknown package rollback action %q", a.Kind)
	}
}

func stageArchive(dir, stage string, s packageBefore) (string, error) {
	raw, err := hex.DecodeString(s.Archive)
	if err != nil || len(raw) != sha256.Size {
		return "", errors.New("invalid retained package digest")
	}
	src := filepath.Join(dir, s.Archive+".deb")
	dst := filepath.Join(stage, s.Archive+".deb")
	if err := run(sudo(
		"install", "-m", "0600", "--", src, dst,
	)); err != nil {
		return "", err
	}
	sum, err := query("sudo", "-n", "sha256sum", "--", dst)
	if err != nil {
		return "", err
	}
	if fields := strings.Fields(sum); len(fields) != 2 ||
		fields[0] != s.Archive {
		return "", fmt.Errorf(
			"retained archive for %s failed its checksum",
			s.Name,
		)
	}
	return dst, nil
}

func restorePackageBatch(records []packageBefore) error {
	inventory, err := packageInventory()
	if err != nil {
		return err
	}
	dir, err := journalArtifactDir()
	if err != nil {
		return err
	}
	stage, err := query(
		"sudo",
		"-n",
		"mktemp",
		"-d",
		"/var/tmp/minted-rice-undo-XXXXXXXXXX",
	)
	if err != nil {
		return err
	}
	stage = strings.TrimSpace(stage)
	defer checkedCmd(sudo("rm", "-rf", "--one-file-system", "--", stage))
	allowed := map[string]bool{}
	var args, rcArchives, rcNames, purgeResidual []string
	for _, s := range records {
		if !s.Changed {
			continue
		}
		allowed[s.Name] = true
		now := inventory[s.Name]
		switch s.Status {
		case "installed":
			if now.Status == "installed" &&
				now.Version == s.Version {
				continue
			}
			path, err := stageArchive(dir, stage, s)
			if err != nil {
				return err
			}
			args = append(args, path)
		case "not-installed":
			switch now.Status {
			case "", "not-installed":
			case "config-files":
				purgeResidual = append(purgeResidual, s.Name)
			default:
				args = append(args, s.Name+"-")
			}
		case "config-files":
			if now.Status == "config-files" &&
				now.Version == s.Version {
				continue
			}
			path, err := stageArchive(dir, stage, s)
			if err != nil {
				return err
			}
			// Residual configuration requires no dependencies.
			if now.Status != "" && now.Status != "not-installed" &&
				now.Status != "config-files" {
				args = append(args, s.Name+"-")
			}
			rcArchives = append(rcArchives, path)
			rcNames = append(rcNames, s.Name)
		default:
			return fmt.Errorf(
				"unsupported package baseline %q",
				s.Status,
			)
		}
	}
	if len(args) > 0 {
		args = append(
			[]string{
				"-o",
				"Dir::Etc::sourcelist=/dev/null",
				"-o",
				"Dir::Etc::sourceparts=-",
				"--no-install-recommends",
				"--allow-downgrades",
				"--allow-change-held-packages",
				"--purge",
				"install",
			},
			args...)
		// The staged archives are readable only by root.
		output, err := query(
			"sudo",
			append(
				[]string{
					"-n",
					"env",
					"LC_ALL=C",
					"apt-get",
					"-s",
				},
				args...)...)
		if err != nil {
			return err
		}
		plan := readPlan(output)
		for _, name := range slices.Concat(
			plan.installed, plan.removed, plan.configured,
		) {
			if !allowed[name] {
				return fmt.Errorf(
					"restoring packages would change unrelated package %s",
					name,
				)
			}
		}
		if err := runApt(args...); err != nil {
			return err
		}
	}
	if len(purgeResidual) > 0 {
		if err := run(sudo(append([]string{
			"env", "DEBIAN_FRONTEND=noninteractive",
			"dpkg", "--purge",
		}, purgeResidual...)...)); err != nil {
			return err
		}
	}
	if len(rcArchives) > 0 {
		if err := run(sudo(append([]string{
			"env", "DEBIAN_FRONTEND=noninteractive", "dpkg",
			"--force-confold", "--force-depends", "--unpack",
		}, rcArchives...)...)); err != nil {
			return err
		}
		if err := run(sudo(append([]string{
			"env", "DEBIAN_FRONTEND=noninteractive",
			"dpkg", "--remove",
		}, rcNames...)...)); err != nil {
			return err
		}
	}
	inventory, err = packageInventory()
	if err != nil {
		return err
	}
	var automatic, manual []string
	var selections strings.Builder
	for _, s := range records {
		now := inventory[s.Name]
		if s.Status == "not-installed" {
			if now.Status != "" && now.Status != "not-installed" {
				return fmt.Errorf(
					"%s is still %s",
					s.Name,
					now.Status,
				)
			}
			continue
		}
		if s.Changed &&
			(now.Version != s.Version || now.Status != s.Status) {
			return fmt.Errorf(
				"could not restore %s %s (%s)",
				s.Name,
				s.Version,
				s.Status,
			)
		}
		if s.Status == "installed" && now.Auto != s.Auto {
			if s.Auto {
				automatic = append(automatic, s.Name)
			} else {
				manual = append(manual, s.Name)
			}
		}
		if now.Want != s.Want {
			fmt.Fprintf(&selections, "%s\t%s\n", s.Name, s.Want)
		}
	}
	for _, group := range []struct {
		mode  string
		names []string
	}{{"auto", automatic}, {"manual", manual}} {
		if len(group.names) > 0 {
			if err := run(sudo(append(
				[]string{"apt-mark", group.mode},
				group.names...,
			)...)); err != nil {
				return err
			}
		}
	}
	if selections.Len() > 0 {
		cmd := sudo("dpkg", "--set-selections")
		cmd.Stdin = strings.NewReader(selections.String())
		return run(cmd)
	}
	return nil
}

// Inspect incoming files for collisions with paths outside the old manifest.
func captureIncomingPackage(
	state packageBefore,
	version, localDeb string,
) error {
	base, arch, _ := strings.Cut(state.Name, ":")
	if arch == "" {
		arch = state.Arch
	}
	if localDeb == "" {
		if version == "" {
			return fmt.Errorf(
				"APT did not report a candidate version for %s",
				state.Name,
			)
		}
		matches, err := filepath.Glob(
			"/var/cache/apt/archives/" + base + "_*.deb",
		)
		if err != nil {
			return err
		}
		for _, file := range matches {
			if matchesPackage(file, base, arch, version) {
				localDeb = file
				break
			}
		}
		if localDeb == "" {
			temp, cleanup, err := installerTempDir()
			if err != nil {
				return err
			}
			defer cleanup()
			cmd := exec.Command(
				"apt-get",
				"download",
				state.Name+"="+version,
			)
			cmd.Dir = temp
			if err := run(cmd); err != nil {
				return err
			}
			files, err := filepath.Glob(
				filepath.Join(temp, "*.deb"),
			)
			if err != nil || len(files) != 1 ||
				!matchesPackage(files[0], base, arch, version) {
				return fmt.Errorf(
					"unexpected incoming archive for %s",
					state.Name,
				)
			}
			localDeb = files[0]
		}
	}
	var owned map[string]bool
	if state.Status == "installed" || state.Status == "config-files" {
		list, err := query("dpkg-query", "-L", state.Name)
		if err != nil {
			return err
		}
		owned = map[string]bool{}
		for path := range strings.Lines(list) {
			owned[strings.TrimSuffix(path, "\n")] = true
		}
	}
	var collisions, atRisk []string
	memberDirs := map[string]bool{}
	if err := walkDebArchive(localDeb, "--fsys-tarfile", func(
		h *tar.Header, _ io.Reader,
	) error {
		member := filepath.Clean(h.Name)
		if member == "." {
			return nil
		}
		if !filepath.IsLocal(member) {
			return fmt.Errorf("invalid package member %q", h.Name)
		}
		path := "/" + member
		if owned[path] && h.Typeflag != tar.TypeDir {
			return nil
		}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if os.IsPermission(err) {
			exists, err := pathExists(path, true)
			if err != nil || !exists {
				return err
			}
			return capturePath(path, true)
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeDir {
			if info.Mode()&os.ModeSymlink != 0 {
				target, err := os.Stat(path)
				if err == nil && target.IsDir() {
					if _, err := guardedPath(
						filepath.Join(
							path,
							".minted-rice-member",
						),
						true,
					); err != nil {
						return err
					}
					if owned[path] {
						return nil
					}
					return capturePath(path, true)
				}
			}
			if info.IsDir() {
				if owned[path] {
					return nil
				}
				memberDirs[path] = true
				d, err := os.Open(path)
				if os.IsPermission(err) {
					empty, err := query(
						"sudo", "-n", "find", path,
						"-maxdepth", "0",
						"-empty", "-print",
					)
					if err == nil && empty != "" {
						atRisk = append(atRisk, path)
					}
					return err
				}
				if err != nil {
					return err
				}
				_, err = d.Readdirnames(1)
				d.Close()
				if errors.Is(err, io.EOF) {
					atRisk = append(atRisk, path)
					return nil
				}
				return err
			}
		}
		if info.IsDir() {
			return fmt.Errorf(
				"a directory occupies the incoming package file %s",
				path,
			)
		}
		collisions = append(collisions, path)
		return nil
	}); err != nil {
		return err
	}
	// Replaces would transfer file ownership from another package.
	for _, path := range collisions {
		other, err := ownedPaths(path)
		if err != nil {
			return err
		}
		if len(other) > 0 {
			return fmt.Errorf(
				"installing %s would take ownership of another package's file %s",
				state.Name,
				path,
			)
		}
		if err := capturePath(path, true); err != nil {
			return err
		}
		atRisk = append(atRisk, filepath.Dir(path))
	}
	dirs := map[string]bool{}
	for _, path := range atRisk {
		for p := path; p != "/"; p = filepath.Dir(p) {
			if memberDirs[p] {
				dirs[p] = true
			}
		}
	}
	var ordered []string
	for path := range dirs {
		ordered = append(ordered, path)
	}
	registered, err := ownedPaths(ordered...)
	if err != nil {
		return err
	}
	ordered = without(ordered, registered)
	slices.Sort(ordered)
	// Save children first so rollback recreates parents first.
	slices.Reverse(ordered)
	for _, path := range ordered {
		if err := recordPackageDirectory(path); err != nil {
			return err
		}
	}
	return walkDebArchive(
		localDeb,
		"--ctrl-tarfile",
		func(h *tar.Header, r io.Reader) error {
			if filepath.Clean(h.Name) != "conffiles" {
				return nil
			}
			b, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			for line := range strings.Lines(string(b)) {
				path := strings.TrimSpace(
					strings.TrimPrefix(
						strings.TrimSpace(line),
						"remove-on-upgrade ",
					),
				)
				if !filepath.IsAbs(path) {
					return fmt.Errorf(
						"invalid conffile %q in %s",
						path,
						state.Name,
					)
				}
				for _, suffix := range []string{
					"", ".dpkg-dist", ".dpkg-old",
					".dpkg-new", ".dpkg-tmp",
				} {
					if err := capturePath(
						path+suffix, true,
					); err != nil {
						return err
					}
				}
			}
			return nil
		},
	)
}

func walkDebArchive(
	deb, flag string,
	visit func(*tar.Header, io.Reader) error,
) error {
	cmd := exec.Command("dpkg-deb", flag, deb)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	tr := tar.NewReader(pipe)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err == nil {
			err = visit(h, tr)
		}
		if err != nil {
			pipe.Close()
			cmd.Wait()
			return err
		}
	}
	if _, err := io.Copy(io.Discard, pipe); err != nil {
		pipe.Close()
		cmd.Wait()
		return err
	}
	return cmd.Wait()
}

// A purge can remove a directory that predates installation. Preserve its
// metadata independently of any files the user kept inside.
func packageDirectoryArchive(path string) string {
	hash := sha256.Sum256([]byte(path))
	return filepath.Join(
		rootArtifactDir(),
		"package-directories",
		hex.EncodeToString(hash[:])+".tar",
	)
}

func recordPackageDirectory(path string) error {
	path, err := guardedPath(path, true)
	if err != nil {
		return err
	}
	for _, a := range active.current.Actions {
		if a.Kind == "apt-directory" && a.Key == path {
			return nil
		}
	}
	if !active.current.RootFiles {
		active.current.RootFiles = true
		if err := active.save(); err != nil {
			return err
		}
	}
	archive := packageDirectoryArchive(path)
	if err := run(sudo(
		"install", "-d", "-m", "0700", "--", filepath.Dir(archive),
	)); err != nil {
		return err
	}
	if err := run(sudo(
		"tar", "--no-recursion", "--numeric-owner", "--acls",
		"--xattrs", "-cf", archive, "-C", filepath.Dir(path),
		"--", filepath.Base(path),
	)); err != nil {
		return err
	}
	sum, err := query("sudo", "-n", "sha256sum", "--", archive)
	if err != nil {
		return err
	}
	fields := strings.Fields(sum)
	if len(fields) != 2 {
		return errors.New("invalid directory metadata checksum")
	}
	return rememberAction(
		undoAction{
			Kind:   "apt-directory",
			Key:    path,
			Value:  fields[0],
			System: true,
		},
	)
}

func restorePackageDirectory(a undoAction) error {
	path, err := guardedPath(a.Key, true)
	if err != nil {
		return err
	}
	if path != a.Key {
		return fmt.Errorf("the parent of %s has moved", a.Key)
	}
	info, err := installerPathInfo(path)
	if err != nil {
		return err
	}
	if info != nil && !info.IsDir() {
		return fmt.Errorf("%s is no longer a directory", path)
	}
	archive := packageDirectoryArchive(path)
	sum, err := query("sudo", "-n", "sha256sum", "--", archive)
	if err != nil {
		return err
	}
	if f := strings.Fields(sum); len(f) != 2 || f[0] != a.Value {
		return fmt.Errorf(
			"directory metadata checksum failed for %s",
			path,
		)
	}
	if err := run(sudo(
		"mkdir", "-p", "--", filepath.Dir(path),
	)); err != nil {
		return err
	}
	return run(
		sudo(
			"tar",
			"--acls",
			"--xattrs",
			"--numeric-owner",
			"--same-owner",
			"--same-permissions",
			"-xf",
			archive,
			"-C",
			filepath.Dir(path),
			"--",
			filepath.Base(path),
		),
	)
}
