package style

import (
	"strings"
	"testing"
	"unicode"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The wrap under WrapID counts a word's closing separator a cell too late, so
// prose with "word:" at the edge came out wider than asked and was cut.
func TestWrapIDNeverExceedsTheWidth(t *testing.T) {
	for _, sep := range []string{":", ",", "/", "#"} {
		for n := 1; n <= 20; n++ {
			for m := 1; m <= 20; m++ {
				text := strings.Repeat(strings.Repeat("a", n)+sep+" "+strings.Repeat("b", m)+sep+" ", 8) + "end"
				for width := 8; width <= 60; width++ {
					got := WrapID(Faint.Render(text), width)
					if w := lipgloss.Width(got); w > width {
						t.Fatalf("WrapID(%q, %d) is %d wide:\n%s", text, width, w, ansi.Strip(got))
					}
					for _, line := range strings.Split(ansi.Strip(got), "\n") {
						if line = strings.TrimSpace(line); line != "" && strings.IndexFunc(line, func(r rune) bool { return unicode.IsLetter(r) }) < 0 {
							t.Fatalf("WrapID(%q, %d) leaves %q alone on a line:\n%s", text, width, line, ansi.Strip(got))
						}
					}
				}
			}
		}
	}
}
