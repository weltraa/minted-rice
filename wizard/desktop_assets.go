// Minted Rice Wizard · MIT License.
package wizard

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func linkSystemAsset(source, dest string) error {
	if err := checkDesktopAssetParents(dest); err != nil {
		return err
	}
	if target, err := os.Readlink(dest); err == nil && target == source {
		return claimResource("path", dest)
	}
	if err := ensureParents(dest, true); err != nil {
		return err
	}
	if err := capturePath(dest, true); err != nil {
		return err
	}
	return run(sudo("ln", "-sfT", "--", source, dest))
}

// The boot hook continues reading these files on future kernel upgrades.
// Root must control both their contents and the directory entries.
func trustedDesktopFile(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == 0 && info.Mode().Perm()&022 == 0
}

func checkDesktopAssetParents(path string) error {
	dir := filepath.Dir(path)
	for {
		info, err := os.Lstat(dir)
		if err == nil && (!info.IsDir() || !trustedDesktopFile(info)) {
			return fmt.Errorf(
				"the login and boot assets require a system directory owned and writable only by root at %s",
				dir,
			)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if dir == "/" {
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

// Snapshot bytes already read as the desktop user. Privileged installation
// never follows a path supplied from a user-writable checkout.
func installDesktopAsset(dest string, data []byte) error {
	return installDesktopFile(dest, data, 0644)
}

func installDesktopFile(dest string, data []byte, mode os.FileMode) error {
	if err := checkDesktopAssetParents(dest); err != nil {
		return err
	}
	info, err := os.Lstat(dest)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info != nil && info.Mode() == mode && trustedDesktopFile(info) {
		current, err := os.ReadFile(dest)
		if err != nil {
			return err
		}
		if bytes.Equal(current, data) {
			return claimResource("path", dest)
		}
	}
	if err := ensureParents(dest, true); err != nil {
		return err
	}
	if err := capturePath(dest, true); err != nil {
		return err
	}
	stage := filepath.Join(filepath.Dir(dest), ".minted-rice-"+rand.Text())

	cmd := sudo("install", "-m", fmt.Sprintf("%04o", mode), "/dev/stdin", stage)
	cmd.Stdin = bytes.NewReader(data)
	err = run(cmd)
	if err == nil {
		err = run(sudo("mv", "-T", "--", stage, dest))
	}
	if err != nil {
		_ = run(sudo("rm", "-f", "--", stage))
	}
	return err
}
