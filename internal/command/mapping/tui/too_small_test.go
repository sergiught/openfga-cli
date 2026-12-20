package tui

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

var spaces = regexp.MustCompile(`\s+`)

// Under the minimum size the notice wraps on word boundaries, so the size it
// asks for stays whole down to 12 columns; with glyphs off it is plain ASCII.
func TestTooSmallNoticeWrapsAndKeepsItsSize(t *testing.T) {
	views := map[string]func(w, h int) string{
		"workspace": func(w, h int) string {
			ws := loadedWs(t, twoRules)
			ws.resize(w, h)
			return ws.view()
		},
		"start": func(w, h int) string {
			s := newStartHarness(t, nil)
			s.send(tea.WindowSizeMsg{Width: w, Height: h})
			return s.view()
		},
	}
	for _, mode := range []icons.Mode{icons.ModeUnicode, icons.ModeOff} {
		prev := icons.Current()
		icons.Apply(mode)
		t.Cleanup(func() { icons.Apply(prev) })
		for name, render := range views {
			for _, w := range []int{30, 20, 12} {
				view := render(w, 8)
				flat := spaces.ReplaceAllString(strings.ReplaceAll(view, "\n", " "), " ")
				for _, line := range strings.Split(view, "\n") {
					if lw := lipgloss.Width(line); lw > w {
						t.Errorf("width %d: line is %d columns wide: %q", w, lw, line)
					}
				}
				want := "60×16"
				if mode == icons.ModeOff {
					want = "60x16"
				}
				if !strings.Contains(flat, want) {
					t.Errorf("%s mode %v width %d: size %q cut:\n%s", name, mode, w, want, view)
				}
				if mode == icons.ModeOff {
					for i := 0; i < len(view); i++ {
						if view[i] >= 0x80 {
							t.Errorf("%s width %d: non-ASCII byte in glyphs-off notice:\n%s", name, w, view)
							break
						}
					}
				}
			}
		}
	}
}
