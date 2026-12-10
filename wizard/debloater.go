//
// 	debloater.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Each entry names a Debian source package, so vim includes vim-tiny. Removing
// libadwaita also removes apps that depend on its GTK styling. Set nano as the
// editor before removing vim or xed. Replace gnome-terminal last.
var manifesto = []string{
	"hypnotix",
	"thunderbird",
	"rhythmbox",
	"libreoffice",
	"webapp-manager",
	"libadwaita-1",
	"xed",
	"vim",
	"gnome-terminal",
}

// Vim also ships xxd, a standalone hex-dump tool.
var keepPackages = []string{"xxd"}

// A distribution update can add a reverse dependency on a debloat target.
// Retain the group if its removal would take the login or desktop with it.
func requiredByDesktop(pkg string) bool {
	name, _, _ := strings.Cut(pkg, ":")
	switch name {
	case "mint-meta-core", "mint-meta-cinnamon", "lightdm", "slick-greeter",
		"cinnamon", "cinnamon-session", "cinnamon-screensaver", "muffin",
		"nemo", "xserver-xorg-core", "network-manager", "sudo", "apt", "dpkg":
		return true
	}
	return false
}

type trace struct {
	packages []string // related packages built from other sources
	procs    []string
	home     []string // patterns relative to $HOME
	ifEmpty  []string // relative to $HOME
	root     []string // absolute paths in root's home
	dconf    []string
}

var traces = map[string]trace{
	"hypnotix": {
		packages: []string{"circle-flags-svg"},
		procs:    []string{"hypnotix"},
		home:     []string{".cache/hypnotix", ".xtream-cache"},
		dconf:    []string{"/org/x/hypnotix/"},
	},
	"thunderbird": {
		procs: []string{"thunderbird", "thunderbird-bin"},
		home: []string{
			".thunderbird", ".mozilla-thunderbird",
			".cache/thunderbird", ".config/mozilla/thunderbird",
		},
		// Firefox also uses ~/.config/mozilla.
		ifEmpty: []string{"thunderbird", ".config/mozilla"},
	},
	"rhythmbox": {
		packages: []string{"media-player-info"},
		procs:    []string{"rhythmbox"},
		home: []string{
			".local/share/rhythmbox",
			".cache/rhythmbox",
		},
		dconf: []string{"/org/gnome/rhythmbox/"},
	},
	"libreoffice": {
		packages: []string{"lp-solve"},
		procs:    []string{"soffice.bin", "oosplash"},
		home:     []string{".config/libreoffice"},
		dconf:    []string{"/org/libreoffice/"},
	},
	"webapp-manager": {
		procs: []string{"webapp-manager"},
		home: []string{
			".local/share/ice",
			".local/share/applications/webapp-*.desktop",
			".local/share/applications/WebApp-*.desktop",
			".local/share/org.gnome.Epiphany.WebApp-*",
			".var/app/org.mozilla.firefox/data/ice",
		},
		dconf: []string{"/org/x/webapp-manager/"},
	},
	"libadwaita-1": {
		procs: []string{
			"gnome-calendar", "gnome-system-monitor", "baobab",
			"gnome-font-viewer", "simple-scan",
			"gnome-control-center", "tecla",
		},
		home: []string{
			".config/simple-scan", ".cache/simple-scan",
			".config/goa-1.0", ".local/share/gnome-shell",
		},
		dconf: []string{
			"/org/gnome/shell/", "/org/gnome/calendar/",
			"/org/gnome/gnome-system-monitor/",
			"/org/gnome/baobab/",
			"/org/gnome/simple-scan/", "/org/gnome/control-center/",
		},
	},
	"xed": {
		procs: []string{"xed"},
		home:  []string{".config/xed", ".local/share/xed"},
		dconf: []string{"/org/x/editor/"},
	},
	"vim": {
		procs: []string{"vi", "vim", "vim.tiny", "view", "ex", "rview"},
		home:  []string{".viminfo", ".vimrc", ".vim", ".config/vim"},
		root:  []string{"/root/.viminfo", "/root/.vimrc", "/root/.vim"},
	},
	"gnome-terminal": {
		// The wizard may be running inside this terminal.
		home:  []string{".config/gnome-terminal"},
		dconf: []string{"/org/gnome/terminal/"},
	},
}

var launcherSwaps = map[string]string{
	"org.gnome.Terminal.desktop": "kitty.desktop",
}

type step struct {
	name      string
	kept      string   // Reason the whole group is excluded from this run.
	packages  []string // includes dependents and newly orphaned packages
	installs  []string // replacements required by APT
	files     []string // paths owned before the purge
	debs      []string
	launchers []string // desktop IDs
	home      []string
	dconf     []string
}

func (s step) hasWork() bool {
	return len(s.packages) > 0 || len(s.debs) > 0 ||
		len(s.home) > 0 || len(s.dconf) > 0
}

// Debloat removes the selected applications and their desktop settings.
func Debloat(wiz *Wizard) error {
	home := wiz.Env.HomeDir
	if !filepath.IsAbs(home) {
		return errors.New("home folder unknown: fetch it first")
	}

	LogStep("Prepare recovery archives for debloat")
	steps, err := planDebloat(home)
	if err != nil {
		return err
	}
	for _, s := range steps {
		if s.kept != "" {
			active.current.Kept = append(active.current.Kept, s.name)
		}
	}
	err = wiz.pause(
		func() error { return confirmPlan(steps, home, wiz.AssumeYes) },
	)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(steps, step.hasWork) {
		return nil
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}

	// Let the purge finish if removing gnome-terminal closes its window.
	signal.Ignore(syscall.SIGHUP)
	defer signal.Reset(syscall.SIGHUP)

	var purged, added []string
	for _, s := range steps {
		if s.kept != "" {
			continue
		}
		added = append(added, s.installs...)
		if err := s.run(home, purged, added); err != nil {
			return fmt.Errorf("debloat %s: %w", s.name, err)
		}
		purged = append(purged, s.packages...)
	}
	return nil
}

// Plan cumulatively so a shared dependency is removed with its last user.
func planDebloat(home string) ([]step, error) {
	if err := checkClosed(); err != nil {
		return nil, err
	}
	apt, err := readAptState()
	if err != nil {
		return nil, err
	}
	inventory, err := packageInventory()
	if err != nil {
		return nil, err
	}
	dir, err := journalArtifactDir()
	if err != nil {
		return nil, err
	}
	snapshots, err := os.MkdirTemp(dir, "snapshot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(snapshots)
	archives := make(map[string]string)
	active.current.archives = archives

	kept := make(map[string]string)
	protected := make(map[string]bool)
replan:
	for {
		var steps []step
		var gone, added []string
		for _, name := range manifesto {
			if reason := kept[name]; reason != "" {
				steps = append(steps, step{name: name, kept: reason})
				continue
			}
			s, family, err := apt.debloatStep(name, gone, added)
			if err != nil {
				return nil, fmt.Errorf("plan %s: %w", name, err)
			}
			changes := slices.Concat(s.packages, s.installs)
			if s.kept == "" && name == "gnome-terminal" &&
				len(s.packages) > 0 && !installed("kitty") {
				kitty, err := simulate("install", "--no-remove",
					"--no-install-recommends", "kitty")
				if err != nil {
					return nil, err
				}
				changes = append(changes, kitty.installed...)
			}
			for _, pkg := range changes {
				if protected[pkg] {
					s.kept = pkg + " belongs to a retained group"
					break
				}
			}
			if s.kept == "" {
				err = stageDebloatArchives(dir, snapshots,
					changes, inventory, archives)
				if errors.Is(err, errArchiveUnavailable) {
					s.kept = err.Error()
				} else if err != nil {
					return nil, err
				}
			}
			if s.kept != "" {
				kept[name] = s.kept
				for _, pkg := range slices.Concat(family, s.packages) {
					protected[pkg] = true
				}
				// An earlier purge may also remove this group's apps.
				for _, pkg := range slices.Concat(gone, added) {
					if protected[pkg] {
						continue replan
					}
				}
				steps = append(steps, step{name: name, kept: s.kept})
				continue
			}
			gone = append(gone, s.packages...)
			added = append(added, s.installs...)
			if err := s.inspect(home); err != nil {
				return nil, fmt.Errorf("plan %s: %w", name, err)
			}
			steps = append(steps, s)
		}
		return steps, nil
	}
}

func (apt *aptState) debloatStep(
	name string, gone, added []string,
) (step, []string, error) {
	s := step{name: name}
	family, err := sourceFamily(name)
	if err != nil {
		return s, nil, err
	}
	for _, pkg := range traces[name].packages {
		if installed(pkg) {
			family = append(family, pkg)
		}
	}
	family = without(family, keepPackages)
	if len(family) == 0 {
		return s, family, nil
	}
	plan, err := apt.purgePlan(slices.Concat(gone, family), keepPackages)
	if err != nil {
		return s, nil, err
	}
	s.packages = without(plan.removed, gone, apt.orphans)
	s.installs = without(plan.installed, added)
	slices.Sort(s.packages)
	for _, pkg := range s.packages {
		if requiredByDesktop(pkg) {
			s.kept = "would remove desktop or system package " + pkg
			break
		}
	}
	return s, family, nil
}

func stageDebloatArchives(
	dir, snapshots string,
	packages []string,
	inventory map[string]packageBefore,
	archives map[string]string,
) error {
	var staged []string
	for _, pkg := range packages {
		state, ok := inventory[pkg]
		if !ok || state.Status == "not-installed" {
			continue
		}
		if state.Status != "installed" && state.Status != "config-files" {
			return fmt.Errorf("repair %s's dpkg state (%s) first",
				pkg, state.Status)
		}
		key := state.exactPackage()
		if archives[key] != "" {
			continue
		}
		digest, err := retainPackage(dir, state, snapshots)
		if err != nil {
			// An excluded group will never consume these archives.
			for _, key := range staged {
				path := filepath.Join(dir, archives[key]+".deb")
				if e := os.Remove(path); e != nil {
					return e
				}
				delete(archives, key)
			}
			return err
		}
		archives[key] = digest
		staged = append(staged, key)
	}
	return nil
}

// Open applications can lose work or recreate settings during cleanup.
func checkClosed() error {
	pids, err := os.ReadDir("/proc")
	if err != nil {
		return err
	}
	running := map[string]bool{}
	for _, pid := range pids {
		comm, err := os.ReadFile(
			filepath.Join("/proc", pid.Name(), "comm"),
		)
		if err == nil {
			running[strings.TrimSpace(string(comm))] = true
		}
	}

	// The kernel keeps only the first 15 characters of a process's name.
	isRunning := func(proc string) bool {
		return running[proc[:min(len(proc), 15)]]
	}
	var open []string
	for _, name := range manifesto {
		if slices.ContainsFunc(traces[name].procs, isRunning) {
			open = append(open, name)
		}
	}
	if len(open) > 0 {
		return fmt.Errorf("close %s first", strings.Join(open, ", "))
	}
	return nil
}

// Collect ownership and launcher IDs while the packages are still installed.
func (s *step) inspect(home string) error {
	if len(s.packages) > 0 {
		list, err := query("dpkg-query",
			append([]string{"-L"}, s.packages...)...)
		if err != nil {
			return err
		}
		for line := range strings.Lines(list) {
			path := strings.TrimSuffix(line, "\n")
			if strings.HasPrefix(path, "/") && path != "/." {
				s.files = append(s.files, path)
			}
		}
		s.launchers = launchersIn(s.files, "/usr/share/applications")
		for _, pkg := range s.packages {
			name, _, _ := strings.Cut(pkg, ":")
			pattern := "/var/cache/apt/archives/" + name + "_*.deb"
			debs, _ := filepath.Glob(pattern)
			s.debs = append(s.debs, debs...)
		}
	}

	t := traces[s.name]
	patterns := slices.Clone(t.home)
	for _, id := range s.launchers {
		patterns = append(
			patterns,
			".local/share/applications/"+id,
			".config/autostart/"+id,
		)
	}
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(filepath.Join(home, pattern))
		s.home = append(s.home, matches...)
	}
	apps := filepath.Join(home, ".local/share/applications")
	for _, id := range launchersIn(s.home, apps) {
		if !slices.Contains(s.launchers, id) {
			s.launchers = append(s.launchers, id)
		}
	}
	for _, rel := range t.ifEmpty {
		if path := filepath.Join(home, rel); isEmptyDir(path) {
			s.home = append(s.home, path)
		}
	}

	for _, dir := range t.dconf {
		keys, err := query("dconf", "list", dir)
		if err != nil {
			return err
		}
		if strings.TrimSpace(keys) != "" {
			s.dconf = append(s.dconf, dir)
		}
	}
	return nil
}

func launchersIn(paths []string, dir string) []string {
	var ids []string
	for _, path := range paths {
		if filepath.Dir(path) == dir &&
			filepath.Ext(path) == ".desktop" {
			ids = append(ids, filepath.Base(path))
		}
	}
	return ids
}

func confirmPlan(steps []step, home string, assumeYes bool) error {
	for _, s := range steps {
		if s.kept != "" {
			fmt.Fprintf(out, " -> keep %s: %s\n", s.name, s.kept)
			continue
		}
		if !s.hasWork() {
			continue
		}
		fmt.Fprintf(out, " -> %s\n", s.name)
		if s.name == "gnome-terminal" && len(s.packages) > 0 {
			printItems(
				"first",
				"install Kitty, the new default terminal",
			)
		}
		printItems("purge", s.packages...)
		printItems("install", s.installs...)
		printItems("delete", tildes(s.home, home)...)
		if n := len(s.debs); n > 0 {
			printItems(
				"delete",
				fmt.Sprintf("%d downloaded .deb files", n),
			)
		}
		printItems("reset", s.dconf...)
	}
	if !slices.ContainsFunc(steps, step.hasWork) {
		fmt.Fprintln(out, " -> no recoverable changes to apply")
		return nil
	}
	if assumeYes {
		return nil
	}
	fmt.Fprint(out, "    Apply this debloat plan? [y/N] ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if !strings.EqualFold(strings.TrimSpace(answer), "y") {
		return errors.New("debloat cancelled")
	}
	return nil
}

func printItems(label string, items ...string) {
	if len(items) > 0 {
		fmt.Fprintf(
			out,
			"      %-7s %s\n",
			label,
			strings.Join(items, " "),
		)
	}
}

func (s step) run(home string, purged, added []string) error {
	if len(s.packages) > 0 {
		if s.name == "gnome-terminal" {
			if err := makeKittyDefault(); err != nil {
				return err
			}
		}
		if err := s.checkPlan(purged, added); err != nil {
			return err
		}
		purge := append([]string{"purge"}, s.packages...)
		if err := aptGet(purge...); err != nil {
			return err
		}
	}
	if err := s.removeLeftovers(); err != nil {
		return err
	}
	if err := s.removeTraces(home); err != nil {
		return err
	}
	if err := forgetLaunchers(s.launchers, home); err != nil {
		return err
	}
	if s.name == "vim" {
		return checkViGone()
	}
	return nil
}

func makeKittyDefault() error {
	// Kitty's recommended documentation brings in JavaScript packages.
	if err := captureExistingAlternative(
		"x-terminal-emulator",
	); err != nil {
		return err
	}
	if err := aptInstall("kitty", "--no-install-recommends"); err != nil {
		return err
	}
	// Pin Kitty because xterm registers at the same priority.
	err := run(sudo("update-alternatives",
		"--set", "x-terminal-emulator", "/usr/bin/kitty"))
	if err != nil {
		return err
	}
	// Cinnamon passes terminal commands to Kitty after --.
	const terminal = "org.cinnamon.desktop.default-applications.terminal"
	if err := setSetting(terminal, "exec", quote("kitty")); err != nil {
		return err
	}
	return setSetting(terminal, "exec-arg", quote("--"))
}

// Reject changes outside the removal plan shown to the user.
func (s step) checkPlan(purged, added []string) error {
	args := append([]string{"purge"}, s.packages...)
	plan, err := simulate(args...)
	if err != nil {
		return err
	}
	if extra := without(plan.removed, purged, s.packages); len(extra) > 0 {
		return fmt.Errorf(
			"apt would also purge %s",
			strings.Join(extra, " "),
		)
	}
	if extra := without(plan.installed, added); len(extra) > 0 {
		return fmt.Errorf("apt would also install %s",
			strings.Join(extra, " "))
	}
	return nil
}

func (s step) removeLeftovers() error {
	var dirs []string
	for _, path := range s.files {
		info, err := os.Lstat(path)
		if err == nil && info.IsDir() && mayBeLeftover(path) {
			dirs = append(dirs, path)
		}
	}
	owned, err := ownedPaths(dirs...)
	if err != nil {
		return err
	}

	paths := slices.Clone(s.debs)
	for _, dir := range topmost(without(dirs, owned)) {
		// A package can own files here without listing their directory.
		inside, err := ownedPaths(dir + "/*")
		if err != nil {
			return err
		}
		if len(inside) == 0 {
			paths = append(paths, dir)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	for _, path := range paths {
		if err := capturePath(path, true); err != nil {
			return err
		}
	}
	args := []string{"rm", "-rf", "--one-file-system", "--"}
	return run(sudo(append(args, paths...)...))
}

// Exclude shared top-level directories and paths dpkg would interpret as globs.
func mayBeLeftover(path string) bool {
	if strings.ContainsAny(path, `*?[]\`) {
		return false
	}
	parts := strings.Split(
		strings.TrimPrefix(filepath.Clean(path), "/"),
		"/",
	)
	switch parts[0] {
	case "etc", "opt":
		return len(parts) >= 2
	case "usr", "var":
		return len(parts) >= 3 && parts[1] != "local"
	}
	return false
}

func (s step) removeTraces(home string) error {
	for _, path := range s.home {
		if err := removeAll(path); err != nil {
			return err
		}
	}

	// Recheck shared directories after removing their contents.
	t := traces[s.name]
	for _, rel := range t.ifEmpty {
		path := filepath.Join(home, rel)
		if !slices.Contains(s.home, path) && isEmptyDir(path) {
			if err := removeAll(path); err != nil {
				return err
			}
		}
	}

	for _, path := range t.root {
		if err := capturePath(path, true); err != nil {
			return err
		}
	}
	if len(t.root) > 0 {
		args := append([]string{"rm", "-rf", "--"}, t.root...)
		if err := run(sudo(args...)); err != nil {
			return err
		}
	}
	for _, dir := range s.dconf {
		if err := captureDconf(dir); err != nil {
			return err
		}
		if err := run(exec.Command(
			"dconf", "reset", "-f", dir,
		)); err != nil {
			return err
		}
	}
	return nil
}

func isEmptyDir(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) == 0
}

func forgetLaunchers(ids []string, home string) error {
	if len(ids) == 0 {
		return nil
	}

	drop := func(list string) string { return dropAssociations(list, ids) }
	for _, list := range []string{
		".config/mimeapps.list",
		".local/share/applications/mimeapps.list",
		".local/share/applications/defaults.list",
	} {
		if err := editFile(
			filepath.Join(home, list), false, drop,
		); err != nil {
			return err
		}
	}

	// Only edit system associations outside package ownership.
	var lists []string
	for _, list := range []string{
		"/etc/xdg/mimeapps.list",
		"/usr/local/share/applications/mimeapps.list",
		"/usr/share/applications/mimeapps.list",
		"/usr/share/applications/defaults.list",
	} {
		if _, err := os.Stat(list); err == nil {
			lists = append(lists, list)
		}
	}
	owned, err := ownedPaths(lists...)
	if err != nil {
		return err
	}
	for _, list := range without(lists, owned) {
		if err := editFile(list, true, drop); err != nil {
			return err
		}
	}

	favorites, err := gsettings("get", "org.cinnamon", "favorite-apps")
	if err != nil {
		return err
	}
	if apps, ok := swapLaunchers(parseStrv(favorites), ids); ok {
		_, err := gsettings("set", "org.cinnamon", "favorite-apps",
			formatStrv(apps))
		if err != nil {
			return err
		}
	}

	spices := filepath.Join(home, ".config/cinnamon/spices/*/*.json")
	configs, _ := filepath.Glob(spices)
	for _, config := range configs {
		err := editFile(config, false, func(data string) string {
			swapped, err := swapSpiceLaunchers([]byte(data), ids)
			if err != nil {
				return data
			}
			return string(swapped)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Another package may still supply vi.
func checkViGone() error {
	if path, err := exec.LookPath("vi"); err == nil {
		return fmt.Errorf("vi is still there: %s", path)
	}
	return nil
}

func dropAssociations(list string, ids []string) string {
	var b strings.Builder
	for line := range strings.Lines(list) {
		entry := strings.TrimSpace(line)
		key, value, ok := strings.Cut(entry, "=")
		if !ok || strings.HasPrefix(entry, "#") ||
			strings.HasPrefix(entry, "[") {
			b.WriteString(line)
			continue
		}

		apps := strings.Split(value, ";")
		kept := slices.DeleteFunc(
			slices.Clone(apps),
			func(app string) bool {
				return slices.Contains(
					ids,
					strings.TrimSpace(app),
				)
			},
		)
		switch {
		case len(kept) == len(apps):
			b.WriteString(line)
		case strings.TrimSpace(strings.Join(kept, "")) != "":
			b.WriteString(key + "=" + strings.Join(kept, ";"))
			if strings.HasSuffix(line, "\n") {
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func swapLaunchers(list, ids []string) ([]string, bool) {
	purged := func(id string) bool { return slices.Contains(ids, id) }
	if !slices.ContainsFunc(list, purged) {
		return list, false
	}

	swapped := []string{}
	for _, id := range list {
		if purged(id) {
			replacement, ok := launcherSwaps[id]
			if !ok {
				continue
			}
			id = replacement
		}
		if !slices.Contains(swapped, id) {
			swapped = append(swapped, id)
		}
	}
	return swapped, true
}

// Cinnamon applet settings mix launcher lists with unrelated JSON values.
func swapSpiceLaunchers(data []byte, ids []string) ([]byte, error) {
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, err
	}

	changed := false
	for key, raw := range settings {
		var setting map[string]json.RawMessage
		var list []string
		if json.Unmarshal(raw, &setting) != nil ||
			json.Unmarshal(setting["value"], &list) != nil {
			continue
		}
		swapped, ok := swapLaunchers(list, ids)
		if !ok {
			continue
		}

		value, err := marshalJSON(swapped, "")
		if err != nil {
			return nil, err
		}
		setting["value"] = value
		if settings[key], err = marshalJSON(setting, ""); err != nil {
			return nil, err
		}
		changed = true
	}
	if !changed {
		return data, nil
	}

	updated, err := marshalJSON(settings, "    ")
	if err == nil && bytes.HasSuffix(data, []byte("\n")) {
		updated = append(updated, '\n')
	}
	return updated, err
}

// Match Cinnamon's JSON files, which leave HTML characters unescaped.
func marshalJSON(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func without(list []string, others ...[]string) []string {
	var rest []string
	for _, item := range list {
		inOther := func(other []string) bool {
			return slices.Contains(other, item)
		}
		if !slices.ContainsFunc(others, inOther) {
			rest = append(rest, item)
		}
	}
	return rest
}

func topmost(paths []string) []string {
	var top []string
	for _, path := range paths {
		contains := func(other string) bool {
			return strings.HasPrefix(path, other+"/")
		}
		if !slices.ContainsFunc(paths, contains) {
			top = append(top, path)
		}
	}
	return top
}

func tildes(paths []string, home string) []string {
	short := make([]string, len(paths))
	for i, path := range paths {
		if rel, ok := strings.CutPrefix(path, home+"/"); ok {
			path = "~/" + rel
		}
		short[i] = path
	}
	return short
}
