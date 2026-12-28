//go:build unix

package appearance

import (
	"io"
	"os"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

// drainGrace is how long probeTTY keeps discarding bytes after the deadline,
// waiting for a late DA1 reply. A reply slower than this still lands in the
// input queue and will be read as keystrokes; that is the remaining risk.
const drainGrace = 100 * time.Millisecond

// ttyConn is the controlling terminal as a raw descriptor. Reads wait with
// select(2), which works on ttys on linux and darwin (kqueue and poll do not
// on darwin), so nothing blocks past the deadline and no goroutine is left on
// the terminal.
type ttyConn struct {
	fd       int
	deadline time.Time
}

func (t *ttyConn) SetReadDeadline(d time.Time) error { t.deadline = d; return nil }

func (t *ttyConn) Write(p []byte) (int, error) {
	n, err := unix.Write(t.fd, p)
	return max(n, 0), err // a failed call reports -1
}

// Read waits for input until the deadline, returning os.ErrDeadlineExceeded
// once it passes. It only reads after select reports the descriptor readable.
func (t *ttyConn) Read(p []byte) (int, error) {
	for {
		left := time.Until(t.deadline)
		if left <= 0 {
			return 0, os.ErrDeadlineExceeded
		}
		// FdSet holds a fixed number of descriptors; a larger fd would index
		// past it, so fall back (to dark) instead of panicking.
		if t.fd < 0 || t.fd >= unix.FD_SETSIZE {
			return 0, os.ErrDeadlineExceeded
		}
		var set unix.FdSet
		set.Set(t.fd)
		tv := unix.NsecToTimeval(left.Nanoseconds())
		n, err := unix.Select(t.fd+1, &set, nil, nil, &tv)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, os.ErrDeadlineExceeded
		}
		n, err = unix.Read(t.fd, p)
		if err == unix.EINTR || err == unix.EAGAIN {
			continue
		}
		if n == 0 && err == nil {
			// select reports a hung-up descriptor as readable forever; end
			// the read instead of spinning until the deadline.
			return 0, io.EOF
		}
		return max(n, 0), err // a failed call reports -1
	}
}

// probeTTY runs the probe against the controlling terminal through its own
// /dev/tty descriptor, never stdin. Raw mode is always restored. If the DA1
// reply did not arrive in time, it keeps discarding input for drainGrace
// before restoring, so a slow reply is not left for the TUI or shell.
func probeTTY() bool {
	fd, err := unix.Open("/dev/tty", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer func() { _ = unix.Close(fd) }()
	return probeFD(fd)
}

// foregroundCheck is a variable so tests can force the background decision.
var foregroundCheck = inForeground

// inForeground reports whether this process is in the foreground process
// group of the terminal on fd. A background job that switches the terminal to
// raw mode is stopped by SIGTTOU, so the probe must not touch it then.
func inForeground(fd int) bool {
	pgrp, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err == nil && pgrp == unix.Getpgrp()
}

// probeFD runs the probe on the terminal descriptor fd. It reports dark
// without writing anything or changing the terminal mode when this process is
// not the terminal's foreground job, or when Read could not take the replies,
// which would then reach the app as keys.
func probeFD(fd int) bool {
	if fd < 0 || fd >= unix.FD_SETSIZE {
		return false
	}
	if !foregroundCheck(fd) {
		return false
	}
	old, err := term.MakeRaw(uintptr(fd))
	if err != nil {
		return false
	}
	defer func() { _ = term.Restore(uintptr(fd), old) }()
	t := &ttyConn{fd: fd}
	light, sawDA1 := probeReply(t, t, probeTimeout)
	if !sawDA1 {
		drainLate(t, drainGrace)
	}
	return light
}

// drainLate discards input until a DA1 reply arrives or grace passes.
func drainLate(t *ttyConn, grace time.Duration) {
	_ = t.SetReadDeadline(time.Now().Add(grace))
	var buf []byte
	chunk := make([]byte, 256)
	for {
		n, err := t.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if err != nil || da1Reply.Match(buf) {
			return
		}
	}
}
