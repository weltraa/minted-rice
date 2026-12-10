// Minted Rice Wizard · MIT License.
package wizard

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func restoreDesktopAction(a undoAction) error {
	switch a.Kind {
	case "desktop-font-cache":
		return refreshFontCache(a.Key)
	case "desktop-initramfs":
		return run(sudo("update-initramfs", "-u", "-k", "all"))
	case "desktop-plymouth-candidate":
		return run(sudo(
			"update-alternatives", "--remove",
			"default.plymouth", a.Key,
		))
	case "desktop-xresources":
		return restoreCursorResources(a)
	case "desktop-firefox-prefs":
		return restoreFirefoxPrefs(a)
	case "desktop-firefox-registry":
		return restoreFirefoxRegistry(a)
	default:
		return fmt.Errorf("unknown desktop rollback action %q", a.Kind)
	}
}

// An existing .Xresources may contain other settings and #includes.
func setCursorResources(env *Environment) error {
	cursorDir := filepath.Join(env.RepoDir, "dotfiles", "cursor")
	template, err := os.ReadFile(filepath.Join(cursorDir, "Xresources.in"))
	if err != nil {
		return err
	}
	size, err := gsettings(
		"get",
		"org.cinnamon.desktop.interface",
		"cursor-size",
	)
	if err != nil {
		return err
	}
	if _, err := strconv.ParseUint(size, 10, 32); err != nil {
		return fmt.Errorf("invalid Cinnamon cursor size %q", size)
	}
	source := filepath.Join(cursorDir, "Xresources")
	resources := strings.ReplaceAll(string(template), "@CURSOR_SIZE@", size)
	if err := writeRenderedAsset(
		env.RepoDir, source, []byte(resources),
	); err != nil {
		return err
	}
	path := filepath.Join(env.HomeDir, ".Xresources")
	old, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := symlink(source, path); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		if target == source {
			if err := claimResource("path", path); err != nil {
				return err
			}
		} else {
			if !old.Mode().IsRegular() &&
				old.Mode()&os.ModeSymlink == 0 {
				return fmt.Errorf(
					"expected an X resource file at %s",
					path,
				)
			}
			const include = "#include \".Xresources-minted-rice\""
			existing, err := readFile(path)
			if err != nil {
				return err
			}
			if err := symlink(
				source, filepath.Join(
					env.HomeDir, ".Xresources-minted-rice",
				),
			); err != nil {
				return err
			}
			if !strings.Contains(
				"\n"+existing+"\n", "\n"+include+"\n",
			) {
				if err := writeFile(
					path, strings.TrimRight(existing, "\n")+
						"\n"+include+"\n",
				); err != nil {
					return err
				}
			}
		}
	}
	display := os.Getenv("DISPLAY")
	if display == "" {
		return nil
	}
	oldDB, err := query("xrdb", "-display", display, "-global", "-query")
	if err != nil {
		return err
	}
	saved, _ := splitCursorResources(oldDB)
	managed, _ := splitCursorResources(resources)
	if managed == saved {
		return nil
	}
	if err := rememberAction(undoAction{
		Kind:  "desktop-xresources",
		Key:   display,
		Value: saved,
	}); err != nil {
		return err
	}
	cmd := exec.Command(
		"xrdb", "-display", display, "-global", "-nocpp", "-merge", "-",
	)
	cmd.Stdin = strings.NewReader(managed)
	return run(cmd)
}

func splitCursorResources(db string) (managed, other string) {
	var cursor, rest strings.Builder
	for line := range strings.Lines(db) {
		key, _, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(key) {
		case "Xcursor.theme", "Xcursor.size":
			cursor.WriteString(line)
		default:
			rest.WriteString(line)
		}
	}
	return cursor.String(), rest.String()
}

func restoreCursorResources(a undoAction) error {
	// The X server being reverted may differ from the current DISPLAY.
	display := a.Key
	db, err := query("xrdb", "-display", display, "-global", "-query")
	if err != nil {
		if local, ok := strings.CutPrefix(display, ":"); ok {
			number, _, _ := strings.Cut(local, ".")
			if _, statErr := os.Stat(
				filepath.Join("/tmp/.X11-unix", "X"+number),
			); errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
		}
		return err
	}
	current, rest := splitCursorResources(db)
	if current == a.Value {
		return nil
	}
	if a.Value == "" && rest == "" {
		return run(exec.Command(
			"xrdb", "-display", display, "-global", "-remove",
		))
	}
	cmd := exec.Command(
		"xrdb", "-display", display, "-global", "-nocpp", "-load", "-",
	)
	cmd.Stdin = strings.NewReader(rest + a.Value)
	return run(cmd)
}
