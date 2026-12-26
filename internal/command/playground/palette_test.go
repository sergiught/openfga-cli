package playground

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func openPalette(t *testing.T) Model {
	t.Helper()
	// A theme row under the cursor is previewed, which switches the motion on.
	was := motion.Enabled()
	t.Cleanup(func() { motion.Enable(was) })
	m := newTestModel().(Model)
	m.width, m.height = 140, 50
	m.resize()
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	return nm.(Model)
}

// pickPalette filters the palette to title and presses enter.
func pickPalette(t *testing.T, m Model, title string) (Model, tea.Cmd) {
	t.Helper()
	var tm tea.Model = m
	for _, r := range title {
		tm, _ = tm.Update(key(string(r)))
	}
	nm, cmd := tm.Update(key("enter"))
	return nm.(Model), cmd
}

func TestPaletteListsActions(t *testing.T) {
	m := openPalette(t)
	m.section = secTuples
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry()) // an empty log has nothing to clear
	wbSeedDocuments(&m)           // and there are tests to run
	have := map[string]string{}
	for _, c := range m.paletteCommands() {
		have[c.title] = c.keyHint
	}
	want := []string{"Add tuple", "Run a check", "Edit model DSL", "Switch model", "Add assertion",
		"Run all assertions", "Run tests", "New test file", "Reload", "Clear API logs", "Help", "Quit",
		"Store: demo" + currentMark(), "Store: other"}
	want = append(want, sectionNames...)
	for _, w := range want {
		if _, ok := have[w]; !ok {
			t.Errorf("palette lacks %q (have %v)", w, have)
		}
	}
}

func TestPaletteReloadOnlyWhereSupported(t *testing.T) {
	for sec, want := range map[section]bool{secTuples: true, secQuery: false, secTestResults: false, secAPILogs: false} {
		m := newTestModel().(Model)
		m.section = sec
		got := false
		for _, c := range m.paletteCommands() {
			got = got || c.title == "Reload"
		}
		if got != want {
			t.Errorf("section %v: Reload present = %v, want %v", sec, got, want)
		}
	}
}

func TestPaletteShowsTheKeyBesideTheName(t *testing.T) {
	m := openPalette(t)
	m.section = secTuples
	m.openPalette()
	if v := stripANSIView(m.viewString()); !regexp.MustCompile(`Delete the tuple +d `).MatchString(v) {
		t.Fatalf("no key beside the name:\n%s", v)
	}
}

func TestPaletteOmitsStoreActionsWithoutStore(t *testing.T) {
	m := newTestModel().(Model)
	m.storeID = ""
	for _, c := range m.paletteCommands() {
		switch c.title {
		case "Add tuple", "Run a check", "Edit model DSL", "Switch model", "Add assertion", "Run all assertions":
			t.Errorf("%q should be omitted without a store", c.title)
		}
	}
}

func TestPaletteSwitchStore(t *testing.T) {
	m := openPalette(t)
	got, cmd := pickPalette(t, m, "Store: other")
	if got.storeID != "store-2" || cmd == nil || got.pal != nil {
		t.Fatalf("storeID=%q cmd=%v open=%v, want store-2 selected", got.storeID, cmd != nil, got.pal != nil)
	}
}

func TestPaletteAddTuple(t *testing.T) {
	got, _ := pickPalette(t, openPalette(t), "Add tuple")
	if got.section != secTuples || got.focus != shell.FocusPanel || got.formKind != formWriteTuple {
		t.Fatalf("section=%v focus=%v form=%v", got.section, got.focus, got.formKind)
	}
}

func TestPaletteRunCheck(t *testing.T) {
	m := openPalette(t)
	m.qmode = 2
	got, _ := pickPalette(t, m, "Run a check")
	if got.section != secQuery || got.focus != shell.FocusPanel || queryModes[got.qmode] != "check" || !got.editing {
		t.Fatalf("section=%v focus=%v mode=%v editing=%v", got.section, got.focus, queryModes[got.qmode], got.editing)
	}
}

func TestPaletteGoToLandsInPanel(t *testing.T) {
	got, _ := pickPalette(t, openPalette(t), "Go to Changes")
	if got.section != secChanges || got.focus != shell.FocusPanel {
		t.Fatalf("section=%v focus=%v", got.section, got.focus)
	}
}

func TestPaletteFilterMatchesWords(t *testing.T) {
	m := openPalette(t)
	for _, r := range "tup" {
		nm, _ := m.Update(key(string(r)))
		m = nm.(Model)
	}
	plain := stripANSIView(m.viewString())
	for _, w := range []string{"Add tuple", "Tuples"} {
		if !strings.Contains(plain, w) {
			t.Errorf("%q should match %q:\n%s", "tup", w, plain)
		}
	}
	// Every word, in any order: a row that finds only one of them is gone.
	for query, want := range map[string][]string{
		"tuple add":  {"Add tuple"},
		"add  tuple": {"Add tuple"},
		// "Tuple Queries" has the letters of "tuples" in order, so it follows.
		"go tuples": {"Tuples", "Tuple Queries"},
	} {
		m := openPalette(t)
		for _, r := range query {
			nm, _ := m.Update(key(string(r)))
			m = nm.(Model)
		}
		var got []string
		for _, c := range m.paletteRows() {
			got = append(got, c.title)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q rows = %q, want %q", query, got, want)
		}
	}
}

// "Run a check" changes the mode the way tab does: what was typed carries to
// the fields with the same label.
func TestPaletteRunCheckCarriesValues(t *testing.T) {
	m := openPalette(t)
	m.setQueryMode(1) // list-objects: User, Relation, Object type
	m.qform.SetValues([]string{"user:anne", "viewer", "document", "false"})
	got, _ := pickPalette(t, m, "Run a check")
	vals := got.qform.Values()
	if queryModes[got.qmode] != "check" || vals[0] != "user:anne" || vals[1] != "viewer" {
		t.Fatalf("mode %s, values %q: want user:anne and viewer carried into check", queryModes[got.qmode], vals)
	}
}
