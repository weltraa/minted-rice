//
//  prettier.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"net/url"
	"os"
	"path/filepath"
)

const (
	themeName   = "AeroAqua"
	cursorTheme = "Isla-Coleman-NEET"
	wallpaper   = "glare.jpg"
)

// GTK 4 apps and portals can read GNOME's settings in a Cinnamon session.
var interfaceSchemas = []string{
	"org.cinnamon.desktop.interface",
	"org.gnome.desktop.interface",
}

func SetTheme(env *Environment) error {
	if env.DataDir == "" {
		if err := fetchDataDir(env); err != nil {
			return err
		}
	}
	if _, err := prepareLoginWallpaper(env.RepoDir); err != nil {
		return err
	}
	theme := filepath.Join(env.RepoDir, "themes", themeName)
	icons := filepath.Join(env.RepoDir, "icons", themeName)
	for _, path := range []string{
		filepath.Join(icons, "index.theme"),
		filepath.Join(theme, "gtk-2.0", "gtkrc"),
		filepath.Join(theme, "gtk-3.0", "gtk.css"),
		filepath.Join(theme, "gtk-3.24", "gtk.css"),
		filepath.Join(theme, "gtk-3.24", "lock-screen.css"),
		filepath.Join(theme, "gtk-3.24", "lock-background.jpg"),
		filepath.Join(theme, "cinnamon", "cinnamon.css"),
		filepath.Join(theme, "libadwaita-1.5", "base.css"),
		filepath.Join(theme, "gtk-4.0", "gtk.css"),
	} {
		if _, err := os.Stat(path); err != nil {
			return err
		}
	}
	for _, link := range []struct{ source, directory string }{
		{theme, filepath.Join(env.HomeDir, ".themes")},
		{theme, filepath.Join(env.DataDir, "themes")},
		{icons, filepath.Join(env.HomeDir, ".icons")},
		{icons, filepath.Join(env.DataDir, "icons")},
	} {
		if err := symlink(
			link.source, filepath.Join(link.directory, themeName),
		); err != nil {
			return err
		}
	}
	for _, schema := range interfaceSchemas {
		if err := setSetting(
			schema, "gtk-theme", quote(themeName),
		); err != nil {
			return err
		}
		if err := setSetting(
			schema, "icon-theme", quote(themeName),
		); err != nil {
			return err
		}
	}
	return setSetting("org.cinnamon.theme", "name", quote(themeName))
}

// X clients can look up the default cursor in ~/.icons, including at the
// lock screen after suspend. Some clients read the theme and size from xrdb.
func SetCursor(env *Environment) error {
	icons := filepath.Join(env.HomeDir, ".icons")
	src := filepath.Join(env.RepoDir, "cursors", cursorTheme)
	if err := symlink(src, filepath.Join(icons, cursorTheme)); err != nil {
		return err
	}
	for _, schema := range interfaceSchemas {
		err := setSetting(schema, "cursor-theme", quote(cursorTheme))
		if err != nil {
			return err
		}
		if err := setSetting(schema, "cursor-size", "50"); err != nil {
			return err
		}
	}

	defaultTheme := filepath.Join(icons, "default", "index.theme")
	if err := symlink(
		filepath.Join(env.RepoDir, "dotfiles", "cursor", "index.theme"),
		defaultTheme,
	); err != nil {
		return err
	}
	return setCursorResources(env)

}

// The AeroAqua theme supplies the lock screen background separately.
func SetWallpaper(env *Environment) error {
	path := filepath.Join(env.RepoDir, "wallpapers", wallpaper)
	if _, err := os.Stat(path); err != nil {
		return err
	}
	uri := (&url.URL{Scheme: "file", Path: path}).String()

	const background = "org.cinnamon.desktop.background"
	if err := setSetting(
		background, "picture-uri", quote(uri),
	); err != nil {
		return err
	}
	return setSetting(background+".slideshow", "slideshow-enabled", "false")
}
