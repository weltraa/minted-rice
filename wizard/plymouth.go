//
//  plymouth.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const (
	plymouthThemes = "/usr/share/plymouth/themes"
	cubeTheme      = "minted-cube"
)

// Mint's two-step plugin supplies the passphrase, keyboard and upgrade dialogs.
func SetUpPlymouth(wiz *Wizard) error {
	return setupPlymouth(wiz, plymouthThemes)
}

func setupPlymouth(wiz *Wizard, themes string) error {
	// Hold the theme lock through selection and the initramfs rebuild.
	lock, err := os.Open(themes)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	source := filepath.Join(wiz.Env.RepoDir, "plymouth", cubeTheme)
	names := []string{
		cubeTheme + ".plymouth",
		"bullet.png",
		"capslock.png",
		"entry.png",
		"keyboard.png",
		"keymap-render.png",
		"lock.png",
		"animation-0001.png",
	}
	for i := range 3 * cubeSteps {
		name := fmt.Sprintf("throbber-%04d.png", i+1)
		path := filepath.Join(source, name)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			var frame bytes.Buffer
			if err := png.Encode(&frame, cubeFrame(i)); err != nil {
				return err
			}
			if err := writeRenderedAsset(
				wiz.Env.RepoDir, path, frame.Bytes(),
			); err != nil {
				return err
			}
		}
		names = append(names, name)
	}
	assets := make(map[string][]byte, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			return err
		}
		assets[name] = data
	}
	if err := validateCubeDescriptor(
		string(assets[cubeTheme+".plymouth"]),
	); err != nil {
		return err
	}
	dest := filepath.Join(themes, cubeTheme)
	if err := checkDesktopAssetParents(
		filepath.Join(dest, cubeTheme+".plymouth"),
	); err != nil {
		return err
	}
	if info, err := os.Lstat(dest); err == nil && !info.IsDir() {
		return fmt.Errorf("a directory is required at %s", dest)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var changed []string
	for name, data := range assets {
		current, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		info, statErr := os.Lstat(filepath.Join(dest, name))
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		if info == nil || !info.Mode().IsRegular() ||
			!trustedDesktopFile(info) ||
			!bytes.Equal(current, data) {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	const alternative = "default.plymouth"
	list, err := query("update-alternatives", "--query", alternative)
	if err != nil {
		return err
	}
	descriptor := filepath.Join(dest, cubeTheme+".plymouth")
	entries := strings.Split(list, "\n")
	registered := slices.Contains(entries, "Alternative: "+descriptor)
	selected := slices.Contains(entries, "Value: "+descriptor)

	// A missing stamp forces a retry after an interrupted initramfs build,
	// even when the installed theme and alternative already match.
	stamp := filepath.Join(dest, ".initramfs-current")
	_, err = os.Stat(stamp)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(changed) == 0 && registered && selected && err == nil {
		return nil
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	// Undo runs in reverse order. Restore the files and alternatives first
	// so the last action rebuilds every initrd with the original theme.
	if err := rememberAction(undoAction{
		Kind:   "desktop-initramfs",
		Key:    alternative,
		System: true,
	}); err != nil {
		return err
	}
	if err := ensureDirectory(dest, 0755, true); err != nil {
		return err
	}
	if err := capturePath(stamp, true); err != nil {
		return err
	}
	if err := run(sudo("rm", "-f", "--", stamp)); err != nil {
		return err
	}
	// Mint's stock initramfs hook copies the theme with cp -a. Links to
	// the checkout would remain dangling in the early boot filesystem.
	for _, name := range changed {
		if err := installDesktopAsset(
			filepath.Join(dest, name), assets[name],
		); err != nil {
			return err
		}
	}
	if !registered || !selected {
		if err := captureAlternative(alternative); err != nil {
			return err
		}
	}
	if !registered {
		if err := rememberAction(undoAction{
			Kind:   "desktop-plymouth-candidate",
			Key:    descriptor,
			System: true,
		}); err != nil {
			return err
		}
		if err := run(sudo(
			"update-alternatives", "--install",
			filepath.Join(themes, alternative),
			alternative, descriptor, "100",
		)); err != nil {
			return err
		}
	}
	if !selected {
		if err := run(sudo(
			"update-alternatives", "--set", alternative, descriptor,
		)); err != nil {
			return err
		}
	}
	if err := run(sudo("update-initramfs", "-u", "-k", "all")); err != nil {
		return err
	}
	return run(sudo("touch", "--", stamp))
}

// Mint's privileged hook extracts these values with grep and sed. Only the
// shipped two-step plugin and its fixed system image directory are valid.
func validateCubeDescriptor(text string) error {
	module, images := 0, 0
	for raw := range strings.Lines(text) {
		line := strings.TrimSuffix(raw, "\n")
		if strings.Contains(line, "ModuleName") {
			if line != "ModuleName=two-step" {
				return errors.New(
					"Plymouth theme must use the native two-step plugin",
				)
			}
			module++
		}
		if strings.Contains(line, "ImageDir") {
			if line != "ImageDir="+filepath.Join(
				plymouthThemes,
				cubeTheme,
			) {
				return errors.New(
					"invalid Plymouth theme image directory",
				)
			}
			images++
		}
	}
	if module != 1 || images != 1 {
		return errors.New(
			"expected one ModuleName and one ImageDir in Plymouth descriptor",
		)
	}
	return nil
}
