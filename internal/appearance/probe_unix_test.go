//go:build unix

package appearance

import (
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A descriptor past FD_SETSIZE cannot go in an FdSet; the read must time out
// quietly (so the probe falls back to dark) instead of panicking.
func TestTTYConnReadGuardsLargeDescriptors(t *testing.T) {
	for _, fd := range []int{-1, unix.FD_SETSIZE, unix.FD_SETSIZE + 100} {
		c := &ttyConn{fd: fd, deadline: time.Now().Add(time.Second)}
		n, err := c.Read(make([]byte, 8))
		if n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("fd %d: got (%d, %v), want (0, deadline exceeded)", fd, n, err)
		}
	}
}

func TestInForegroundFalseOnNonTTY(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	defer func() { _ = w.Close() }()
	if inForeground(int(r.Fd())) {
		t.Error("inForeground on a pipe = true, want false")
	}
}

func TestProbeFDSkipsWhenNotForeground(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	old := foregroundCheck
	foregroundCheck = func(int) bool { return false }
	defer func() { foregroundCheck = old }()

	if probeFD(int(w.Fd())) {
		t.Error("probeFD = light, want dark when not foreground")
	}
	_ = w.Close()
	got, _ := io.ReadAll(r)
	if len(got) != 0 {
		t.Errorf("probe wrote %q to the fd, want nothing", got)
	}
}

// Replies on a descriptor that cannot be read would reach the app as keys, so
// nothing may be asked there.
func TestProbeFDAsksNothingItCannotRead(t *testing.T) {
	old := foregroundCheck
	defer func() { foregroundCheck = old }()
	foregroundCheck = func(fd int) bool {
		t.Errorf("fd %d was used", fd)
		return false
	}
	if probeFD(unix.FD_SETSIZE) {
		t.Error("probeFD = light, want dark")
	}
}

func newPipeConn(t *testing.T) (*ttyConn, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	return &ttyConn{fd: int(r.Fd())}, w
}

func TestTTYConnReadSilenceTimesOut(t *testing.T) {
	c, _ := newPipeConn(t)
	start := time.Now()
	_ = c.SetReadDeadline(start.Add(50 * time.Millisecond))
	n, err := c.Read(make([]byte, 8))
	if n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("got (%d, %v), want (0, deadline exceeded)", n, err)
	}
	if d := time.Since(start); d < 40*time.Millisecond || d > time.Second {
		t.Errorf("returned after %v, want about 50ms", d)
	}
}

func TestTTYConnReadSplitReply(t *testing.T) {
	c, w := newPipeConn(t)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	go func() {
		_, _ = w.WriteString("\x1b]11;rgb:ffff/")
		time.Sleep(30 * time.Millisecond)
		_, _ = w.WriteString("ffff/ffff\a\x1b[?1c")
	}()
	light, sawDA1 := probeReply(c, io.Discard, time.Second)
	if !sawDA1 {
		t.Error("split DA1 reply was not reassembled")
	}
	if !light {
		t.Error("split OSC 11 reply was not reassembled into a light background")
	}
}

func TestTTYConnReadEOFDoesNotSpin(t *testing.T) {
	c, w := newPipeConn(t)
	_ = w.Close()
	start := time.Now()
	_ = c.SetReadDeadline(start.Add(10 * time.Second))
	n, err := c.Read(make([]byte, 8))
	if n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("got (%d, %v), want (0, EOF)", n, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("EOF read took %v, want prompt return", d)
	}
}

// A read that fails reports -1 bytes, which must not reach a slice. A directory
// is always ready to read, and always fails.
func TestAFailedReadIsNotSliced(t *testing.T) {
	fd, err := unix.Open(t.TempDir(), unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(fd) }()
	c := &ttyConn{fd: fd, deadline: time.Now().Add(time.Second)}
	if n, err := c.Read(make([]byte, 8)); n != 0 || err == nil {
		t.Errorf("got (%d, %v), want 0 bytes and an error", n, err)
	}
	if n, err := c.Write([]byte("x")); n != 0 || err == nil {
		t.Errorf("write: got (%d, %v), want 0 bytes and an error", n, err)
	}
	if light, _ := probeReply(c, io.Discard, time.Second); light {
		t.Error("a failed read must mean dark")
	}
	drainLate(c, time.Second)
}

func TestDrainLateConsumesLateReply(t *testing.T) {
	c, w := newPipeConn(t)
	go func() {
		time.Sleep(30 * time.Millisecond)
		_, _ = w.WriteString("\x1b[?62c")
	}()
	const grace = 10 * time.Second // far more than a busy machine is late by
	start := time.Now()
	drainLate(c, grace)
	if d := time.Since(start); d >= grace {
		t.Errorf("drainLate took %v, want it to return on the late reply before %v", d, grace)
	}
	// Nothing must be left to read.
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	if n, err := c.Read(make([]byte, 8)); n != 0 {
		t.Errorf("leftover %d bytes (%v) after drainLate", n, err)
	}
}
