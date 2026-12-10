// Minted Rice Wizard · MIT License.
package wizard

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const interRegularFile = "Inter[opsz,wght].ttf"

// Mint's Pango parser handles multi-word families, weights, sizes in px
// or points, and variable axes in these GSettings font descriptions.
const interDescription = `
import sys
import gi
gi.require_version("Pango", "1.0")
from gi.repository import GLib, Pango

value = GLib.Variant.parse(GLib.VariantType.new("s"), sys.argv[1], None, None)
font = Pango.FontDescription.from_string(value.get_string())
font.set_family("Inter")
print(GLib.Variant("s", font.to_string()).print_(True))
`

func SetFont(env *Environment) error {
	source := filepath.Join(env.RepoDir, "font", "Inter")
	dir := filepath.Join(env.DataDir, "fonts", "minted-rice")
	if _, err := exec.LookPath("fc-cache"); err != nil {
		return err
	}
	if err := rememberAction(undoAction{
		Kind: "desktop-font-cache", Key: dir,
	}); err != nil {
		return err
	}
	for _, name := range []string{
		interRegularFile, "Inter-Italic[opsz,wght].ttf",
	} {
		if err := symlink(
			filepath.Join(source, name), filepath.Join(dir, name),
		); err != nil {
			return err
		}
	}

	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(env.HomeDir, ".config")
	}
	const alias = "60-minted-rice-inter.conf"
	if err := symlink(
		filepath.Join(source, alias),
		filepath.Join(config, "fontconfig", "conf.d", alias),
	); err != nil {
		return err
	}
	if err := refreshFontCache(dir); err != nil {
		return err
	}

	for _, setting := range []struct{ schema, key string }{
		{"org.cinnamon.desktop.interface", "font-name"},
		{"org.gnome.desktop.interface", "font-name"},
		{"org.gnome.desktop.interface", "document-font-name"},
		{"org.nemo.desktop", "font"},
		{"org.cinnamon.desktop.wm.preferences", "titlebar-font"},
		{"org.gnome.desktop.wm.preferences", "titlebar-font"},
		{"org.cinnamon.desktop.screensaver", "font-date"},
		{"org.cinnamon.desktop.screensaver", "font-time"},
		{"org.cinnamon.desktop.screensaver", "font-message"},
	} {
		current, err := gsettings("get", setting.schema, setting.key)
		if err != nil {
			return err
		}
		value, err := query("/usr/bin/python3", "-c", interDescription, current)
		if err != nil {
			return err
		}
		if err := setSetting(
			setting.schema, setting.key, strings.TrimSpace(value),
		); err != nil {
			return err
		}
	}
	return nil
}

func refreshFontCache(dir string) error {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		// Undo removed the font directory along with its links.
		return nil
	} else if err != nil {
		return err
	}
	return run(exec.Command("fc-cache", "-f", "--", dir))
}
