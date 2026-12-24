package configcmd

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

var spaces = regexp.MustCompile(`\s+`)

// Under the minimum size the notice wraps on word boundaries, so the size it
// asks for stays whole down to 12 columns; with glyphs off it is plain ASCII.
func TestTooSmallNoticeWrapsAndKeepsItsSize(t *testing.T) {
	for _, mode := range []icons.Mode{icons.ModeUnicode, icons.ModeOff} {
		prev := icons.Current()
		icons.Apply(mode)
		t.Cleanup(func() { icons.Apply(prev) })
		for _, w := range []int{30, 20, 12} {
			m := newTestWizard(&fakeProber{})
			m.Update(tea.WindowSizeMsg{Width: w, Height: 8})
			view := ansi.Strip(m.viewString())
			flat := spaces.ReplaceAllString(strings.ReplaceAll(view, "\n", " "), " ")
			for _, line := range strings.Split(view, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width %d: line is %d columns wide: %q", w, lw, line)
				}
			}
			want := "44×16"
			if mode == icons.ModeOff {
				want = "44x16"
			}
			if !strings.Contains(flat, want) {
				t.Errorf("mode %v width %d: size %q cut:\n%s", mode, w, want, view)
			}
			if mode == icons.ModeOff {
				for i := 0; i < len(view); i++ {
					if view[i] >= 0x80 {
						t.Errorf("width %d: non-ASCII byte in glyphs-off notice:\n%s", w, view)
						break
					}
				}
			}
		}
	}
}
