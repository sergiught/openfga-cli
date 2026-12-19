package base

import (
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/charmbracelet/x/term"
)

// probeTimeout is the total time a silent terminal can cost.
const probeTimeout = 300 * time.Millisecond

// osc11Query asks for the background colour (OSC 11, BEL terminated), then
// sends DA1 (ESC [ c). Every terminal answers DA1, so its reply tells us the
// OSC 11 answer, if there is one, has already arrived.
const osc11Query = "\x1b]11;?\a\x1b[c"

var (
	osc11Reply = regexp.MustCompile(`\x1b\]11;rgb:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})(?:\a|\x1b\\)`)
	da1Reply   = regexp.MustCompile(`\x1b\[\?[0-9;]*c`)
)

// deadlineReader is a reader whose pending Read can be cut short, which is
// what keeps the probe from leaving a goroutine blocked on the terminal.
type deadlineReader interface {
	io.Reader
	SetReadDeadline(time.Time) error
}

// probeLightBackground writes the OSC 11 + DA1 query to w and reads replies
// from r until the DA1 reply arrives or timeout passes. It reports light only
// when the terminal returned a bright background; a missing, malformed or
// DA1-only answer means dark.
func probeLightBackground(r deadlineReader, w io.Writer, timeout time.Duration) bool {
	if err := r.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return false
	}
	if _, err := io.WriteString(w, osc11Query); err != nil {
		return false
	}
	var buf []byte
	chunk := make([]byte, 256)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if da1Reply.Match(buf) {
			break
		}
		if err != nil {
			if !errors.Is(err, os.ErrDeadlineExceeded) && err != io.EOF {
				return false
			}
			break
		}
	}
	m := osc11Reply.FindSubmatch(buf)
	if m == nil {
		return false
	}
	return luminance(scaleHex(m[1]), scaleHex(m[2]), scaleHex(m[3])) > 0.5
}

// scaleHex converts a 1-4 digit hex channel to 16 bits.
func scaleHex(h []byte) uint32 {
	v, _ := strconv.ParseUint(string(h), 16, 16)
	max := uint64(1)<<(4*uint(len(h))) - 1
	return uint32(min(v*65535/max, 65535)) //nolint:gosec // clamped to 16 bits
}

// luminance is the relative luminance of 16-bit sRGB channels.
func luminance(r, g, b uint32) float64 {
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// probeTTY runs probeLightBackground against the controlling terminal. It
// reads through its own /dev/tty handle, which supports read deadlines, so
// nothing keeps reading stdin once it returns. Raw mode is always restored.
// The descriptor comes from SyscallConn, because File.Fd would switch the
// handle back to blocking mode and defeat the deadline.
func probeTTY() bool {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = tty.Close() }()
	rc, err := tty.SyscallConn()
	if err != nil {
		return false
	}
	var old *term.State
	var rawErr error
	if err := rc.Control(func(fd uintptr) { old, rawErr = term.MakeRaw(fd) }); err != nil || rawErr != nil {
		return false
	}
	defer func() { _ = rc.Control(func(fd uintptr) { _ = term.Restore(fd, old) }) }()
	return probeLightBackground(tty, tty, probeTimeout)
}
