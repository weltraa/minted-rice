//
//  tmog.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const tmogLauncher = "/opt/tmog/minted-rice-monitor"

func tmogPreferencesPath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(
		config,
		"minted-rice",
		"tmog",
		"settings.json",
	), nil
}

// SetUpTMOG installs the free client with a sandboxed desktop launcher.
func SetUpTMOG(wiz *Wizard) error {
	if installed("taskmanagerog") {
		return errors.New(
			"the standalone taskmanagerog package has an unrestricted launcher; remove it before setting up the restricted TMOG viewer",
		)
	}
	prefs, err := tmogPreferencesPath()
	if err != nil {
		return err
	}
	if err := installTMOGPayload(wiz); err != nil {
		return err
	}
	if err := installTMOGLauncher(wiz); err != nil {
		return err
	}
	assets := filepath.Join(wiz.Env.RepoDir, "dotfiles", "tmog")
	if err := symlink(
		filepath.Join(assets, "settings.json"), prefs,
	); err != nil {
		return err
	}
	const desktop = "minted-rice-tmog.desktop"
	return symlink(
		filepath.Join(assets, desktop),
		filepath.Join(wiz.Env.DataDir, "applications", desktop),
	)
}

// A copy survives removal of the temporary executable built by go run.
func installTMOGLauncher(wiz *Wizard) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	info, err := os.Lstat(tmogLauncher)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0755 ||
			info.Sys().(*syscall.Stat_t).Uid != 0 {
			return fmt.Errorf(
				"unexpected type, permissions or owner of %s",
				tmogLauncher,
			)
		}
		if output, err := exec.Command(
			"cmp", "-s", "--", self, tmogLauncher,
		).CombinedOutput(); err == nil {
			return nil
		} else if exit, ok := err.(*exec.ExitError); !ok ||
			exit.ExitCode() != 1 {
			return fmt.Errorf(
				"compare TMOG launcher: %w %s", err, output,
			)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	return publishTMOGFile(self, tmogLauncher, "0755")
}
