package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// At the smallest widths the help overlay's footer, with the shell's " · N
// more", stays on one row, and paging never lands on a window of blank rows.
func TestHelpOverlayKeepsOneFooterRowAndNoBlankWindow(t *testing.T) {
	for _, off := range []bool{false, true} {
		for _, sz := range [][2]int{{40, 10}, {40, 11}, {44, 12}} {
			prev := icons.Current()
			if off {
				icons.Apply(icons.ModeOff)
			}
			m := sizedModel(t, sz[0], sz[1])
			m.helpOpen = true
			for step := 0; step < 200; step++ {
				rows := strings.Split(ansi.Strip(m.viewString()), "\n")
				title, bottom := -1, -1
				for y, r := range rows {
					switch {
					case strings.Contains(r, "Keybindings"):
						title = y
					case strings.Contains(r, "╰"):
						bottom = y
					}
				}
				if title < 0 || bottom < 0 {
					t.Fatalf("%dx%d off=%v step %d: no box:\n%s", sz[0], sz[1], off, step, strings.Join(rows, "\n"))
				}
				// One row says how to scroll: beside the buttons at the end of
				// the help, under them while there is more.
				var cues []int
				for y := title + 1; y < bottom; y++ {
					row := insideBox(rows[y])
					if strings.HasPrefix(row, map[bool]string{false: "↑↓", true: "up/down"}[off]) && strings.Contains(row, "scroll") {
						cues = append(cues, y)
					}
				}
				foot := bottom - 2 // the buttons' row
				if len(cues) != 1 || cues[0] < foot || !strings.Contains(insideBox(rows[foot]), "Close") {
					t.Fatalf("%dx%d off=%v step %d: footer is not one last row:\n%s", sz[0], sz[1], off, step, strings.Join(rows, "\n"))
				}
				blank := true
				for _, r := range rows[title+1 : foot] {
					blank = blank && insideBox(r) == ""
				}
				if blank {
					t.Fatalf("%dx%d off=%v step %d: the body window is all blank:\n%s", sz[0], sz[1], off, step, strings.Join(rows, "\n"))
				}
				before := m.helpScroll
				nm, _ := m.Update(key("pgdown"))
				m = nm.(Model)
				if m.helpScroll == before {
					break
				}
			}
			icons.Apply(prev)
		}
	}
}

// The write dialog wraps its own footer like a shell footer, so `esc cancel`
// is readable at 40 to 44 columns instead of cut off.
func TestWriteDialogFooterWrapsInsteadOfTruncating(t *testing.T) {
	for _, sz := range [][2]int{{40, 11}, {44, 12}} {
		m := sizedModel(t, sz[0], sz[1])
		m.section = secModel
		m.opt.subset = &optimize.RewriteResult{}
		m.opt.dialog, m.opt.writeNoGraph = true, "no graph"
		view := ansi.Strip(m.viewString())
		if !strings.Contains(view, "esc cancel") || strings.Contains(view, "write…") {
			t.Errorf("%dx%d: footer cut off:\n%s", sz[0], sz[1], view)
		}
	}
}

// At the smallest size the help overlay shows more than one body row.
func TestHelpOverlayShowsSeveralRowsAt40x10(t *testing.T) {
	m := sizedModel(t, 40, 10)
	m.helpOpen = true
	rows := strings.Split(ansi.Strip(m.viewString()), "\n")
	title, bottom := -1, -1
	for y, r := range rows {
		if strings.Contains(r, "Keybindings") {
			title = y
		}
		if strings.Contains(r, "╰") {
			bottom = y
		}
	}
	if body := bottom - 1 - (title + 1); body < 3 {
		t.Fatalf("help shows %d rows between title and footer, want >= 3:\n%s", body, strings.Join(rows, "\n"))
	}
}

// insideBox is what a dialog row says between its borders, without the rail that
// stands beside the box.
func insideBox(row string) string {
	from, to := strings.Index(row, "│"), strings.LastIndex(row, "│")
	if from < 0 || to <= from {
		return strings.TrimSpace(row)
	}
	return strings.TrimSpace(row[from+len("│") : to])
}
