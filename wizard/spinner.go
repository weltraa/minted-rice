//
//  spinner.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	tickEvery  = 60 * time.Millisecond
	frameEvery = 120 * time.Millisecond
	msgHold    = 2 * time.Second
)

const (
	colorBase  = "\033[38;2;134;190;67m"
	colorReset = "\033[0m"
)

// Route log lines through the active spinner so it can redraw after each one.
var out io.Writer = os.Stdout

type Spinner struct {
	frames []string

	mu      sync.Mutex
	frame   int
	msgs    []string
	msg     int
	shown   int
	held    int
	erasing bool
	done    chan struct{}
	ended   chan struct{}
}

func NewSpinner() *Spinner {
	return &Spinner{
		frames: []string{
			"✶", "✸", "✹",
			"✺", "✹", "✷",
		},
	}
}

func interactiveOutput() bool {
	var size [4]uint16
	_, _, err := syscall.Syscall(
		syscall.SYS_IOCTL,
		os.Stdout.Fd(),
		syscall.TIOCGWINSZ,
		uintptr(unsafe.Pointer(&size)),
	)
	return err == 0 && os.Getenv("TERM") != "dumb" &&
		os.Getenv("NO_COLOR") == ""
}

func (s *Spinner) Start(msgs []string) {
	if !interactiveOutput() || s.done != nil {
		return
	}
	s.msgs = msgs
	s.msg = rand.IntN(len(msgs))
	s.shown, s.held, s.erasing = 0, 0, false
	s.done = make(chan struct{})
	s.ended = make(chan struct{})
	out = s

	go func() {
		defer close(s.ended)
		ticker := time.NewTicker(tickEvery)
		defer ticker.Stop()

		for tick := 1; ; tick++ {
			s.mu.Lock()
			s.draw()
			if tick%int(frameEvery/tickEvery) == 0 {
				s.frame = (s.frame + 1) % len(s.frames)
			}
			s.typeStep()
			s.mu.Unlock()

			select {
			case <-s.done:
				return
			case <-ticker.C:
			}
		}
	}()
}

func (s *Spinner) Stop() {
	if s.done == nil {
		return
	}
	close(s.done)
	<-s.ended
	s.done = nil
	out = os.Stdout
	fmt.Print("\r\033[K")
}

func (s *Spinner) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fmt.Print("\r\033[K")
	n, err := os.Stdout.Write(p)
	s.draw()
	return n, err
}

// The caller must hold s.mu.
func (s *Spinner) draw() {
	typed := string(s.text()[:s.shown])

	fmt.Printf(
		"\r\033[K%s%s %s%s",
		colorBase,
		s.frames[s.frame],
		typed,
		colorReset,
	)
}

func (s *Spinner) text() []rune {
	return []rune(s.msgs[s.msg] + "…")
}

func (s *Spinner) typeStep() {
	switch {
	case s.erasing && s.shown > 0:
		s.shown--
	case s.erasing:
		s.erasing = false
		s.nextMsg()
	case s.shown < len(s.text()):
		s.shown++
		s.held = 0
	case s.held < int(msgHold/tickEvery):
		s.held++
	default:
		s.erasing = true
	}
}

func (s *Spinner) nextMsg() {
	if len(s.msgs) < 2 {
		return
	}

	i := rand.IntN(len(s.msgs) - 1)
	if i >= s.msg {
		i++
	}
	s.msg = i
}
