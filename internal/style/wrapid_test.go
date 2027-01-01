package style

import (
	"strings"
	"testing"
	"unicode"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/racetest"
)

// The wrap under WrapID has both let a word's closing separator overrun the
// width and left it alone on the next line, when the word ends at the edge.
func TestWrapIDNeverExceedsTheWidth(t *testing.T) {
	racetest.SkipSweep(t)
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

// Wide characters overrun a wrap narrower than they are.
func TestWrapIDFitsWideCharacters(t *testing.T) {
	for _, text := range []string{"字 漢,//@#.b漢", "字bbab@@@(aa", "漢b字a-#  漢c@,#: ba漢ba bb漢b"} {
		for width := 2; width <= 12; width++ {
			if got := WrapID(text, width); lipgloss.Width(got) > width {
				t.Errorf("WrapID(%q, %d) is %d wide:\n%s", text, width, lipgloss.Width(got), got)
			}
		}
	}
}

// A word no width can wrap without a lone separator keeps the width asked for.
func TestWrapIDKeepsTheWidthWhenNoneHelps(t *testing.T) {
	word := strings.Repeat("a", 12)
	if got, want := WrapID(word+":", 4), "aaaa\naaaa\naaaa\n:"; got != want {
		t.Fatalf("WrapID = %q, want %q", got, want)
	}
}
