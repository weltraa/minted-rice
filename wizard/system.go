//
//  system.go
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
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func query(name string, args ...string) (string, error) {
	output, err := exec.Command(name, args...).Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		err = fmt.Errorf("%w%s", err, lastLines(string(exitErr.Stderr)))
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return string(output), nil
}

func run(cmd *exec.Cmd) error {
	if len(cmd.Args) == 4 && cmd.Args[0] == "sudo" && cmd.Args[2] == "tee" {
		content, err := io.ReadAll(cmd.Stdin)
		if err != nil {
			return err
		}
		return replaceText(cmd.Args[3], string(content), true)
	}
	logCmd(cmd.Args)

	var output bytes.Buffer
	if cmd.Stdout == nil {
		cmd.Stdout = &output
	}
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		name := commandName(cmd.Args)
		return fmt.Errorf(
			"%s: %w%s",
			name,
			err,
			lastLines(output.String()),
		)
	}
	return nil
}

// Only askSudo may prompt. A background prompt would be hidden by the spinner.
func sudo(args ...string) *exec.Cmd {
	return exec.Command("sudo", append([]string{"-n"}, args...)...)
}

// run routes this write through the journal before replacing the file.
func sudoWrite(path, content string) *exec.Cmd {
	cmd := sudo("tee", path)
	cmd.Stdin = strings.NewReader(content)
	cmd.Stdout = io.Discard
	return cmd
}

func (w *Wizard) askSudo() error {
	if exec.Command("sudo", "-n", "-v").Run() == nil {
		return nil
	}
	return w.pause(func() error {
		cmd := exec.Command("sudo", "-v")
		cmd.Stdin, cmd.Stdout, cmd.Stderr =
			os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("sudo: %w", err)
		}
		return nil
	})
}

func (w *Wizard) pause(fn func() error) error {
	w.StopSpinner()
	defer w.StartSpinner()
	return fn()
}

// A missing config starts with empty content.
func readFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

func writeFile(
	path, content string,
) error {
	return replaceText(path, content, false)
}

func replaceText(path, content string, system bool) error {
	current, err := os.ReadFile(path)
	if err == nil && string(current) == content {
		return claimResource("path", path)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := ensureParents(path, system); err != nil {
		return err
	}
	if err := capturePath(path, system); err != nil {
		return err
	}
	logCmd([]string{"write", path})
	dir := filepath.Dir(path)
	mk := commandFor(
		system,
		"mktemp",
		"-d",
		"--",
		filepath.Join(dir, ".minted-rice-XXXXXXXXXX"),
	)
	out, err := mk.Output()
	if err != nil {
		return err
	}
	stage := strings.TrimSpace(string(out))
	defer checkedCmd(commandFor(system, "rm", "-rf", "--", stage))
	dest := filepath.Join(stage, "new")
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		// A separate inode preserves other hard links to the original.
		if err := checkedCmd(commandFor(
			system, "cp", "--preserve=all", "--", path, dest,
		)); err != nil {
			return err
		}
	} else if err := checkedCmd(commandFor(
		system, "install", "-m", "0644", "/dev/null", dest,
	)); err != nil {
		return err
	}
	cmd := commandFor(system, "tee", "--", dest)
	cmd.Stdin = strings.NewReader(content)
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return err
	}
	return checkedCmd(commandFor(system, "mv", "-fT", "--", dest, path))
}

func editFile(path string, system bool, edit func(string) string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	updated := edit(string(data))
	switch {
	case updated == string(data):
		return nil
	case system:
		return run(sudoWrite(path, updated))
	default:
		return writeFile(path, updated)
	}
}

func removeAll(path string) error {
	exists, err := pathExists(path, false)
	if err != nil || !exists {
		return err
	}
	if err := capturePath(path, false); err != nil {
		return err
	}
	logCmd([]string{"remove", path})
	return os.RemoveAll(path)
}

// Undo restores the destination entry. The checkout owns the link target.
func symlink(src, dst string) error {
	src, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	if active == nil || !within(active.wiz.Env.RepoDir, real) {
		return fmt.Errorf("expected a repository asset at %s", src)
	}
	if old, err := os.Readlink(dst); err == nil && old == src {
		return claimResource("path", dst)
	}
	if err := ensureParents(dst, false); err != nil {
		return err
	}
	if err := capturePath(dst, false); err != nil {
		return err
	}
	logCmd([]string{"link", dst, "->", src})
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".minted-rice-link-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	link := filepath.Join(stage, "link")
	if err := os.Symlink(src, link); err != nil {
		return err
	}
	if info, err := os.Lstat(dst); err == nil && info.IsDir() {
		if err := os.Rename(
			dst, filepath.Join(stage, "original"),
		); err != nil {
			return err
		}
	}
	return os.Rename(link, dst)
}

func setLine(text, key, line string) string {
	var b strings.Builder
	found := false
	for current := range strings.Lines(text) {
		if !strings.HasPrefix(strings.TrimSpace(current), key) {
			b.WriteString(current)
			continue
		}
		if !found {
			b.WriteString(line + "\n")
			found = true
		}
	}
	if !found {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte('\n')
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func commandName(args []string) string {
	for _, arg := range args {
		if arg != "sudo" && arg != "env" &&
			!strings.HasPrefix(
				arg,
				"-",
			) && !strings.Contains(arg, "=") {
			return arg
		}
	}
	return args[0]
}

func lastLines(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if lines[0] == "" {
		return ""
	}
	lines = lines[max(0, len(lines)-3):]
	return "\n    " + strings.Join(lines, "\n    ")
}
