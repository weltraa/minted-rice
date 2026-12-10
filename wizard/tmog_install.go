//
//  tmog_install.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"archive/tar"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Pin both the package reviewed on December 9, 2026 and the binary it supplied.
const (
	tmogDebURL = "https://tmog.org/downloads/TaskManagerOG-1.1.1-amd64.deb"

	tmogDebSHA256    = "f3cf260150830569d0e794741558fc197fbe4cfeec1187d4461faa39f7d3d8fe"
	tmogBinarySHA256 = "bb1ce31f6c2ab154940126e0d4d9d00b4d94bcda9638df405847d6c751f4c961"
	tmogExecutable   = "/opt/tmog/tmog-task-manager"
)

// The launcher grants execute permission only inside its mount namespace.
func installTMOGPayload(wiz *Wizard) error {
	arch, err := query("dpkg", "--print-architecture")
	if err != nil {
		return err
	}
	if strings.TrimSpace(arch) != "amd64" {
		return fmt.Errorf(
			"the audited TMOG build requires amd64, found %s",
			strings.TrimSpace(arch),
		)
	}
	dir := filepath.Dir(tmogExecutable)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || info.Mode().Perm()&0022 != 0 ||
			info.Sys().(*syscall.Stat_t).Uid != 0 {
			return fmt.Errorf(
				"TMOG needs a root-owned directory without group or other write access at %s",
				dir,
			)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	info, err := os.Lstat(tmogExecutable)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0644 ||
			info.Sys().(*syscall.Stat_t).Uid != 0 {
			return fmt.Errorf(
				"unexpected owner, type or mode at %s",
				tmogExecutable,
			)
		}
		if err := verifyTMOGFile(
			tmogExecutable, tmogBinarySHA256,
		); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
		if err := fetchTMOGPayload(wiz, dir); err != nil {
			return err
		}
	default:
		return err
	}
	return installTMOGRuntime(wiz)
}

func fetchTMOGPayload(wiz *Wizard, dir string) error {
	work, cleanup, err := installerTempDir()
	if err != nil {
		return err
	}
	defer cleanup()
	deb := filepath.Join(work, "tmog.deb")
	if err := downloadVendorFile(tmogDebURL, deb); err != nil {
		return err
	}
	payload := filepath.Join(work, "tmog-task-manager")
	if err := unpackVerifiedTMOG(deb, payload); err != nil {
		return err
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	if err := ensureDirectory(dir, 0755, true); err != nil {
		return err
	}
	return publishTMOGFile(payload, tmogExecutable, "0644")
}

func publishTMOGFile(src, dst, mode string) error {
	if err := capturePath(dst, true); err != nil {
		return err
	}
	stage := filepath.Join(filepath.Dir(dst), ".minted-rice-"+rand.Text())
	if err := capturePath(stage, true); err != nil {
		return err
	}
	if err := run(
		sudo("install", "-m", mode, "-T", src, stage),
	); err != nil {
		_ = run(sudo("rm", "-f", "--", stage))
		return err
	}
	if err := run(sudo("mv", "-T", stage, dst)); err != nil {
		_ = run(sudo("rm", "-f", "--", stage))
		return err
	}
	return nil
}

func verifyTMOGFile(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", digest.Sum(nil)) != want {
		return fmt.Errorf("SHA-256 mismatch for %s", path)
	}
	return nil
}

func unpackVerifiedTMOG(deb, dest string) error {
	if err := verifyTMOGFile(deb, tmogDebSHA256); err != nil {
		return err
	}
	// The verified data archive is 16 MiB. Extracting the binary directly
	// avoids running vendor installation scripts.
	data, err := exec.Command("dpkg-deb", "--fsys-tarfile", deb).Output()
	if err != nil {
		return fmt.Errorf("read TMOG Debian archive: %w", err)
	}
	archive := tar.NewReader(bytes.NewReader(data))
	for {
		member, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return errors.New(
				"TMOG binary missing from the audited package",
			)
		}
		if err != nil {
			return err
		}
		if member.Name != "./usr/bin/tmog-task-manager" ||
			member.Typeflag != tar.TypeReg {
			continue
		}
		binary, err := io.ReadAll(archive)
		if err != nil {
			return err
		}
		if fmt.Sprintf(
			"%x",
			sha256.Sum256(binary),
		) != tmogBinarySHA256 {
			return errors.New(
				"SHA-256 mismatch for the TMOG binary",
			)
		}
		return os.WriteFile(dest, binary, 0600)
	}
}

func installTMOGRuntime(wiz *Wizard) error {
	// Mark the runtime packages manual because dpkg has no record of TMOG.
	packages := []string{
		"bubblewrap", "xserver-xephyr",
		"libqt6widgets6t64", "libqt6opengl6t64",
		"libqt6svg6", "qt6-qpa-plugins",
	}
	for _, pkg := range packages {
		if err := requirePackage(pkg); err != nil {
			return err
		}
	}
	auto, err := query(
		"apt-mark",
		append([]string{"showauto"}, packages...)...)
	if err != nil {
		return err
	}
	if strings.TrimSpace(auto) == "" &&
		!slices.ContainsFunc(
			packages,
			func(pkg string) bool { return !installed(pkg) },
		) {
		return nil
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	args := append(
		[]string{"install", "--no-remove", "--no-install-recommends"},
		packages...)
	if _, err := simulate(args...); err != nil {
		if err := aptGet("update"); err != nil {
			return err
		}
	}
	return aptGet(args...)
}
