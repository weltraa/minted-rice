// Minted Rice · MIT License.
package wizard

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

type undoAction struct {
	Kind   string
	Key    string
	Value  string `json:",omitempty"`
	Before string `json:",omitempty"`
	After  string `json:",omitempty"`
	System bool   `json:",omitempty"`
}

type change struct {
	ID        string
	Component string
	Phase     string
	Actions   []undoAction
	Committed bool              `json:",omitempty"`
	RootFiles bool              `json:",omitempty"`
	Kept      []string          `json:",omitempty"`
	archives  map[string]string // Exact versions staged for this component.
}

type journal struct {
	Version  int
	Repo     string
	Changes  []*change
	dir      string
	wiz      *Wizard
	lock     *os.File
	hostLock *os.File
	current  *change
}

var active *journal

func stateDir(home string) string {
	root := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(root) {
		root = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(root, "minted-rice")
}

func openJournal(w *Wizard, mutate bool) (*journal, error) {
	j := &journal{
		Version: 1,
		Repo:    w.Env.RepoDir,
		dir:     stateDir(w.Env.HomeDir),
		wiz:     w,
	}
	if mutate {
		if os.Geteuid() == 0 {
			return nil, errors.New(
				"run minted-rice as your desktop user; it requests sudo when needed",
			)
		}
		// Users have separate journals but share this system-wide lock.
		var err error
		j.hostLock, err = os.Open("/etc/dpkg")
		if err != nil {
			return nil, err
		}
		if err := syscall.Flock(
			int(j.hostLock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB,
		); err != nil {
			j.close()
			return nil, fmt.Errorf(
				"another Minted Rice operation is running: %w",
				err,
			)
		}
		real, err := resolveParent(j.dir, false)
		if err != nil || within(w.Env.RepoDir, real) ||
			within(real, w.Env.RepoDir) {
			j.close()
			return nil, errors.New(
				"the rollback journal must live outside the repository",
			)
		}
		if err := os.MkdirAll(j.dir, 0700); err != nil {
			j.close()
			return nil, err
		}
		info, err := os.Lstat(j.dir)
		if err != nil || !info.IsDir() ||
			info.Mode().Perm()&0077 != 0 ||
			info.Sys().(*syscall.Stat_t).Uid != uint32(
				os.Getuid(),
			) {
			j.close()
			return nil, fmt.Errorf(
				"expected a private, user-owned journal directory at %s",
				j.dir,
			)
		}
		j.lock, err = os.Open(j.dir)
		if err != nil {
			j.close()
			return nil, err
		}
		if err := syscall.Flock(
			int(j.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB,
		); err != nil {
			j.close()
			return nil, err
		}
	}
	raw, err := os.ReadFile(filepath.Join(j.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		j.close()
		return nil, err
	}
	var saved journal
	if err = json.Unmarshal(raw, &saved); err != nil || saved.Version != 1 ||
		!filepath.IsAbs(saved.Repo) {
		j.close()
		return nil, fmt.Errorf(
			"unreadable or unsupported journal at %s",
			j.dir,
		)
	}
	j.Changes, j.Repo = saved.Changes, saved.Repo
	seenNames, seenIDs := map[string]bool{}, map[string]bool{}
	for _, c := range j.Changes {
		if c == nil || len(c.ID) != 26 ||
			strings.ContainsAny(c.ID, "/\\.") ||
			!slices.Contains([]string{
				"applying", "applied", "undoing", "cleaning",
			}, c.Phase) {
			j.close()
			return nil, errors.New(
				"invalid component in rollback journal",
			)
		}
		if seenNames[c.Component] || seenIDs[c.ID] ||
			!slices.ContainsFunc(
				components,
				func(item component) bool {
					return item.name == c.Component
				},
			) ||
			!c.RootFiles && slices.ContainsFunc(
				c.Actions, privilegedAction,
			) {
			j.close()
			return nil, errors.New(
				"inconsistent rollback journal; backups have been retained",
			)
		}
		seenNames[c.Component], seenIDs[c.ID] = true, true
	}
	if mutate && len(j.Changes) > 0 && j.Repo != w.Env.RepoDir {
		j.close()
		return nil, fmt.Errorf(
			"active changes belong to %s; use --repo to select that checkout",
			j.Repo,
		)
	}
	j.Repo = w.Env.RepoDir
	return j, nil
}

func (j *journal) close() {
	if j.lock != nil {
		j.lock.Close()
	}
	if j.hostLock != nil {
		j.hostLock.Close()
	}
}
func (j *journal) save() error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(j.dir, ".state-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()
	if _, err = f.Write(b); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(
		name, filepath.Join(j.dir, "state.json"),
	); err != nil {
		return err
	}
	return j.lock.Sync()
}
func (j *journal) find(name string) *change {
	for _, c := range j.Changes {
		if c.Component == name {
			return c
		}
	}
	return nil
}

func (j *journal) begin(name string) error {
	c := &change{Component: name, ID: rand.Text(), Phase: "applying"}
	j.Changes = append(j.Changes, c)
	j.current = c
	return j.save()
}
func rememberAction(a undoAction) error {
	if active == nil || active.current == nil {
		return errors.New(
			"mutation requires an active rollback journal",
		)
	}
	c := active.current
	if c.Phase != "applying" {
		return nil
	}
	for _, old := range c.Actions {
		if old.Kind == a.Kind && old.Key == a.Key {
			return nil
		}
	}
	if privilegedAction(a) {
		if err := sealAction(a); err != nil {
			return err
		}
	}
	c.Actions = append(c.Actions, a)
	if err := active.save(); err != nil {
		c.Actions = c.Actions[:len(c.Actions)-1]
		return err
	}
	return saveOrder(c, c.Actions)
}
func privilegedAction(a undoAction) bool {
	return a.System || a.Kind == "alternative" ||
		a.Kind == "desktop-initramfs" ||
		a.Kind == "desktop-plymouth-candidate" ||
		strings.HasPrefix(a.Kind, "apt-") && a.Kind != "apt-package"
}

// Privileged undo requires a root-owned record from the original apply.
func recordSeal(a undoAction) string {
	data, _ := json.Marshal(a)
	hash := sha256.Sum256(data)
	return filepath.Join(
		rootArtifactDir(),
		"records",
		hex.EncodeToString(hash[:]),
	)
}
func sealAction(a undoAction) error {
	if err := active.wiz.askSudo(); err != nil {
		return err
	}
	if !active.current.RootFiles {
		active.current.RootFiles = true
		if err := active.save(); err != nil {
			return err
		}
	}
	file := recordSeal(a)
	if err := checkedCmd(sudo(
		"install", "-d", "-m", "0700", "--", filepath.Dir(file),
	)); err != nil {
		return err
	}
	return checkedCmd(sudo("touch", "--", file))
}
func verifyAction(a undoAction) error {
	if !privilegedAction(a) {
		return nil
	}
	if err := active.wiz.askSudo(); err != nil {
		return err
	}
	if !active.current.Committed {
		a.After = ""
	}
	if err := checkedCmd(sudo("test", "-f", recordSeal(a))); err != nil {
		return fmt.Errorf(
			"no matching privileged rollback record for %s %s",
			a.Kind,
			a.Key,
		)
	}
	return nil
}

func journalArtifactDir() (string, error) {
	if active == nil || active.current == nil {
		return "", errors.New("no active component")
	}
	dir := filepath.Join(active.dir, active.current.ID)
	return dir, os.MkdirAll(dir, 0700)
}
func rootArtifactDir() string {
	return filepath.Join(
		"/var/lib/minted-rice/undo",
		strconv.Itoa(os.Getuid()),
		active.current.ID,
	)
}
func backupPath(a undoAction) string {
	root := filepath.Join(active.dir, active.current.ID)
	if a.System {
		root = rootArtifactDir()
	}
	key := sha256.Sum256([]byte(a.Key))
	return filepath.Join(
		root,
		"files",
		hex.EncodeToString(key[:]),
		filepath.Base(a.Key),
	)
}

func within(root, path string) bool {
	return path == root ||
		strings.HasPrefix(path, strings.TrimSuffix(root, "/")+"/")
}

// Resolve only the parent so undo can remove a dangling link by name.
func resolveParent(path string, system bool) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path ||
		path == "/" {
		return "", fmt.Errorf(
			"expected a clean absolute destination: %q",
			path,
		)
	}
	parent := filepath.Dir(path)
	result, err := query("realpath", "-m", "--", parent)
	if err != nil && system {
		result, err = query(
			"sudo",
			"-n",
			"realpath",
			"-m",
			"--",
			parent,
		)
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(
		strings.TrimSuffix(result, "\n"),
		filepath.Base(path),
	), nil
}
func guardedPath(path string, system bool) (string, error) {
	if active == nil {
		return "", errors.New("no active rollback journal")
	}
	dst, err := resolveParent(path, system)
	if err != nil {
		return "", err
	}
	state, err := resolveParent(active.dir, false)
	if err != nil {
		return "", err
	}
	for _, p := range []string{
		active.wiz.Env.RepoDir, state, "/var/lib/minted-rice/undo",
	} {
		if within(p, dst) || within(dst, p) {
			return "", fmt.Errorf(
				"refusing to change protected path %s",
				dst,
			)
		}
	}
	return dst, nil
}
func commandFor(system bool, name string, args ...string) *exec.Cmd {
	if system {
		return sudo(append([]string{name}, args...)...)
	}
	return exec.Command(name, args...)
}
func checkedCmd(cmd *exec.Cmd) error {
	b, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf(
			"%s: %w%s",
			commandName(cmd.Args),
			err,
			lastLines(string(b)),
		)
	}
	return nil
}
func pathExists(path string, system bool) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if system && errors.Is(err, os.ErrPermission) {
		for _, test := range []string{"-e", "-L"} {
			cmd := commandFor(true, "test", test, path)
			err = cmd.Run()
			if err == nil {
				return true, nil
			}
			var ex *exec.ExitError
			if !errors.As(err, &ex) || ex.ExitCode() != 1 {
				return false, err
			}
		}
		return false, nil
	}
	return false, err
}
func pathDigest(path string, system bool) (string, error) {
	exists, err := pathExists(path, system)
	if err != nil || !exists {
		return "absent", err
	}
	// Hash link targets and file metadata. Ignore timestamps so a restored
	// copy still matches the baseline.
	cmd := commandFor(
		system,
		"tar",
		"--sort=name",
		"--numeric-owner",
		"--mtime=@0",
		"--format=pax",
		"--pax-option=exthdr.name=%d/PaxHeaders/%f,delete=atime,delete=ctime",
		"--acls",
		"--xattrs",
		"-cf",
		"-",
		"-C",
		filepath.Dir(path),
		"--",
		filepath.Base(path),
	)
	h := sha256.New()
	cmd.Stdout = h
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("fingerprint %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func capturePath(path string, system bool) error {
	if active == nil || active.current == nil {
		return errors.New("no active component")
	}
	if active.current.Phase != "applying" {
		return nil
	}
	if system {
		if err := active.wiz.askSudo(); err != nil {
			return err
		}
	}
	dst, err := guardedPath(path, system)
	if err != nil {
		return err
	}
	for _, a := range active.current.Actions {
		if a.Kind == "path" && a.Key == dst {
			return nil
		}
	}
	before, err := pathDigest(dst, system)
	if err != nil {
		return err
	}
	a := undoAction{Kind: "path", Key: dst, Before: before, System: system}
	if before != "absent" {
		if system && !active.current.RootFiles {
			active.current.RootFiles = true
			if err := active.save(); err != nil {
				return err
			}
		}
		backup := backupPath(a)
		if err := checkedCmd(commandFor(
			system, "install", "-d", "-m", "0700", "--",
			filepath.Dir(backup),
		)); err != nil {
			return err
		}
		if err := checkedCmd(commandFor(
			system, "cp", "-aT", "--reflink=auto", "--",
			dst, backup,
		)); err != nil {
			return err
		}
		// Another process may have changed the file during the copy.
		after, err := pathDigest(dst, system)
		if err != nil {
			return err
		}
		copied, err := pathDigest(backup, system)
		if err != nil {
			return err
		}
		if after != before || copied != before {
			return fmt.Errorf(
				"%s changed while capturing its baseline",
				dst,
			)
		}
		if err := checkedCmd(commandFor(
			system, "sync", "-f", filepath.Dir(backup),
		)); err != nil {
			return err
		}
	}
	return rememberAction(a)
}
func ensureParents(path string, system bool) error {
	return ensureDirectory(filepath.Dir(path), 0755, system)
}

func ensureDirectory(path string, perm os.FileMode, system bool) error {
	exists, err := pathExists(path, system)
	if err != nil {
		return err
	}
	if exists {
		check := commandFor(system, "test", "-d", path)
		if err := check.Run(); err != nil {
			return fmt.Errorf("expected directory at %s", path)
		}
		return nil
	}
	if err := ensureParents(path, system); err != nil {
		return err
	}
	dst, err := guardedPath(path, system)
	if err != nil {
		return err
	}
	if err := rememberAction(undoAction{
		Kind: "parent", Key: dst, System: system,
	}); err != nil {
		return err
	}
	return checkedCmd(
		commandFor(
			system,
			"mkdir",
			"-m",
			fmt.Sprintf("%04o", perm.Perm()),
			"--",
			dst,
		),
	)
}
func captureDconf(path string) error {
	v, err := readDconf(path)
	if err != nil {
		return err
	}
	return rememberAction(undoAction{Kind: "dconf", Key: path, Value: v})
}
func readDconf(path string) (string, error) {
	if !strings.HasPrefix(path, "/") || path == "/" {
		return "", fmt.Errorf("invalid dconf path %q", path)
	}
	if strings.HasSuffix(path, "/") {
		return query("dconf", "dump", path)
	}
	return query("dconf", "read", path)
}
func alternativeValue(name string) (string, error) {
	v, err := query("update-alternatives", "--query", name)
	if err != nil {
		list, listErr := query(
			"update-alternatives",
			"--get-selections",
		)
		if listErr != nil {
			return "", err
		}
		for line := range strings.Lines(list) {
			f := strings.Fields(line)
			if len(f) > 0 && f[0] == name {
				return "", err
			}
		}
		return "", nil
	}
	status, value := "", ""
	for line := range strings.Lines(v) {
		if s, ok := strings.CutPrefix(
			strings.TrimSpace(line), "Status: ",
		); ok {
			status = s
		}
		if s, ok := strings.CutPrefix(
			strings.TrimSpace(line), "Value: ",
		); ok {
			value = s
		}
	}
	if status != "auto" && (status != "manual" || value == "") {
		return "", fmt.Errorf("invalid alternative %s", name)
	}
	return status + "\n" + value, nil
}
func captureAlternative(name string) error {
	v, err := alternativeValue(name)
	if err != nil {
		return err
	}
	if v == "" {
		return fmt.Errorf("no alternative registered for %s", name)
	}
	return rememberAction(
		undoAction{
			Kind:   "alternative",
			Key:    name,
			Value:  v,
			System: true,
		},
	)
}

func (j *journal) commit() error {
	for i, a := range j.current.Actions {
		switch a.Kind {
		case "path":
			after, err := pathDigest(a.Key, a.System)
			if err != nil {
				return err
			}
			j.current.Actions[i].After = after
		case "alternative":
			v, err := alternativeValue(a.Key)
			if err != nil {
				return err
			}
			j.current.Actions[i].After = v
		case "dconf":
			v, err := readDconf(a.Key)
			if err != nil {
				return err
			}
			j.current.Actions[i].After = v
		}
	}
	for _, a := range j.current.Actions {
		if privilegedAction(a) && a.After != "" {
			if err := sealAction(a); err != nil {
				return err
			}
		}
	}
	if err := saveOrder(j.current, j.current.Actions); err != nil {
		return err
	}
	j.current.Committed = true
	j.current.Phase = "applied"
	return j.save()
}

// Claim an existing resource if another component supplied it. Undo checks
// these claims before taking a shared resource away.
func claimResource(kind, key string) error {
	if active == nil || active.current == nil {
		return errors.New("no active component")
	}
	if kind == "path" {
		var err error
		key, err = resolveParent(key, false)
		if err != nil {
			return err
		}
	}
	a := undoAction{Kind: "uses-" + kind, Key: key}
	for _, c := range active.Changes {
		if c == active.current {
			continue
		}
		for _, old := range c.Actions {
			if overlap(a, old) {
				return rememberAction(a)
			}
		}
	}
	return nil
}

func overlap(a, b undoAction) bool {
	a.Kind = strings.TrimPrefix(a.Kind, "uses-")
	b.Kind = strings.TrimPrefix(b.Kind, "uses-")
	if (a.Kind == "path" || a.Kind == "parent") &&
		(b.Kind == "path" || b.Kind == "parent") {
		return within(a.Key, b.Key) || within(b.Key, a.Key)
	}
	if a.Kind == "dconf" && b.Kind == "dconf" {
		return a.Key == b.Key ||
			strings.HasSuffix(a.Key, "/") &&
				strings.HasPrefix(b.Key, a.Key) ||
			strings.HasSuffix(b.Key, "/") &&
				strings.HasPrefix(a.Key, b.Key)
	}
	return a.Kind == b.Kind && a.Key == b.Key
}
func (j *journal) undo(c *change) error {
	j.current = c
	if c.Phase == "cleaning" {
		if len(c.Actions) != 0 {
			return errors.New(
				"invalid pending cleanup with remaining actions",
			)
		}
		exists, err := pathExists(
			filepath.Dir(orderPath(c)),
			c.RootFiles,
		)
		if err != nil {
			return err
		}
		if exists {
			if err := verifyOrder(c); err != nil {
				return err
			}
		}
		return j.finishUndo(c)
	}
	if err := verifyOrder(c); err != nil {
		return err
	}
	release, err := lockDesktopProfiles(c)
	if err != nil {
		return err
	}
	defer release()
	for _, a := range c.Actions {
		if err := verifyAction(a); err != nil {
			return err
		}
	}
	if c.Phase == "applied" {
		for _, a := range c.Actions {
			switch a.Kind {
			case "path":
				if a.System {
					if err := j.wiz.askSudo(); err != nil {
						return err
					}
				}
				dst, err := guardedPath(a.Key, a.System)
				if err != nil {
					return err
				}
				if dst != a.Key {
					return fmt.Errorf(
						"parent of %s has moved",
						a.Key,
					)
				}
				now, err := pathDigest(dst, a.System)
				if err != nil {
					return err
				}
				if now != a.After && now != a.Before &&
					!j.wiz.SaveEdits {
					return fmt.Errorf(
						"%s changed since apply; use undo --save-edits to preserve the new contents",
						a.Key,
					)
				}
			case "dconf", "alternative":
				read := readDconf
				if a.Kind == "alternative" {
					read = alternativeValue
				}
				now, err := read(a.Key)
				if err != nil {
					return err
				}
				if now != a.After && now != a.Value &&
					!j.wiz.SaveEdits {
					return fmt.Errorf(
						"%s changed since apply; use undo --save-edits to preserve the new value",
						a.Key,
					)
				}
			}
		}
	}
	c.Phase = "undoing"
	if err := j.save(); err != nil {
		return err
	}
	for len(c.Actions) > 0 {
		i := len(c.Actions) - 1
		a := c.Actions[i]
		logCmd([]string{"restore", a.Kind, a.Key})
		if err := restoreAction(a); err != nil {
			return err
		}
		if err := saveOrder(c, c.Actions[:i]); err != nil {
			return err
		}
		c.Actions = c.Actions[:i]
		if err := j.save(); err != nil {
			return err
		}
	}
	c.Phase = "cleaning"
	if err := j.save(); err != nil {
		return err
	}
	return j.finishUndo(c)
}

func (j *journal) finishUndo(c *change) error {
	if err := os.RemoveAll(filepath.Join(j.dir, c.ID)); err != nil {
		return err
	}
	if c.RootFiles {
		if err := j.wiz.askSudo(); err != nil {
			return err
		}
		if err := checkedCmd(sudo(
			"rm", "-rf", "--one-file-system", "--",
			rootArtifactDir(),
		)); err != nil {
			return err
		}
	}
	j.Changes = slices.DeleteFunc(
		j.Changes,
		func(e *change) bool { return e == c },
	)
	j.current = nil
	return j.save()
}

// Save edits made after an interrupted command outside the transaction so
// they survive its cleanup.
func rescuePath(a undoAction, now string) error {
	if now == "absent" || now == a.Before ||
		active.current.Committed && now == a.After {
		return nil
	}
	root := filepath.Join(active.dir, "recovered", active.current.ID)
	if a.System {
		root = filepath.Join(
			"/var/lib/minted-rice/recovered",
			strconv.Itoa(os.Getuid()),
			active.current.ID,
		)
	}
	key := sha256.Sum256([]byte(a.Key))
	dest := filepath.Join(
		root,
		hex.EncodeToString(key[:]),
		now,
		filepath.Base(a.Key),
	)
	if err := checkedCmd(commandFor(
		a.System, "install", "-d", "-m", "0700", "--",
		filepath.Dir(dest),
	)); err != nil {
		return err
	}
	if err := checkedCmd(commandFor(
		a.System, "cp", "-aT", "--reflink=auto", "--", a.Key, dest,
	)); err != nil {
		return err
	}
	got, err := pathDigest(dest, a.System)
	if err != nil {
		return err
	}
	if got != now {
		return fmt.Errorf(
			"could not preserve changed contents of %s",
			a.Key,
		)
	}
	logCmd([]string{"preserved", a.Key, "at", dest})
	return nil
}

func rescueSetting(a undoAction, now string) error {
	if now == "" || now == a.Value ||
		active.current.Committed && now == a.After {
		return nil
	}
	dir := filepath.Join(active.dir, "recovered", active.current.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	key := sha256.Sum256([]byte(a.Key + "\x00" + now))
	dest := filepath.Join(dir, hex.EncodeToString(key[:])+"."+a.Kind)
	if err := os.WriteFile(dest, []byte(a.Key+"\n"+now), 0600); err != nil {
		return err
	}
	logCmd([]string{"preserved", a.Key, "at", dest})
	return nil
}

func restoreAction(a undoAction) error {
	if a.Kind == "uses-path" || a.Kind == "uses-dconf" {
		return nil
	}
	if a.System {
		if err := active.wiz.askSudo(); err != nil {
			return err
		}
	}
	switch a.Kind {
	case "parent", "path":
		dst, err := guardedPath(a.Key, a.System)
		if err != nil {
			return err
		}
		if dst != a.Key {
			return fmt.Errorf("parent of %s has moved", a.Key)
		}
		if a.Kind == "parent" {
			// The user may have added files here since apply.
			exists, err := pathExists(dst, a.System)
			if err != nil || !exists {
				return err
			}
			return checkedCmd(
				commandFor(
					a.System,
					"rmdir",
					"--ignore-fail-on-non-empty",
					"--",
					dst,
				),
			)
		}
		now, err := pathDigest(dst, a.System)
		if err != nil {
			return err
		}
		if a.Before == now {
			return nil
		}
		if a.Before != "absent" {
			if got, err := pathDigest(
				backupPath(a), a.System,
			); err != nil ||
				got != a.Before {
				return fmt.Errorf(
					"missing or damaged rollback copy of %s",
					dst,
				)
			}
		}
		if err := rescuePath(a, now); err != nil {
			return err
		}
		if err := checkedCmd(commandFor(
			a.System, "rm", "-rf", "--one-file-system", "--", dst,
		)); err != nil {
			return err
		}
		if a.Before != "absent" {
			if err := checkedCmd(commandFor(
				a.System, "mkdir", "-p", "--",
				filepath.Dir(dst),
			)); err != nil {
				return err
			}
			return checkedCmd(commandFor(
				a.System, "cp", "-aT", "--reflink=auto", "--",
				backupPath(a), dst,
			))
		}
	case "dconf":
		current, err := readDconf(a.Key)
		if err != nil {
			return err
		}
		if err := rescueSetting(a, current); err != nil {
			return err
		}
		if strings.HasSuffix(a.Key, "/") {
			if err := checkedCmd(exec.Command(
				"dconf", "reset", "-f", a.Key,
			)); err != nil {
				return err
			}
			if a.Value != "" {
				cmd := exec.Command("dconf", "load", a.Key)
				cmd.Stdin = strings.NewReader(a.Value)
				return checkedCmd(cmd)
			}
		} else if a.Value == "" {
			return checkedCmd(exec.Command("dconf", "reset", a.Key))
		} else {
			return checkedCmd(exec.Command(
				"dconf", "write", a.Key,
				strings.TrimSuffix(a.Value, "\n"),
			))
		}
	case "alternative":
		now, err := alternativeValue(a.Key)
		if err != nil {
			return err
		}
		if now == a.Value {
			return nil
		}
		if err := rescueSetting(a, now); err != nil {
			return err
		}
		mode, value, _ := strings.Cut(a.Value, "\n")
		if mode == "auto" {
			return checkedCmd(
				sudo("update-alternatives", "--auto", a.Key),
			)
		}
		return checkedCmd(
			sudo("update-alternatives", "--set", a.Key, value),
		)
	default:
		if strings.HasPrefix(a.Kind, "apt-") {
			return restorePackageAction(a)
		}
		if strings.HasPrefix(a.Kind, "desktop-") {
			return restoreDesktopAction(a)
		}
		return fmt.Errorf("unknown rollback action %q", a.Kind)
	}
	return nil
}
