//
//  installer.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	nanoPath        = "/bin/nano"
	environmentFile = "/etc/environment"
)

// Empty files previously opened in xed.
var nanoMimeTypes = []string{"text/plain", "application/x-zerosize"}

// SetUpNano sets the editor alternative, login defaults, and file associations.
func SetUpNano(wiz *Wizard) error {
	home := wiz.Env.HomeDir

	env, err := readFile(environmentFile)
	if err != nil {
		return err
	}
	vars := setLine(env, "EDITOR=", `EDITOR="nano"`)
	vars = setLine(vars, "VISUAL=", `VISUAL="nano"`)

	isInstalled, isEditor := installed("nano"), nanoIsEditor()
	if !isInstalled || !isEditor || vars != env {
		if err := wiz.askSudo(); err != nil {
			return err
		}
	}
	if !isEditor || !isInstalled {
		if err := captureExistingAlternative("editor"); err != nil {
			return err
		}
	}
	if !isInstalled {
		if err := aptInstall("nano"); err != nil {
			return err
		}
	}
	if !isEditor {
		cmd := sudo("update-alternatives", "--set", "editor", nanoPath)
		if err := run(cmd); err != nil {
			return err
		}
	}
	if vars != env {
		if err := run(sudoWrite(environmentFile, vars)); err != nil {
			return err
		}
	}

	dotfiles := filepath.Join(wiz.Env.RepoDir, "dotfiles", "nano")
	if err := symlink(
		filepath.Join(dotfiles, "selected_editor"),
		filepath.Join(home, ".selected_editor"),
	); err != nil {
		return err
	}
	if err := symlink(
		filepath.Join(dotfiles, "nano.desktop"),
		filepath.Join(wiz.Env.DataDir, "applications", "nano.desktop"),
	); err != nil {
		return err
	}
	for _, mime := range nanoMimeTypes {
		if defaultApp(mime) == "nano.desktop" {
			continue
		}
		config, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		if err := capturePath(
			filepath.Join(config, "mimeapps.list"), false,
		); err != nil {
			return err
		}
		cmd := exec.Command("gio", "mime", mime, "nano.desktop")
		if err := run(cmd); err != nil {
			return err
		}
	}
	return nil
}

// Manual selection prevents a later editor package from taking over.
func nanoIsEditor() bool {
	output, err := query("update-alternatives", "--query", "editor")
	if err != nil {
		return false
	}
	stanzas, err := parseStanzas(strings.NewReader(output))
	if err != nil || len(stanzas) == 0 {
		return false
	}
	return stanzas[0]["Status"] == "manual" &&
		stanzas[0]["Value"] == nanoPath
}

func defaultApp(mime string) string {
	app, err := query("xdg-mime", "query", "default", mime)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(app)
}

func SetUpTmux(wiz *Wizard) error {
	if installed("tmux") {
		return nil
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	return aptInstall("tmux", "--no-remove")
}
