package style

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// writeShown writes r as it is drawn: itself, or its mark when it is hidden or
// changes the reading direction.
func writeShown(b *strings.Builder, r rune) {
	if spoofingRune(r) {
		// Not Fprintf: handing it b would move every caller's builder to the
		// heap, hidden characters or none.
		b.Write(fmt.Appendf(nil, "<U+%04X>", r))
		return
	}
	b.WriteRune(r)
}

// HasHidden reports whether s holds a character SanitizeTerminal draws as a
// mark.
func HasHidden(s string) bool { return strings.ContainsFunc(s, spoofingRune) }

var markPattern = regexp.MustCompile(`<U\+[0-9A-F]{4}>`)

// Unmark turns the marks SanitizeTerminal wrote back into their characters, for
// text that was drawn in an input and is now read back. Anything else, a mark
// for an ordinary character included, stays as typed.
func Unmark(s string) string {
	return markPattern.ReplaceAllStringFunc(s, func(m string) string {
		n, err := strconv.ParseUint(m[3:len(m)-1], 16, 16) // the pattern allows four digits
		if err != nil || !spoofingRune(rune(n)) {
			return m
		}
		return string(rune(n))
	})
}
