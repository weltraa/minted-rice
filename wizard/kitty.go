//
//  kitty.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"os"
	"path/filepath"
)

func SetUpKitty(wiz *Wizard) error {
	if err := requirePackage("kitty"); err != nil {
		return err
	}
	if !installed("kitty") {
		if err := wiz.askSudo(); err != nil {
			return err
		}
		if err := aptInstall(
			"kitty", "--no-install-recommends",
		); err != nil {
			return err
		}
	}
	dir := os.Getenv("KITTY_CONFIG_DIRECTORY")
	if !filepath.IsAbs(dir) {
		config := os.Getenv("XDG_CONFIG_HOME")
		if !filepath.IsAbs(config) {
			config = filepath.Join(wiz.Env.HomeDir, ".config")
		}
		dir = filepath.Join(config, "kitty")
	}
	src := filepath.Join(wiz.Env.RepoDir, "dotfiles", "kitty", "kitty.conf")
	if err := symlink(src, filepath.Join(dir, "kitty.conf")); err != nil {
		return err
	}
	// Cinnamon's compositor supplies the blur behind Kitty's windows.
	const uuid = "kitty-glass@minted-rice"
	if err := linkExtension(&wiz.Env, uuid); err != nil {
		return err
	}
	return enableExtension(uuid)
}
