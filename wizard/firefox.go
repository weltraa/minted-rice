// Minted Rice Wizard · MIT License.
package wizard

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

func SetUpFirefox(env *Environment) error {
	source := filepath.Join(env.RepoDir, "firefox")
	if err := renderFirefoxStylesheet(env.RepoDir, source); err != nil {
		return err
	}
	files := []string{
		"chrome/userChrome.css",
		"chrome/userContent.css",
		"user.js",
	}
	for _, file := range files {
		src := filepath.Join(source, filepath.Base(file))
		if _, err := os.Stat(src); err != nil {
			return err
		}
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(env.HomeDir, ".config")
	}
	registries := []string{
		filepath.Join(config, "mozilla", "firefox", "profiles.ini"),
		filepath.Join(
			env.HomeDir, ".mozilla", "firefox", "profiles.ini",
		),
	}
	profiles, err := firefoxDefaults(registries)
	if err != nil {
		return err
	}
	if len(profiles) == 0 {
		profile, err := initializeFirefoxProfile(registries)
		if err != nil {
			return err
		}
		profiles = []string{profile}
	}
	for _, selected := range profiles {
		profile, err := filepath.EvalSymlinks(selected)
		if err != nil {
			return err
		}
		if err := withFirefoxLock(profile, func() error {
			if err := captureFirefoxPrefs(
				profile, filepath.Join(source, "user.js"),
			); err != nil {
				return err
			}
			for _, file := range files {
				src := filepath.Join(source, filepath.Base(file))
				dst := filepath.Join(profile, file)
				if err := symlink(src, dst); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// Firefox Home can paint an embedded image from a user stylesheet. Local
// file images may be blocked by the privileged content process.
func renderFirefoxStylesheet(repo, source string) error {
	template, err := os.ReadFile(filepath.Join(source, "userContent.css.in"))
	if err != nil {
		return err
	}
	logo, err := os.ReadFile(filepath.Join(
		repo, "icons", "AeroAqua", "scalable", "apps", "firefox.svg",
	))
	if err != nil {
		return err
	}
	rendered := strings.ReplaceAll(
		string(template), "@FIREFOX_LOGO@",
		base64.StdEncoding.EncodeToString(logo),
	)
	return writeRenderedAsset(
		repo, filepath.Join(source, "userContent.css"), []byte(rendered),
	)
}

// Firefox hashes the UTF-16 path /usr/lib/firefox with CityHash64.
const mintFirefoxInstallID = "4F96D1932A9F858E"

// Direct registration avoids launching Firefox and creating caches.
func initializeFirefoxProfile(registries []string) (string, error) {
	version, err := os.ReadFile("/usr/lib/firefox/application.ini")
	if err != nil {
		return "", fmt.Errorf(
			"read native Mint Firefox installation: %w",
			err,
		)
	}
	registry := registries[0]
	v := regexp.MustCompile(`(?m)^Version=([0-9]+)`).FindSubmatch(version)
	if len(v) == 0 {
		return "", errors.New("missing Firefox application version")
	}
	major, err := strconv.Atoi(string(v[1]))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(
		filepath.Dir(filepath.Dir(registries[1])),
	); err == nil || major < 147 {
		registry = registries[1]
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	root := filepath.Dir(registry)
	installs := filepath.Join(root, "installs.ini")
	for _, name := range []string{registry, installs} {
		if _, err := os.Lstat(name); err == nil {
			return "", fmt.Errorf(
				"select a default Firefox profile in the existing %s",
				name,
			)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	name := strings.ToLower(rand.Text()[:8]) + ".default-release"
	profile := filepath.Join(root, name)
	if err := ensureDirectory(profile, 0700, false); err != nil {
		return "", err
	}
	mapping := "Default=" + name + "\nLocked=1\n"
	contents := []struct{ path, text string }{
		{installs, "[" + mintFirefoxInstallID + "]\n" + mapping},
		{
			registry,
			"[Install" + mintFirefoxInstallID + "]\n" + mapping +
				"\n[Profile0]\nName=default-release\nIsRelative=1\nPath=" + name +
				"\nDefault=1\n\n[General]\nStartWithLastProfile=1\nVersion=2\n",
		},
	}
	for _, file := range contents {
		// Firefox rewrites the registry. Undo must preserve any other
		// profiles registered since setup.
		if err := rememberAction(undoAction{
			Kind:  "desktop-firefox-registry",
			Key:   file.path,
			Value: name,
		}); err != nil {
			return "", err
		}
		if err := publishFirefoxRegistry(
			file.path, file.text,
		); err != nil {
			return "", err
		}
	}
	return profile, nil
}

func publishFirefoxRegistry(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".minted-firefox-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func restoreFirefoxRegistry(a undoAction) error {
	path, err := guardedPath(a.Key, false)
	if err != nil {
		return err
	}
	text, err := readFile(path)
	if err != nil || text == "" {
		return err
	}
	sections := regexp.MustCompile(`(?m)^\[`).Split(text, -1)
	var keep strings.Builder
	keep.WriteString(sections[0])
	hasRegistration, removed := false, false
	for _, raw := range sections[1:] {
		section := "[" + raw
		lines := strings.Split(strings.TrimSpace(section), "\n")
		isProfile := strings.HasPrefix(lines[0], "[Profile") &&
			slices.Contains(lines, "Path="+a.Value)
		isInstall := (lines[0] == "[Install"+mintFirefoxInstallID+"]" ||
			lines[0] == "["+mintFirefoxInstallID+"]") &&
			slices.Contains(lines, "Default="+a.Value)
		if isProfile || isInstall {
			removed = true
			continue
		}
		if lines[0] != "[General]" {
			hasRegistration = true
		}
		keep.WriteString(section)
	}
	if !removed {
		return nil
	}
	// A profile first opened after apply can now contain the user's
	// bookmarks and passwords. Keep it registered as well as on disk.
	profile := filepath.Join(filepath.Dir(path), a.Value)
	entries, err := os.ReadDir(profile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(entries) > 0 {
		if filepath.Base(path) == "profiles.ini" {
			logCmd([]string{"kept Firefox profile registered at", profile})
		}
		return nil
	}
	if !hasRegistration {
		return os.Remove(path)
	}
	if keep.String() == text {
		return nil
	}
	return writeFile(path, keep.String())
}

var prefLine = regexp.MustCompile(
	`(?m)^\s*user_pref\(\s*("(?:[^"\\]|\\.)*")\s*,`,
)

func prefName(line string) string {
	match := prefLine.FindStringSubmatch(line)
	if len(match) == 0 {
		return ""
	}
	var name string
	if json.Unmarshal([]byte(match[1]), &name) != nil {
		return ""
	}
	return name
}

func captureFirefoxPrefs(profile, source string) error {
	prefs, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	previous := map[string]string{}
	for _, match := range prefLine.FindAllSubmatch(prefs, -1) {
		var key string
		if err := json.Unmarshal(match[1], &key); err != nil {
			return err
		}
		previous[key] = ""
	}
	current, err := readFile(filepath.Join(profile, "prefs.js"))
	if err != nil {
		return err
	}
	for line := range strings.Lines(current) {
		key := prefName(line)
		if _, managed := previous[key]; managed {
			previous[key] = strings.TrimRight(line, "\r\n")
		}
	}
	data, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	return rememberAction(
		undoAction{
			Kind:  "desktop-firefox-prefs",
			Key:   profile,
			Value: string(data),
		},
	)
}

// Firefox imports user.js into prefs.js on startup. Remove only those keys
// and restore their original explicit values, retaining other browser changes.
func restoreFirefoxPrefs(a undoAction) error {
	var previous map[string]string
	if err := json.Unmarshal([]byte(a.Value), &previous); err != nil {
		return err
	}
	path, err := guardedPath(filepath.Join(a.Key, "prefs.js"), false)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Dir(path)); errors.Is(
		err,
		os.ErrNotExist,
	) {
		return nil
	} else if err != nil {
		return err
	}
	return withFirefoxLock(filepath.Dir(path), func() error {
		current, err := readFile(path)
		if err != nil {
			return err
		}
		var b strings.Builder
		seen := map[string]bool{}
		for line := range strings.Lines(current) {
			name := prefName(line)
			if old, exists := previous[name]; exists {
				if old != "" && !seen[name] {
					b.WriteString(old + "\n")
				}
				seen[name] = true
			} else {
				b.WriteString(line)
			}
		}
		for key, old := range previous {
			if !seen[key] && old != "" {
				if b.Len() > 0 &&
					!strings.HasSuffix(b.String(), "\n") {
					b.WriteByte('\n')
				}
				b.WriteString(old + "\n")
			}
		}
		if b.String() == current {
			return nil
		}
		return writeFile(path, b.String())
	})
}

// Native Linux Firefox uses an fcntl lock on .parentlock for profile writes.
func acquireFirefoxLock(profile string) (func(), error) {
	path, err := guardedPath(filepath.Join(profile, ".parentlock"), false)
	if err != nil {
		return nil, err
	}
	created := false
	f, err := os.OpenFile(
		path,
		os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW,
		0600,
	)
	if err == nil {
		created = true
	} else if errors.Is(err, os.ErrExist) {
		f, err = os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	}
	if err != nil {
		return nil, err
	}
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0}
	if err := syscall.FcntlFlock(
		f.Fd(), syscall.F_SETLK, &lock,
	); err != nil {
		f.Close()
		return nil, fmt.Errorf(
			"close Firefox and retry to safely change %s: %w",
			profile,
			err,
		)
	}
	return func() {
		if created {
			_ = os.Remove(path)
		}
		_ = f.Close()
	}, nil
}

// Undo may restore several files before it reaches the persisted preferences.
// Check every participating profile before changing the first link. Reusing
// the descriptor matters: closing any fd for .parentlock releases POSIX locks.
var rollbackFirefoxLocks = make(map[string]func())

func lockDesktopProfiles(c *change) (func(), error) {
	release := func() {
		for profile, unlock := range rollbackFirefoxLocks {
			unlock()
			delete(rollbackFirefoxLocks, profile)
		}
	}
	for _, a := range c.Actions {
		if a.Kind != "desktop-firefox-prefs" ||
			rollbackFirefoxLocks[a.Key] != nil {
			continue
		}
		if _, err := os.Stat(a.Key); errors.Is(err, os.ErrNotExist) {
			continue
		}
		unlock, err := acquireFirefoxLock(a.Key)
		if err != nil {
			release()
			return nil, err
		}
		rollbackFirefoxLocks[a.Key] = unlock
	}
	return release, nil
}

func withFirefoxLock(profile string, fn func() error) error {
	if release := rollbackFirefoxLocks[profile]; release != nil {
		err := fn()
		// The journal can remove an empty profile directory once we
		// release our temporary lock.
		if err == nil {
			release()
			delete(rollbackFirefoxLocks, profile)
		}
		return err
	}
	unlock, err := acquireFirefoxLock(profile)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// Newer Firefox uses XDG_CONFIG_HOME. Existing releases may still use
// ~/.mozilla. Prefer the first populated registry in Firefox's search order.
func firefoxDefaults(registries []string) ([]string, error) {
	for _, path := range registries {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var sections []map[string]string
		var current map[string]string
		for line := range strings.Lines(string(data)) {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") &&
				strings.HasSuffix(line, "]") {
				current = map[string]string{
					"section": line[1 : len(line)-1],
				}
				sections = append(sections, current)
			} else if k, v, ok := strings.Cut(line, "="); ok &&
				current != nil {
				current[strings.TrimSpace(k)] =
					strings.TrimSpace(v)
			}
		}
		var installs, legacy, all []string
		for _, s := range sections {
			switch {
			case strings.HasPrefix(s["section"], "Install") &&
				s["Default"] != "":
				installs = append(installs, s["Default"])
			case strings.HasPrefix(s["section"], "Profile") &&
				s["Path"] != "":
				all = append(all, s["Path"])
				if s["Default"] == "1" {
					legacy = append(legacy, s["Path"])
				}
			}
		}
		defaults := installs
		if len(defaults) == 0 {
			defaults = legacy
		}
		if len(defaults) == 0 && len(all) == 1 {
			defaults = all
		}
		if len(defaults) == 0 && len(all) > 1 {
			return nil, fmt.Errorf(
				"select a default Firefox profile in about:profiles before configuring %s",
				path,
			)
		}
		var result []string
		for _, p := range defaults {
			if !filepath.IsAbs(p) {
				p = filepath.Join(
					filepath.Dir(path),
					filepath.FromSlash(p),
				)
			}
			p = filepath.Clean(p)
			info, err := os.Stat(p)
			if err != nil {
				return nil, fmt.Errorf(
					"default Firefox profile: %w",
					err,
				)
			}
			if !info.IsDir() {
				return nil, fmt.Errorf(
					"expected a Firefox profile directory at %s",
					p,
				)
			}
			if !slices.Contains(result, p) {
				result = append(result, p)
			}
		}
		if len(result) > 0 {
			return result, nil
		}
	}
	return nil, nil
}
