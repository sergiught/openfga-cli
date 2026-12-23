package appearance

import (
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"time"
)

// probeTimeout is the total time a silent terminal can cost. A reply arriving
// after this timeout plus the 100ms drain grace is left in the terminal input,
// which can happen on slow SSH links.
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
	light, _ := probeReply(r, w, timeout)
	return light
}

// probeReply is probeLightBackground that also reports whether the DA1 reply
// was seen, which tells the caller whether late bytes may still be coming.
func probeReply(r deadlineReader, w io.Writer, timeout time.Duration) (light, sawDA1 bool) {
	if err := r.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return false, false
	}
	if _, err := io.WriteString(w, osc11Query); err != nil {
		return false, false
	}
	var buf []byte
	chunk := make([]byte, 256)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if da1Reply.Match(buf) {
			sawDA1 = true
			break
		}
		if err != nil {
			if !errors.Is(err, os.ErrDeadlineExceeded) && err != io.EOF {
				return false, false
			}
			break
		}
	}
	m := osc11Reply.FindSubmatch(buf)
	if m == nil {
		return false, sawDA1
	}
	return luminance(scaleHex(m[1]), scaleHex(m[2]), scaleHex(m[3])) > 0.5, sawDA1
}

// scaleHex converts a 1-4 digit hex channel to 16 bits.
func scaleHex(h []byte) uint32 {
	v, _ := strconv.ParseUint(string(h), 16, 16)
	full := uint64(1)<<(4*uint(len(h))) - 1
	return uint32(min(v*65535/full, 65535)) //nolint:gosec // clamped to 16 bits
}

// luminance is the relative luminance of 16-bit sRGB channels.
func luminance(r, g, b uint32) float64 {
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}
