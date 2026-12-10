//
//  installer_opt.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// dpkg follows directory symlinks during upgrades. Retain the vendor path for
// launchers and maintainer scripts while storing the payload in /opt.
func prepareOptPayload(wiz *Wizard, pkg, name string) error {
	src := filepath.Join("/usr/share", name)
	dst := filepath.Join("/opt", name)
	pending := filepath.Join("/usr/share", ".minted-rice-"+name)
	link := filepath.Join(pending, "link")
	old := filepath.Join(pending, "old")

	// Lock a stable inode shared by unprivileged wizard processes.
	share, err := os.Open(filepath.Dir(src))
	if err != nil {
		return err
	}
	defer share.Close()
	if err := syscall.Flock(int(share.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	from, err := installerPathInfo(src)
	if err != nil {
		return err
	}
	to, err := installerPathInfo(dst)
	if err != nil {
		return err
	}
	stage, err := installerPathInfo(pending)
	if err != nil {
		return err
	}
	for path, info := range map[string]os.FileInfo{
		pending: stage, dst: to,
	} {
		if info == nil {
			continue
		}
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode().Perm()&0022 != 0 ||
			info.Sys().(*syscall.Stat_t).Uid !=
				parent.Sys().(*syscall.Stat_t).Uid {
			return fmt.Errorf(
				"expected a system-owned directory at %s",
				path,
			)
		}
	}
	if stage != nil {
		marker, err := os.Readlink(link)
		if err != nil || marker != dst {
			// An interruption can leave an empty staging directory.
			entries, readErr := os.ReadDir(pending)
			if readErr != nil || len(entries) != 0 {
				return fmt.Errorf(
					"unexpected files at %s",
					pending,
				)
			}
		}
	}

	backup, err := installerPathInfo(old)
	if err != nil {
		return err
	}
	if backup != nil && !backup.IsDir() {
		return fmt.Errorf("unexpected file at %s", old)
	}
	// Keep an older interrupted migration as the rollback baseline.
	if stage != nil {
		for _, path := range []string{src, dst, pending} {
			if err := capturePath(path, true); err != nil {
				return err
			}
		}
	}
	if backup != nil && to == nil {
		// The staged original may be the only remaining copy.
		if err := wiz.askSudo(); err != nil {
			return err
		}
		if from != nil {
			target, err := os.Readlink(src)
			if err != nil || target != dst {
				return fmt.Errorf(
					"cannot restore %s while %s is occupied",
					old,
					src,
				)
			}
			if err := run(sudo("unlink", src)); err != nil {
				return err
			}
		}
		if err := run(sudo(
			"mv", "-T", "--no-clobber", old, src,
		)); err != nil {
			return err
		}
		from, backup = backup, nil
	}
	if backup != nil && from != nil && from.Mode()&fs.ModeSymlink == 0 {
		return fmt.Errorf("both %s and its backup %s exist", src, old)
	}

	if from != nil && from.Mode()&fs.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(src)
		if err != nil || resolved != dst || to == nil {
			return fmt.Errorf(
				"%s already links somewhere other than a usable %s",
				src,
				dst,
			)
		}
		if stage == nil {
			return nil
		}
		// A previous run published the link before cleanup.
		if err := wiz.askSudo(); err != nil {
			return err
		}
		return finishOptMove(pending, false)
	}
	if from != nil {
		owner, err := query("dpkg-query", "-S", src)
		if !from.IsDir() || err != nil ||
			strings.TrimSpace(owner) != pkg+": "+src {
			return fmt.Errorf(
				"%s already exists outside the %s package",
				src,
				pkg,
			)
		}
	}
	if to != nil && stage == nil {
		// dpkg can leave an empty /opt directory after a purge.
		entries, err := os.ReadDir(dst)
		if err != nil || len(entries) != 0 || from != nil {
			return fmt.Errorf(
				"%s already exists; move it aside before relocating %s",
				dst,
				pkg,
			)
		}
	}

	if err := wiz.askSudo(); err != nil {
		return err
	}
	if stage == nil {
		layout := "absent"
		if from != nil {
			layout = "native"
		} else if to != nil {
			layout = "empty-opt"
		}
		if err := rememberAction(undoAction{
			Kind:   "apt-layout",
			Key:    name,
			Value:  layout,
			System: true,
		}); err != nil {
			return err
		}
		if err := run(sudo(
			"mkdir", "-m", "0755", pending,
		)); err != nil {
			return err
		}
	}
	// An interruption after mkdir can leave the stage without its marker.
	if err := run(sudo("ln", "-sfnT", dst, link)); err != nil {
		return err
	}
	copied := false
	switch {
	case from == nil && backup != nil:
		// Use the staged original until the symlink is in place.
		if err := run(sudo(
			"cp", "-aT", "--reflink=auto", old, dst,
		)); err != nil {
			return err
		}
		copied = true
	case from == nil && to == nil:
		if err := run(sudo("mkdir", "-m", "0755", dst)); err != nil {
			return err
		}
	case from != nil:
		opt, err := os.Stat("/opt")
		if err != nil {
			return err
		}
		if from.Sys().(*syscall.Stat_t).Dev ==
			opt.Sys().(*syscall.Stat_t).Dev {
			if to != nil {
				return fmt.Errorf(
					"both %s and %s exist during relocation",
					src,
					dst,
				)
			}
			if err := run(sudo(
				"mv", "-T", "--no-clobber", src, dst,
			)); err != nil {
				return err
			}
		} else {
			// Keep the original until the copy completes.
			if err := run(sudo(
				"cp", "-aT", "--reflink=auto", src, dst,
			)); err != nil {
				return err
			}
			if err := run(sudo(
				"mv", "-T", "--no-clobber", src, old,
			)); err != nil {
				return err
			}
			copied = true
		}
	}
	if err := run(sudo("ln", "-sT", dst, src)); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(src)
	if err != nil || resolved != dst {
		return fmt.Errorf("could not publish %s at %s", dst, src)
	}
	return finishOptMove(pending, copied)
}

func finishOptMove(pending string, copied bool) error {
	old := filepath.Join(pending, "old")
	info, err := installerPathInfo(old)
	if err != nil {
		return err
	}
	if copied || info != nil {
		if err := run(sudo(
			"rm", "-rf", "--one-file-system", old,
		)); err != nil {
			return err
		}
	}
	if err := run(sudo(
		"rm", "-f", filepath.Join(pending, "link"),
	)); err != nil {
		return err
	}
	return run(sudo("rmdir", pending))
}

func installerPathInfo(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

// Use the current payload when undoing relocation to preserve APT upgrades.
func restoreOptLayout(a undoAction) error {
	if a.Key != "code" && a.Key != "spotify" {
		return fmt.Errorf("unknown application layout %q", a.Key)
	}
	src := filepath.Join("/usr/share", a.Key)
	dst := filepath.Join("/opt", a.Key)
	stage := filepath.Join("/usr/share", ".minted-rice-"+a.Key)
	native, err := installerPathInfo(src)
	if err != nil {
		return err
	}
	target, err := installerPathInfo(dst)
	if err != nil {
		return err
	}
	pending, err := installerPathInfo(stage)
	if err != nil {
		return err
	}
	for path, info := range map[string]os.FileInfo{
		dst: target, stage: pending,
	} {
		if info == nil {
			continue
		}
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode().Perm()&0022 != 0 ||
			info.Sys().(*syscall.Stat_t).Uid !=
				parent.Sys().(*syscall.Stat_t).Uid {
			return fmt.Errorf(
				"unexpected directory at %s; preserving its contents",
				path,
			)
		}
	}
	if pending != nil {
		entries, err := os.ReadDir(stage)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			switch entry.Name() {
			case "old", "return":
				if !entry.IsDir() {
					return fmt.Errorf(
						"unexpected file in %s",
						stage,
					)
				}
			case "link":
				marker, err := os.Readlink(
					filepath.Join(stage, "link"),
				)
				if err != nil || marker != dst {
					return fmt.Errorf(
						"unexpected marker in %s",
						stage,
					)
				}
			default:
				return fmt.Errorf(
					"preserving unexpected file %s in %s",
					entry.Name(),
					stage,
				)
			}
		}
	}
	link := native != nil && native.Mode()&fs.ModeSymlink != 0
	if link {
		to, err := os.Readlink(src)
		if err != nil || to != dst {
			return fmt.Errorf("%s no longer points to %s", src, dst)
		}
	}
	switch a.Value {
	case "absent", "empty-opt":
		if native != nil && !link {
			return fmt.Errorf("unexpected file at %s", src)
		}
		if link {
			if err := run(sudo("unlink", src)); err != nil {
				return err
			}
		}
		if a.Value == "absent" && target != nil {
			// Keep user files left in the directory after a purge.
			if err := run(sudo("rmdir", dst)); err != nil {
				return err
			}
		}
	case "native":
		if native == nil || link {
			payload := dst
			if target == nil {
				payload = filepath.Join(stage, "old")
				if old, err := os.Lstat(payload); err != nil ||
					!old.IsDir() {
					return fmt.Errorf(
						"the original %s payload is missing",
						a.Key,
					)
				}
			}
			if pending == nil {
				if err := run(sudo(
					"mkdir", "-m", "0755", stage,
				)); err != nil {
					return err
				}
			}
			// Stage on /usr so the final rename is atomic.
			copyPath := filepath.Join(stage, "return")
			if err := run(sudo(
				"cp", "-aT", "--reflink=auto", "--",
				payload, copyPath,
			)); err != nil {
				return err
			}
			if link {
				if err := run(sudo("unlink", src)); err != nil {
					return err
				}
			}
			if err := run(sudo(
				"mv", "-T", "--no-clobber", "--", copyPath, src,
			)); err != nil {
				return err
			}
			if check, err := os.Lstat(src); err != nil ||
				!check.IsDir() {
				return fmt.Errorf("could not restore %s", src)
			}
		} else if !native.IsDir() {
			return fmt.Errorf("unexpected file at %s", src)
		} else if target != nil && pending == nil {
			return fmt.Errorf(
				"both %s and %s exist outside a pending move",
				src, dst,
			)
		}
		if target != nil {
			if err := run(sudo(
				"rm", "-rf", "--one-file-system", "--", dst,
			)); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unknown initial layout %q", a.Value)
	}
	if info, err := installerPathInfo(stage); err != nil {
		return err
	} else if info != nil {
		return run(sudo("rm", "-rf", "--one-file-system", "--", stage))
	}
	return nil
}
