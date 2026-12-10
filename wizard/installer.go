//
//  installer.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"fmt"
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

func SetUpValac(wiz *Wizard) error {
	present := installed("valac")
	if present {
		auto, err := query("apt-mark", "showauto", "valac")
		if err != nil {
			return err
		}
		if strings.TrimSpace(auto) == "" {
			return requirePackage("valac")
		}
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	if !present {
		return aptInstall("valac", "--no-upgrade", "--no-remove")
	}
	// An explicit install marks an existing dependency as manually installed.
	return aptGet("install", "--no-upgrade", "--no-remove", "valac")
}

// Mint 22's Ubuntu package base does not include Fastfetch.
func SetUpFastfetch(wiz *Wizard) error {
	if installed("fastfetch") {
		return nil
	}
	native, err := query("dpkg", "--print-architecture")
	if err != nil {
		return err
	}
	arch := strings.TrimSpace(native)
	var asset, digest string
	switch arch {
	case "amd64":
		asset = "amd64"
		digest = "ed2680d98c2cf32e4f923c957ae5f825" +
			"077b6e92f45c124d3447d4173086b6ce"
	case "arm64":
		asset = "aarch64"
		digest = "b47def2577558128e13a0d3c9785d398" +
			"fa40aca6939f054c8c95aa8d4f4e589d"
	default:
		return fmt.Errorf("unsupported Fastfetch architecture: %s", arch)
	}
	dir, cleanup, err := installerTempDir()
	if err != nil {
		return err
	}
	defer cleanup()
	deb := filepath.Join(dir, "fastfetch.deb")
	const release = "https://github.com/fastfetch-cli/fastfetch/" +
		"releases/download/2.72.0/fastfetch-linux-"
	if err := downloadVendorFile(release+asset+".deb", deb); err != nil {
		return err
	}
	if err := verifyFileSHA256(deb, digest); err != nil {
		return err
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	return installVendorDeb("fastfetch", arch, deb)
}
