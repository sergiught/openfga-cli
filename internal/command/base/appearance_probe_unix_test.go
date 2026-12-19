//go:build unix

package base

import (
	"errors"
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
