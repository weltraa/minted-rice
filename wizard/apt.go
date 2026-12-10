//
//  apt.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// A held package still counts as installed.
func installed(pkg string) bool {
	status, err := query("dpkg-query", "-W",
		"--showformat=${db:Status-Eflag} ${db:Status-Status}", pkg)
	return err == nil && status == "ok installed"
}

// Include packages whose configuration remains after removal.
func sourceFamily(source string) ([]string, error) {
	list, err := query("dpkg-query", "-W", "--showformat="+
		`${db:Status-Abbrev}\t${source:Package}\t${binary:Package}\n`)
	if err != nil {
		return nil, err
	}

	var family []string
	for line := range strings.Lines(list) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(fields) != 3 || fields[1] != source ||
			len(fields[0]) < 2 {
			continue
		}
		// 'n' in the second position means no package files remain.
		if fields[0][1] != 'n' {
			family = append(family, fields[2])
		}
	}
	return family, nil
}

type aptPlan struct {
	removed    []string
	installed  []string
	configured []string
	versions   map[string]string
}

func simulate(args ...string) (aptPlan, error) {
	output, err := query("apt-get", append([]string{"-s"}, args...)...)
	if err != nil {
		return aptPlan{}, err
	}

	return readPlan(output), nil
}

func readPlan(output string) aptPlan {
	plan := aptPlan{versions: map[string]string{}}
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "Purg", "Remv":
			plan.removed = append(plan.removed, fields[1])
		case "Conf":
			plan.configured = append(plan.configured, fields[1])
		case "Inst":
			plan.installed = append(plan.installed, fields[1])
			if _, candidate, ok := strings.Cut(line, " ("); ok {
				versions := strings.Fields(candidate)
				if len(versions) > 0 {
					plan.versions[fields[1]] =
						strings.TrimSuffix(
							versions[0], ")",
						)
				}
			}
		}
	}
	return plan
}

// A concurrent package change can invalidate the saved rollback plan.
func aptGet(args ...string) error {
	for i, arg := range args {
		switch arg {
		case "install", "purge", "satisfy":
			plan, err := simulate(args...)
			if err != nil {
				return err
			}
			if extra := without(
				plan.configured, plan.installed,
			); len(extra) > 0 {
				return fmt.Errorf(
					"finish configuring %s before changing packages",
					strings.Join(extra, " "),
				)
			}
			var explicit []string
			if arg == "install" {
				for _, pkg := range args[i+1:] {
					if !strings.HasPrefix(pkg, "-") {
						explicit = append(explicit, pkg)
					}
				}
			}
			if err := recordPackagePlan(
				plan, explicit, "",
			); err != nil {
				return err
			}
			next, err := simulate(args...)
			if err != nil {
				return err
			}
			if !slices.Equal(plan.removed, next.removed) ||
				!slices.Equal(plan.installed, next.installed) ||
				!slices.Equal(
					plan.configured, next.configured,
				) ||
				!maps.Equal(plan.versions, next.versions) {
				return errors.New(
					"APT's transaction changed while preparing recovery; retry the operation",
				)
			}
			return runApt(args...)
		}
	}
	return runApt(args...)
}

// Rollback runs its own bounded resolver plan without journaling it again.
func runApt(args ...string) error {
	return run(sudo(slices.Concat([]string{
		"env", "DEBIAN_FRONTEND=noninteractive",
		"apt-get", "-y", "-q", "-o", "DPkg::Lock::Timeout=300",
		"-o", "Dpkg::Options::=--force-confold",
	}, args)...))
}

// Refresh stale indexes on the first resolution failure.
func aptInstall(pkg string, options ...string) error {
	if installed(pkg) {
		return nil
	}

	args := slices.Concat([]string{"install"}, options, []string{pkg})
	plan, err := simulate(args...)
	if err != nil {
		if err := aptGet("update"); err != nil {
			return err
		}
		if plan, err = simulate(args...); err != nil {
			return err
		}
	}
	if len(plan.removed) > 0 {
		return fmt.Errorf("installing %s would remove %s",
			pkg, strings.Join(plan.removed, " "))
	}
	return aptGet(args...)
}

func ownedPaths(paths ...string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("dpkg-query", append([]string{"-S"}, paths...)...)
	// Missing ownership is an expected result; its diagnostic is translated.
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()

	// Exit 1 with a missing-path diagnostic is the expected partial result.
	for line := range strings.Lines(stderr.String()) {
		if !strings.HasPrefix(line, "dpkg-query: no path found") {
			return nil, errors.New(
				"dpkg-query: " + strings.TrimSpace(line),
			)
		}
	}
	var exitErr *exec.ExitError
	if err != nil && (!errors.As(err, &exitErr) ||
		exitErr.ExitCode() != 1 || stderr.Len() == 0) {
		return nil, fmt.Errorf("query package ownership: %w", err)
	}

	var owned []string
	for line := range strings.Lines(stdout.String()) {
		_, path, ok := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
		if ok && !strings.HasPrefix(line, "diversion by ") {
			owned = append(owned, path)
		}
	}
	return owned, nil
}

// Continuation lines are skipped because these callers use single-line fields.
func parseStanzas(r io.Reader) ([]map[string]string, error) {
	var stanzas []map[string]string
	stanza := map[string]string{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.TrimSpace(line) == "":
			if len(stanza) > 0 {
				stanzas = append(stanzas, stanza)
				stanza = map[string]string{}
			}
		case line[0] != ' ' && line[0] != '\t':
			if field, value, ok := strings.Cut(line, ":"); ok {
				stanza[field] = strings.TrimSpace(value)
			}
		}
	}
	if len(stanza) > 0 {
		stanzas = append(stanzas, stanza)
	}
	return stanzas, scanner.Err()
}

type aptState struct {
	arch    string              // native architecture
	states  []map[string]string // APT extended_states stanzas
	auto    map[string]bool     // automatically installed packages
	shipped map[string]bool     // nil if installer data is missing
	orphans []string            // unneeded before this purge
}

const extendedStates = "/var/lib/apt/extended_states"

func readAptState() (*aptState, error) {
	arch, err := query("dpkg", "--print-architecture")
	if err != nil {
		return nil, err
	}
	st := &aptState{arch: strings.TrimSpace(arch), auto: map[string]bool{}}

	states, err := readFile(extendedStates)
	if err != nil {
		return nil, err
	}
	st.states, err = parseStanzas(strings.NewReader(states))
	if err != nil {
		return nil, err
	}
	for _, s := range st.states {
		if s["Auto-Installed"] == "1" {
			st.auto[st.name(s["Package"], s["Architecture"])] = true
		}
	}
	st.shipped = st.readShipped()

	// Preserve pre-existing orphans, including old kernels.
	plan, err := simulate("autoremove")
	if err != nil {
		return nil, err
	}
	st.orphans = plan.removed
	return st, nil
}

// The installer record distinguishes shipped libraries from later installs.
func (st *aptState) readShipped() map[string]bool {
	f, err := os.Open("/var/log/installer/initial-status.gz")
	if err != nil {
		return nil
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	stanzas, err := parseStanzas(gz)
	if err != nil {
		return nil
	}

	shipped := map[string]bool{}
	for _, s := range stanzas {
		if s["Status"] == "install ok installed" {
			shipped[st.name(s["Package"], s["Architecture"])] = true
		}
	}
	return shipped
}

// APT qualifies foreign package names with their architecture.
func (st *aptState) name(pkg, arch string) string {
	if arch == "" || arch == "all" || arch == st.arch {
		return pkg
	}
	return pkg + ":" + arch
}

// Mint marks shipped packages as manual. Simulate autoremove on a copy of
// extended_states to preserve the actual package marks.
func (st *aptState) purgePlan(pkgs, keep []string) (aptPlan, error) {
	direct, err := simulate(append([]string{"purge"}, pkgs...)...)
	if err != nil || len(direct.removed) == 0 {
		return direct, err
	}
	deps, err := dependencies(direct.removed)
	if err != nil {
		return aptPlan{}, err
	}

	var candidates, shipped []string
	for _, dep := range deps {
		switch {
		case slices.Contains(direct.removed, dep),
			slices.Contains(keep, dep):
		case st.auto[dep]:
			candidates = append(candidates, dep)
		case st.shipped[dep]:
			shipped = append(shipped, dep)
		}
	}
	// Shipped services such as PipeWire can be useful without reverse
	// dependencies. Only reconsider shipped libraries.
	sections, err := sections(shipped)
	if err != nil {
		return aptPlan{}, err
	}
	for _, pkg := range shipped {
		if isLibrary(pkg, sections[pkg]) {
			candidates = append(candidates, pkg)
		}
	}

	states, err := st.markAuto(candidates)
	if err != nil {
		return aptPlan{}, err
	}
	defer os.Remove(states)

	return simulate(slices.Concat(
		[]string{"-o", "Dir::State::extended_states=" + states},
		[]string{"purge", "--autoremove"}, pkgs,
	)...)
}

func sections(pkgs []string) (map[string]string, error) {
	if len(pkgs) == 0 {
		return nil, nil
	}
	list, err := query("dpkg-query", append([]string{"-W",
		"--showformat=${binary:Package}\t${Section}\n"}, pkgs...)...)
	if err != nil {
		return nil, err
	}

	sections := map[string]string{}
	for line := range strings.Lines(list) {
		pkg, section, _ := strings.Cut(
			strings.TrimSuffix(line, "\n"),
			"\t",
		)
		pkg, _, _ = strings.Cut(pkg, ":")
		sections[pkg] = section[strings.LastIndex(section, "/")+1:]
	}
	return sections, nil
}

func isLibrary(pkg, section string) bool {
	switch section {
	case "libs", "oldlibs", "introspection", "python", "perl", "javascript":
		return true
	}
	name, _, _ := strings.Cut(pkg, ":")
	return strings.HasPrefix(name, "lib") ||
		strings.HasPrefix(name, "gir1.2-") ||
		strings.HasPrefix(name, "python3-") ||
		strings.HasPrefix(name, "gstreamer1.0-") ||
		strings.HasSuffix(name, "-common") ||
		strings.HasSuffix(name, "-data")
}

func (st *aptState) markAuto(pkgs []string) (string, error) {
	slices.Sort(pkgs)
	pkgs = slices.Compact(pkgs)

	var b strings.Builder
	stanza := "Package: %s\nArchitecture: %s\nAuto-Installed: %s\n\n"
	for _, s := range st.states {
		pkg, arch := s["Package"], s["Architecture"]
		if !slices.Contains(pkgs, st.name(pkg, arch)) {
			fmt.Fprintf(&b, stanza, pkg, arch, s["Auto-Installed"])
		}
	}
	for _, pkg := range pkgs {
		name, arch, found := strings.Cut(pkg, ":")
		if !found {
			arch = st.arch
		}
		fmt.Fprintf(&b, stanza, name, arch, "1")
	}

	f, err := os.CreateTemp("", "minted-rice-extended_states-")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(b.String())
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Include transitive Depends, Pre-Depends and Recommends.
func dependencies(pkgs []string) ([]string, error) {
	output, err := query("apt-cache", slices.Concat([]string{
		"depends", "--recurse", "--installed", "--no-suggests",
		"--no-conflicts", "--no-breaks", "--no-replaces",
		"--no-enhances",
	}, pkgs)...)
	if err != nil {
		return nil, err
	}

	// Indentation marks dependencies. Brackets enclose virtual packages.
	var deps []string
	for line := range strings.Lines(output) {
		name := strings.TrimSpace(line)
		if name != "" && line[0] != ' ' && name[0] != '<' {
			deps = append(deps, name)
		}
	}
	return deps, nil
}
