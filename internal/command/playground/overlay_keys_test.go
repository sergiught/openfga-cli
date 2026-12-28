package playground

import (
	"sort"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// boxRect is the open overlay's screen rectangle, [x0,x1) by [y0,y1), found
// through the shell's own hit test, or -1 with nothing open. The box is one
// rectangle over the middle of the screen, and every InDialog call draws it
// again, so it searches for the four edges instead of testing every cell.
func boxRect(m Model) (x0, x1, y0, y1 int) {
	mx, my := m.width/2, m.height/2
	if !m.sh.InDialog(mx, my) {
		return -1, -1, -1, -1
	}
	x0 = sort.Search(mx, func(x int) bool { return m.sh.InDialog(x, my) })
	x1 = mx + sort.Search(m.width-mx, func(d int) bool { return !m.sh.InDialog(mx+d, my) })
	y0 = sort.Search(my, func(y int) bool { return m.sh.InDialog(mx, y) })
	y1 = my + sort.Search(m.height-my, func(d int) bool { return !m.sh.InDialog(mx, my+d) })
	return x0, x1, y0, y1
}

// beside returns, for every screen row the open overlay spans, the text left
// and right of the box.
func beside(t *testing.T, m Model) []string {
	t.Helper()
	rows := strings.Split(ansi.Strip(m.viewString()), "\n")
	x0, x1, y0, y1 := boxRect(m)
	var out []string
	for y := max(y0, 0); x0 >= 0 && y < y1; y++ {
		row := rows[y]
		out = append(out, ansi.Cut(row, 0, x0), ansi.Cut(row, x1, lipgloss.Width(row)))
	}
	if len(out) == 0 {
		t.Fatal("no overlay rows found")
	}
	return out
}

// The screen under an overlay stays visible, dimmed, beside the box.
func TestOverlayKeepsTheScreenVisibleBesideTheBox(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{150, 45}, {80, 24}, {200, 50}} {
		for _, name := range []string{"help"} {
			m := helpModel(sz[0], sz[1], secAPILogs)
			m.helpOpen = true
			shown := false
			for _, side := range beside(t, m) {
				if strings.TrimSpace(side) != "" {
					shown = true
				}
			}
			if !shown {
				t.Errorf("%s at %dx%d blanks the screen beside the box", name, sz[0], sz[1])
			}
		}
	}
}

func TestHelpShowsItsScrollKeys(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	m.helpOpen = true
	if b := strings.Join(boxText(m), " "); !strings.Contains(b, "↑↓ pgup/pgdn scroll") {
		t.Fatalf("help overlay names no scroll keys:\n%s", b)
	}
}

func TestQueryHelpListsRunStopAndTreeKeys(t *testing.T) {
	configtest.Isolate(t)
	states := walkStates(t)
	for state, rows := range map[string][]string{
		"Tuple Queries": {"ctrl+s", "esc", "leave the fields"},
		"query tree":    {"close the tree", "full tree / granting path"},
	} {
		help := ansi.Strip(states[state](t, 150, 42).helpBody())
		for _, w := range rows {
			assert.Contains(t, help, w, state)
		}
	}
}

func TestPickersSayFilterAndQCloses(t *testing.T) {
	m := helpModel(110, 32, secModel)
	m.modelPicking = true
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, "/ filter") {
		t.Errorf("model picker hint lacks / filter:\n%s", v)
	}
	nm, _ := m.Update(key("q"))
	if nm.(Model).modelPicking {
		t.Error("q should close the model picker")
	}
	h := helpModel(110, 32, secQuery)
	h.historyPicking = true
	if v := ansi.Strip(h.viewString()); !strings.Contains(v, "/ filter") {
		t.Errorf("history picker hint lacks / filter:\n%s", v)
	}
	nm, _ = h.Update(key("q"))
	if nm.(Model).historyPicking {
		t.Error("q should close the history picker")
	}
}

func TestOptimizerViewSwallowsModelKeys(t *testing.T) {
	for _, view := range []optView{optBench, optReview} {
		for _, k := range []string{"e", "m", "r", "left", "right", "h", "l"} {
			m := helpModel(110, 32, secModel)
			m.opt.view = view
			nm, cmd := m.Update(key(k))
			mm := nm.(Model)
			if mm.editorOpen || mm.modelPicking || cmd != nil {
				t.Errorf("view %v key %q reached the Model section (editor=%v picker=%v cmd=%v)", view, k, mm.editorOpen, mm.modelPicking, cmd != nil)
			}
		}
	}
}

func TestPaletteSaysSearchAndCloseKeys(t *testing.T) {
	m := helpModel(110, 32, secAPILogs)
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	v := ansi.Strip(nm.(Model).viewString())
	for _, w := range []string{"type to search", "↵ run", "esc close"} {
		if !strings.Contains(v, w) {
			t.Errorf("palette lacks %q:\n%s", w, v)
		}
	}
	if strings.Contains(v, "enter go") {
		t.Error("palette still says enter go")
	}
	if !strings.Contains(ansi.Strip(helpModel(110, 32, secTuples).helpBody()), "command palette") {
		t.Error("help does not say ctrl+k closes the palette")
	}
}

func TestPaletteEntryForAnotherSectionSwitchesFirst(t *testing.T) {
	m := helpModel(110, 32, secAPILogs)
	var cur tea.Model = m
	cur, _ = cur.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	for _, r := range "add tuple" {
		cur, _ = cur.Update(key(string(r)))
	}
	cur, _ = cur.Update(key("enter"))
	if got := cur.(Model).section; got != secTuples {
		t.Fatalf("section = %v, want Tuples", got)
	}
}

func TestQInPickerFilterIsTyped(t *testing.T) {
	m := helpModel(110, 32, secModel)
	m.modelPicking = true
	var cur tea.Model = m
	cur, _ = cur.Update(key("/"))
	cur, _ = cur.Update(key("q"))
	if !cur.(Model).modelPicking {
		t.Error("q while typing a filter must not close the picker")
	}
}

func TestARowFromAnotherSectionNamesIt(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	row, ok := paletteRow(m, "Run a check")
	if !ok || row.keyHint != "Tuple Queries" {
		t.Errorf("Run a check: %q, listed %v; want the section it goes to", row.keyHint, ok)
	}
}

func TestPaletteStatusFooterNamesCtrlK(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	m.openPalette()
	if got := strings.Join(m.statusKeys(), "|"); !strings.Contains(got, "esc close") {
		t.Errorf("footer = %q", got)
	}
}

func TestCtrlKClosesPaletteAndQClosesHelp(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if nm.(Model).pal == nil {
		t.Fatal("palette did not open")
	}
	nm, _ = nm.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if nm.(Model).pal != nil {
		t.Error("ctrl+k did not close the palette")
	}
	m.helpOpen = true
	nm, _ = m.Update(key("q"))
	if nm.(Model).helpOpen {
		t.Error("q did not close help")
	}
}
