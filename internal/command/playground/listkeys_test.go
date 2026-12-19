package playground

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

func manyItems(n int) []uilist.Item {
	items := make([]uilist.Item, n)
	for i := range items {
		items[i] = uilist.Item{ID: fmt.Sprintf("id-%02d", i), TitleText: fmt.Sprintf("item %02d", i)}
	}
	return items
}

func rawKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Text: string(code)} }

// K-M9: d is a command in Profiles, Stores, Tuples and Assertions, so the list
// must never page on d or u there; Changes keeps its paging.
func TestDAndUNeverPageWhereDIsACommand(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	lists := map[string]*uilist.List{
		"profiles": m.profilesList, "stores": m.storesList,
		"tuples": m.tuplesList, "assertions": m.assertionsList,
	}
	for name, l := range lists {
		l.SetSize(60, 12)
		l.SetItems(manyItems(40))
		for _, k := range []rune{'d', 'u'} {
			l.SelectIndex(20)
			l.Update(rawKey(k))
			if got := l.Model.Index(); got != 20 {
				t.Errorf("%s: %q moved the cursor to %d; it must not page", name, string(k), got)
			}
		}
	}
	m.changesList.SetSize(60, 12)
	m.changesList.SetItems(manyItems(40))
	m.changesList.Update(rawKey('d'))
	if m.changesList.Model.Index() == 0 {
		t.Error("changes: d must still page")
	}
}

// K-M10: the first esc clears an applied filter and stays in the panel; the
// second leaves.
func TestEscClearsAppliedFilterBeforeLeavingPanel(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secProfiles
	m.focus = shell.FocusPanel
	m.profilesList.SetSize(60, 12)
	m.profilesList.SetItems(manyItems(10))
	var tm tea.Model = m
	for _, k := range []tea.KeyPressMsg{rawKey('/'), rawKey('1'), key("enter")} {
		tm, _ = tm.Update(k)
	}
	m = tm.(Model)
	if !m.profilesList.FilterApplied() {
		t.Fatal("setup: filter should be applied")
	}
	tm, _ = tm.Update(key("esc"))
	m = tm.(Model)
	if m.profilesList.FilterApplied() {
		t.Fatal("first esc should clear the filter")
	}
	if m.focus != shell.FocusPanel {
		t.Fatal("first esc must stay in the panel")
	}
	tm, _ = tm.Update(key("esc"))
	if tm.(Model).focus != shell.FocusSidebar {
		t.Fatal("second esc should leave the panel")
	}
}

func TestFindHidesAllHintNamesEsc(t *testing.T) {
	if got := findHidesAllHint(3); got != "esc clear filter (hiding 3 rows)" {
		t.Fatalf("hint = %q", got)
	}
}

// K-M12: Tests and API Logs lists page and jump.
func TestTestsTreePagesAndJumps(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	var files []*modeltest.TestFile
	for i := 0; i < 30; i++ {
		files = append(files, &modeltest.TestFile{Path: fmt.Sprintf("f%02d.test.yaml", i)})
	}
	m.wb.workspace = &modeltest.Workspace{TestFiles: files}
	m.wb.files = files
	last := len(m.wbVisibleNodes()) - 1
	step := func(k string) int {
		nm, _ := m.handleTestResultsKey(k)
		m = nm.(Model)
		return m.wb.treeSel
	}
	if got := step("end"); got != last {
		t.Fatalf("end: %d want %d", got, last)
	}
	if got := step("home"); got != 0 {
		t.Fatalf("home: %d", got)
	}
	if got := step("G"); got != last {
		t.Fatalf("G: %d", got)
	}
	if got := step("g"); got != 0 {
		t.Fatalf("g: %d", got)
	}
	if got := step("pgdown"); got <= 1 {
		t.Fatalf("pgdown: %d", got)
	}
	down := m.wb.treeSel
	if got := step("pgup"); got >= down {
		t.Fatalf("pgup: %d from %d", got, down)
	}
}

func TestAPILogsListPagesAndJumps(t *testing.T) {
	var es []apilog.Entry
	for i := 0; i < 40; i++ {
		es = append(es, sampleEntry())
	}
	m := apiLogModel(es...)
	m = pressAPILog(m, "end")
	if m.apiLogSel != 39 {
		t.Fatalf("end: %d", m.apiLogSel)
	}
	m = pressAPILog(m, "home")
	if m.apiLogSel != 0 {
		t.Fatalf("home: %d", m.apiLogSel)
	}
	m = pressAPILog(m, "G")
	if m.apiLogSel != 39 {
		t.Fatalf("G: %d", m.apiLogSel)
	}
	m = pressAPILog(m, "g")
	m = pressAPILog(m, "pgdown")
	if m.apiLogSel == 0 {
		t.Fatal("pgdown should move the selection")
	}
	sel := m.apiLogSel
	m = pressAPILog(m, "pgup")
	if m.apiLogSel >= sel {
		t.Fatalf("pgup: %d from %d", m.apiLogSel, sel)
	}
}
