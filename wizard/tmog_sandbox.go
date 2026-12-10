//
//  tmog_sandbox.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RunTMOG starts the free client offline with a private X display and a
// read-only view of selected host process statistics.
func RunTMOG() error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" ||
		os.Geteuid() == 0 {
		return errors.New(
			"launch TMOG as a desktop user on amd64 Linux Mint",
		)
	}
	if os.Getenv("DISPLAY") == "" {
		return errors.New(
			"the private TMOG display needs an X11 or XWayland desktop",
		)
	}

	app, err := os.Open(tmogExecutable)
	if err != nil {
		return err
	}
	defer app.Close()
	info, err := app.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != 0 ||
		info.Mode().Perm() != 0644 {
		return errors.New(
			"the TMOG payload must be a root-owned regular file with mode 0644",
		)
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, app); err != nil {
		return err
	}
	if fmt.Sprintf("%x", digest.Sum(nil)) != tmogBinarySHA256 {
		return errors.New(
			"the TMOG executable does not match the audited build",
		)
	}
	if _, err := app.Seek(0, io.SeekStart); err != nil {
		return err
	}
	parent := os.Getenv("XDG_RUNTIME_DIR")
	runDir, statErr := os.Lstat(parent)
	if !filepath.IsAbs(parent) || statErr != nil || !runDir.IsDir() ||
		runDir.Mode().Perm() != 0700 ||
		int(runDir.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		parent = "/tmp"
	}
	dir, err := os.MkdirTemp(parent, "tmog-private-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	view, stop, err := startTMOGProcessView(dir)
	if err != nil {
		return err
	}
	defer stop()
	// Copy preferences to the disposable home to keep the checkout private.
	prefs, err := tmogPreferencesPath()
	if err != nil {
		return err
	}
	settings, err := os.Open(prefs)
	if err != nil {
		return err
	}
	defer settings.Close()
	filter, err := os.CreateTemp(dir, "seccomp-")
	if err != nil {
		return err
	}
	defer filter.Close()
	if err := binary.Write(
		filter, binary.LittleEndian, tmogSocketFilter(),
	); err != nil {
		return err
	}
	if _, err := filter.Seek(0, io.SeekStart); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
		syscall.SIGHUP,
	)
	defer cancel()
	auth := filepath.Join(dir, "Xauthority")
	displaySocket, closeDisplay, err := tmogPrivateDisplay(
		ctx,
		cancel,
		auth,
	)
	if err != nil {
		return err
	}
	defer closeDisplay()

	args := []string{
		"--unshare-user", "--unshare-pid", "--unshare-net",
		"--unshare-ipc", "--unshare-uts",
		"--disable-userns", "--cap-drop", "ALL", "--die-with-parent",
		"--new-session",
		"--hostname", "tmog", "--clearenv",
		"--setenv", "DISPLAY", ":0",
		"--setenv", "XAUTHORITY", "/runtime/Xauthority",
		"--setenv", "HOME", "/home/tmog",
		"--setenv", "XDG_RUNTIME_DIR", "/runtime",
		"--setenv", "LANG", "C.UTF-8",
		"--setenv", "QT_QPA_PLATFORM", "xcb",
		"--setenv", "QT_XCB_GL_INTEGRATION", "none",
		"--setenv", "QT_X11_NO_MITSHM", "1",
		"--ro-bind",
		"/usr/lib/x86_64-linux-gnu", "/usr/lib/x86_64-linux-gnu",
		"--ro-bind", "/usr/lib64", "/usr/lib64",
		"--symlink", "usr/lib64", "/lib64",
		"--symlink", "usr/lib", "/lib",
		"--ro-bind", "/usr/share/fonts", "/usr/share/fonts",
		"--ro-bind", "/etc/fonts", "/etc/fonts",
		"--ro-bind-try",
		"/usr/share/fontconfig", "/usr/share/fontconfig",
		"--ro-bind", "/usr/share/X11/xkb", "/usr/share/X11/xkb",
		"--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp",
		"--dir", "/tmp/.X11-unix",
		"--ro-bind", displaySocket, "/tmp/.X11-unix/X0",
		"--perms", "0700", "--tmpfs", "/runtime",
		"--ro-bind", auth, "/runtime/Xauthority",
		"--perms", "0700", "--tmpfs", "/home/tmog",
		"--perms", "0600",
		"--file",
		"5", "/home/tmog/.config/TMOG/Task Manager TMOG/settings.json",
		"--ro-bind", view, "/proc", "--dir", "/app",
		"--perms", "0500", "--ro-bind-data", "3", "/app/tmog",
		"--remount-ro", "/", "--seccomp", "4", "--chdir", "/home/tmog",
		"--", "/app/tmog",
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.ExtraFiles = []*os.File{app, filter, settings}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf(
			"TMOG could not run in its sandbox (user namespaces, seccomp and Qt 6 XCB support are required): %w",
			err,
		)
	}
	return nil
}

// Xephyr isolates the host's windows, keyboard events and clipboard from TMOG.
func tmogPrivateDisplay(
	ctx context.Context,
	cancel context.CancelFunc,
	auth string,
) (string, func(), error) {
	// A separate network namespace keeps Xephyr offline even when a client
	// requests a remote font server.
	display := strings.TrimPrefix(os.Getenv("DISPLAY"), "unix")
	digits, screen, _ := strings.Cut(strings.TrimPrefix(display, ":"), ".")
	hostNumber, err := strconv.Atoi(digits)
	if !strings.HasPrefix(display, ":") || err != nil || hostNumber < 0 ||
		hostNumber > 65535 ||
		(screen != "" && strings.Trim(screen, "0123456789") != "") {
		return "", nil, errors.New(
			"the TMOG viewer requires a local Unix-socket X display",
		)
	}
	sockets := filepath.Join(filepath.Dir(auth), "sockets")
	if err := os.Mkdir(sockets, 0700); err != nil {
		return "", nil, err
	}
	hostSocket := fmt.Sprintf("/tmp/.X11-unix/X%d", hostNumber)
	hostName := os.Getenv("XAUTHLOCALHOSTNAME")
	if hostName == "" {
		hostName, err = os.Hostname()
		if err != nil {
			return "", nil, err
		}
	}
	cookie := make([]byte, 16)
	if _, err := rand.Read(cookie); err != nil {
		return "", nil, err
	}
	// Use Xauthority FamilyWild and leave the display number empty because
	// Xephyr chooses its display at startup.
	record := []byte{0xff, 0xff}
	for _, field := range [][]byte{
		nil, nil, []byte("MIT-MAGIC-COOKIE-1"), cookie,
	} {
		record = binary.BigEndian.AppendUint16(
			record,
			uint16(len(field)),
		)
		record = append(record, field...)
	}
	if err := os.WriteFile(auth, record, 0600); err != nil {
		return "", nil, err
	}
	ready, notify, err := os.Pipe()
	if err != nil {
		return "", nil, err
	}
	defer ready.Close()
	args := []string{
		"--unshare-user", "--unshare-ipc", "--unshare-net",
		"--unshare-pid", "--unshare-uts",
		"--disable-userns", "--cap-drop", "ALL", "--new-session",
		"--die-with-parent", "--clearenv",
		"--setenv", "DISPLAY", display,
		"--setenv", "XAUTHLOCALHOSTNAME", hostName,
		"--setenv", "XAUTHORITY", "/auth/host",
		"--setenv", "XEPHYR_NO_SHM", "1",
		"--setenv", "HOME", "/tmp", "--setenv", "PATH", "/usr/bin:/bin",
		"--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib",
		"--symlink", "usr/lib64", "/lib64",
		"--symlink", "usr/bin", "/bin",
		"--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--tmpfs", "/var/lib/xkb",
		"--bind", sockets, "/tmp/.X11-unix",
		"--ro-bind", hostSocket, hostSocket,
		"--ro-bind", auth, "/auth/nested",
	}
	hostAuth := os.Getenv("XAUTHORITY")
	if hostAuth == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			notify.Close()
			return "", nil, err
		}
		hostAuth = filepath.Join(home, ".Xauthority")
	}
	if info, err := os.Stat(hostAuth); err == nil &&
		info.Mode().IsRegular() {
		args = append(args, "--ro-bind", hostAuth, "/auth/host")
	}
	args = append(
		args,
		"--remount-ro",
		"/",
		"--",
		"/usr/bin/Xephyr",
		"-displayfd",
		"3",
		"-auth",
		"/auth/nested",
		"-nopn",
		"-nolisten",
		"tcp",
		"-noreset",
		"-resizeable",
		"-screen",
		"1100x720",
		"-extension",
		"MIT-SHM",
		"-extension",
		"GLX",
		"-extension",
		"XTEST",
		"-title",
		"TMOG — Local processes",
	)
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.ExtraFiles = []*os.File{notify}
	var startup tmogDisplayLog
	cmd.Stderr = &startup
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		notify.Close()
		return "", nil, err
	}
	notify.Close()
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		cancel()
		close(done)
	}()
	stop := func() { cancel(); <-done }
	if err := ready.SetReadDeadline(
		time.Now().Add(15 * time.Second),
	); err != nil {
		stop()
		return "", nil, err
	}
	line, err := bufio.NewReader(ready).ReadString('\n')
	if err != nil {
		stop()
		return "", nil, fmt.Errorf(
			"private X server failed to start: %w (%s)",
			err,
			strings.TrimSpace(string(startup)),
		)
	}
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 0 || n == hostNumber {
		stop()
		return "", nil, errors.New("invalid private X display number")
	}
	return filepath.Join(sockets, fmt.Sprintf("X%d", n)), stop, nil
}

// Keep startup diagnostics bounded across a long Xephyr session.
type tmogDisplayLog []byte

func (b *tmogDisplayLog) Write(p []byte) (int, error) {
	*b = append(*b, p[:min(len(p), 4096-len(*b))]...)
	return len(p), nil
}

// Check the amd64 ABI and reject x32 before testing syscall numbers. The
// network namespace isolates abstract Unix sockets. Blocking io_uring keeps
// asynchronous requests subject to the same socket restrictions.
func tmogSocketFilter() []syscall.SockFilter {
	const (
		loadWord = syscall.BPF_LD | syscall.BPF_W | syscall.BPF_ABS
		equal    = syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K
		atLeast  = syscall.BPF_JMP | syscall.BPF_JGE | syscall.BPF_K
		ret      = syscall.BPF_RET | syscall.BPF_K
		deny     = 0x00050000 | uint32(syscall.EPERM)
		allow    = 0x7fff0000
		amd64    = 0xc000003e
	)
	rules := []syscall.SockFilter{
		{Code: loadWord, K: 4}, // seccomp_data.arch
		{Code: equal, K: amd64, Jt: 1}, {Code: ret, K: deny},
		{Code: loadWord, K: 0}, // seccomp_data.nr
		{Code: atLeast, K: 0x40000000, Jf: 1}, {Code: ret, K: deny},
	}
	for _, nr := range []uint32{
		425, 426, 427, // io_uring_setup, enter, register
		248, 249, 250, // add_key, request_key, keyctl
		101, 298, 321, // ptrace, perf_event_open, bpf
		310, 311, 312, // process_vm_readv, process_vm_writev, kcmp
	} {
		rules = append(
			rules,
			syscall.SockFilter{Code: equal, K: nr, Jf: 1},
			syscall.SockFilter{Code: ret, K: deny},
		)
	}
	return append(
		rules,
		syscall.SockFilter{Code: equal, K: 41, Jt: 2}, // socket
		syscall.SockFilter{Code: equal, K: 53, Jt: 1}, // socketpair
		syscall.SockFilter{Code: ret, K: allow},
		// seccomp_data.args[0] is the requested socket family.
		syscall.SockFilter{Code: loadWord, K: 16},
		syscall.SockFilter{Code: equal, K: syscall.AF_UNIX, Jt: 1},
		syscall.SockFilter{
			Code: ret,
			K:    deny,
		},
		syscall.SockFilter{Code: ret, K: allow},
	)
}
