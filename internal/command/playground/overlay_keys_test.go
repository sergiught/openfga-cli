package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// boxRect is the open overlay's screen rectangle, [x0,x1) by [y0,y1), found
// through the shell's own hit test. The box is one centred rectangle, and
// every InDialog call re-renders it, so it probes the middle column for the
// box's rows and one of its rows for its columns instead of testing every cell.
func boxRect(m Model) (x0, x1, y0, y1 int) {
	x0, x1, y0, y1 = -1, -1, -1, -1
	for y := range m.height {
		if m.sh.InDialog(m.width/2, y) {
			if y0 < 0 {
				y0 = y
			}
			y1 = y + 1
		}
	}
	for x := 0; y0 >= 0 && x < m.width; x++ {
		if m.sh.InDialog(x, y0) {
			if x0 < 0 {
				x0 = x
			}
			x1 = x + 1
		}
	}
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
	for _, sz := range [][2]int{{150, 45}, {80, 24}, {200, 50}} {
		for _, name := range []string{"help", "palette"} {
			m := helpModel(sz[0], sz[1], secAPILogs)
			if name == "help" {
				m.helpOpen = true
			} else {
				nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
				m = nm.(Model)
			}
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
	if b := strings.Join(boxText(m), " "); !strings.Contains(b, "scroll · ? / esc / q / ↵ close") {
		t.Fatalf("help overlay names no scroll keys:\n%s", b)
	}
}

func TestQueryHelpListsRunStopAndTreeKeys(t *testing.T) {
	help := ansi.Strip(helpModel(110, 32, secQuery).helpBody())
	for _, w := range []string{"ctrl+s", "esc", "stop editing", "tree"} {
		if !strings.Contains(help, w) {
			t.Errorf("Tuple Queries help lacks %q", w)
		}
	}
	if !strings.Contains(help, "p ") {
		t.Errorf("Tuple Queries help lacks the p key")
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
	for _, w := range []string{"type to search commands", "↵ run", "esc close", "(goes to Tuples)"} {
		if !strings.Contains(v, w) {
			t.Errorf("palette lacks %q:\n%s", w, v)
		}
	}
	if strings.Contains(v, "enter go") {
		t.Error("palette still says enter go")
	}
	if !strings.Contains(ansi.Strip(helpModel(110, 32, secTuples).helpBody()), "ctrl+k or esc closes it") {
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

func TestSwitchStoreRowNamesWhereItLands(t *testing.T) {
	m := helpModel(110, 32, secAPILogs)
	var row string
	for _, c := range m.paletteCommands() {
		if c.title == "Switch store: other" {
			row = c.keyHint
			// Landing section: run it and read the model back.
			nm, _ := c.run(m)
			if got := sectionNames[nm.(Model).section]; !strings.Contains(c.keyHint, "(goes to "+got+")") {
				t.Errorf("row says %q but lands on %s", c.keyHint, got)
			}
		}
	}
	if row == "" {
		t.Fatal("no Switch store row")
	}
}

func TestPaletteHintsUseFullSectionNames(t *testing.T) {
	m := helpModel(110, 32, secQuery)
	for _, c := range m.paletteCommands() {
		if (c.title == "Run a check" || c.title == "Recent queries") && !strings.Contains(c.keyHint, "Tuple Queries") {
			t.Errorf("%s hint = %q, want full name Tuple Queries", c.title, c.keyHint)
		}
	}
	m = helpModel(110, 32, secTuples)
	for _, c := range m.paletteCommands() {
		if (c.title == "Run a check" || c.title == "Recent queries") && !strings.Contains(c.keyHint, "(goes to Tuple Queries)") {
			t.Errorf("%s hint = %q", c.title, c.keyHint)
		}
	}
}

func TestPaletteStatusFooterNamesCtrlK(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	m.paletteOpen = true
	if got := strings.Join(m.statusKeys(), "|"); !strings.Contains(got, "esc close") {
		t.Errorf("footer = %q", got)
	}
}

func TestCtrlKClosesPaletteAndQClosesHelp(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if !nm.(Model).paletteOpen {
		t.Fatal("palette did not open")
	}
	nm, _ = nm.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if nm.(Model).paletteOpen {
		t.Error("ctrl+k did not close the palette")
	}
	m.helpOpen = true
	nm, _ = m.Update(key("q"))
	if nm.(Model).helpOpen {
		t.Error("q did not close help")
	}
}
