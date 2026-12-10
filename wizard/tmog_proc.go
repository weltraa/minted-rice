//
//  tmog_proc.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The launcher refreshes ordinary files containing selected process statistics.
// The viewer can read these files without access to the host's procfs.
func startTMOGProcessView(parent string) (string, func(), error) {
	dir, err := os.MkdirTemp(parent, "processes-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	self := filepath.Join(dir, "self")
	if err := os.Mkdir(self, 0700); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := os.Symlink(
		"/app/tmog", filepath.Join(self, "exe"),
	); err != nil {
		cleanup()
		return "", nil, err
	}
	cache := map[string]string{}
	refresh := func() error { return refreshTMOGProcessView(dir, cache) }
	if err := refresh(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf(
			"read local process information: %w",
			err,
		)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				// Keep the last records on a read error.
				_ = refresh()
			}
		}
	}()
	return dir, sync.OnceFunc(func() {
		close(stop)
		<-done
		cleanup()
	}), nil
}

func refreshTMOGProcessView(dir string, cache map[string]string) error {
	const source = "/proc"
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}

	next := map[string]string{}
	for _, summary := range []string{"stat", "meminfo"} {
		data, err := os.ReadFile(filepath.Join(source, summary))
		if err != nil {
			return err
		}
		var lines strings.Builder
		for line := range strings.Lines(string(data)) {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			label := fields[0]
			switch summary {
			case "stat":
				cpu, numbered := strings.CutPrefix(label, "cpu")
				if label != "cpu" && label != "btime" &&
					!(numbered && decimalPID(cpu)) {
					continue
				}
			case "meminfo":
				if label != "MemTotal:" {
					continue
				}
			}
			lines.WriteString(line)
		}
		next[summary] = lines.String()
	}
	for _, entry := range entries {
		pid := entry.Name()
		if !entry.IsDir() || !decimalPID(pid) {
			continue
		}
		// One kernel record keeps the fields consistent on PID reuse.
		stat, err := os.ReadFile(filepath.Join(source, pid, "stat"))
		if err == nil {
			addTMOGProcess(next, pid, string(stat))
		}
	}

	for path, content := range next {
		if previous, ok := cache[path]; ok && previous == content {
			continue
		}
		dest := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(
			dest+".tmp", []byte(content), 0600,
		); err != nil {
			return err
		}
		if err := os.Rename(dest+".tmp", dest); err != nil {
			return err
		}
		cache[path] = content
	}
	for path := range cache {
		if _, ok := next[path]; ok {
			continue
		}
		pid, _, _ := strings.Cut(path, "/")
		if err := os.RemoveAll(filepath.Join(dir, pid)); err != nil {
			return err
		}
		delete(cache, path)
	}
	return nil
}

func decimalPID(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func addTMOGProcess(files map[string]string, pid, line string) {
	before, tail, ok := strings.Cut(line, " (")
	end := strings.LastIndexByte(tail, ')')
	if !ok || before != pid || end < 0 {
		return
	}
	name := strings.Map(func(c rune) rune {
		if c < ' ' || c > '~' || c == '(' || c == ')' {
			return '_'
		}
		return c
	}, filepath.Base(tail[:end]))
	fields := strings.Fields(tail[end+1:])
	if len(fields) < 22 || len(fields[0]) != 1 ||
		!strings.Contains("RSDZTtXxKWPI", fields[0]) {
		return
	}

	// Preserve the layout of proc_pid_stat(5) fields 3–52. Zeroing fields
	// outside the allowlist hides values such as process memory addresses.
	var exported [50]string
	for i := range exported {
		exported[i] = "0"
	}
	exported[0] = fields[0]
	for _, field := range []int{4, 14, 15, 16, 17, 18, 19, 20, 22, 23, 24} {
		i := field - 3
		if _, err := strconv.ParseInt(fields[i], 10, 64); err != nil {
			return
		}
		exported[i] = fields[i]
	}

	size, _ := strconv.ParseInt(exported[20], 10, 64)
	rss, _ := strconv.ParseInt(exported[21], 10, 64)
	page := int64(os.Getpagesize())
	prefix := pid + "/"
	files[prefix+"stat"] = pid + " (" + name + ") " + strings.Join(
		exported[:],
		" ",
	) + "\n"
	files[prefix+"comm"] = name + "\n"
	files[prefix+"statm"] = fmt.Sprintf("%d %d 0 0 0 0 0\n", size/page, rss)
	files[prefix+"status"] = fmt.Sprintf(
		"Name:\t%s\nState:\t%s\nTgid:\t%s\nPid:\t%s\nPPid:\t%s\nThreads:\t%s\nVmSize:\t%d kB\nVmRSS:\t%d kB\n",
		name,
		exported[0],
		pid,
		pid,
		exported[1],
		exported[17],
		size/1024,
		rss*(page/1024),
	)
}
