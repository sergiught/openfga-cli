package playground

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// sevenRowsModel holds seven rows in every list; the fourth carries "qqq" so a
// "qqq" filter leaves exactly one.
func sevenRowsModel() Model {
	m := newTestModel().(Model)
	m.stores = nil
	m.tuples = nil
	m.changes = nil
	m.assertions = nil
	for i := 0; i < 7; i++ {
		tag := fmt.Sprintf("n%d", i)
		if i == 3 {
			tag = "qqq"
		}
		m.stores = append(m.stores, openfga.Store{ID: "id-" + tag, Name: "store-" + tag})
		m.tuples = append(m.tuples, openfga.Tuple{Key: openfga.TupleKey{User: "user:" + tag, Relation: "viewer", Object: "doc:1"}})
		m.changes = append(m.changes, openfga.TupleChange{
			TupleKey:  openfga.TupleKey{User: "user:" + tag, Relation: "viewer", Object: "doc:1"},
			Operation: "TUPLE_OPERATION_WRITE",
		})
		m.assertions = append(m.assertions, openfga.Assertion{
			TupleKey:    openfga.CheckRequestTupleKey{User: "user:" + tag, Relation: "viewer", Object: "doc:1"},
			Expectation: true,
		})
	}
	m.resize()
	m.populateStores()
	m.populateTuples()
	m.populateChanges()
	m.populateAssertions()
	return m
}

func TestFilteredListCounts(t *testing.T) {
	cases := []struct {
		sec            section
		header, status string
		plain          string
		filter         func(m *Model)
	}{
		{secStores, "1 of 7 stores", "store 1/1", "7 stores", func(m *Model) { m.storesList.Model.SetFilterText("qqq") }},
		{secTuples, "1 of 7 tuples", "tuple 1/1", "7 tuples", func(m *Model) { m.tuplesList.Model.SetFilterText("qqq") }},
		{secChanges, "1 of 7 changes", "change 1/1", "7 changes", func(m *Model) { m.changesList.Model.SetFilterText("qqq") }},
		{secAssertions, "1 of 7 assertions", "assertion 1/1", "7 assertions", func(m *Model) { m.assertionsList.Model.SetFilterText("qqq") }},
	}
	for _, c := range cases {
		t.Run(sectionNames[c.sec], func(t *testing.T) {
			m := sevenRowsModel()
			m.section = c.sec
			if got := m.sectionStatus(); got != c.plain {
				t.Fatalf("unfiltered header = %q, want %q", got, c.plain)
			}
			if got := m.positionText(); !strings.HasSuffix(got, "/7") {
				t.Fatalf("unfiltered position = %q, want .../7", got)
			}
			c.filter(&m)
			if got := m.sectionStatus(); got != c.header {
				t.Errorf("filtered header = %q, want %q", got, c.header)
			}
			if got := m.positionText(); got != c.status {
				t.Errorf("filtered position = %q, want %q", got, c.status)
			}
		})
	}
}

func TestTestsKeepFileOrderAfterRun(t *testing.T) {
	m := newTestModel().(Model)
	files := []*modeltest.TestFile{{
		Path:  "a.test.yaml",
		Tests: []modeltest.Test{{Name: "zulu"}, {Name: "alpha"}, {Name: "mike"}},
	}}
	m.wb.workspace = &modeltest.Workspace{TestFiles: files}
	m.wb.files = files
	order := func() []string {
		lines, _, _ := m.wbTreeRowNodes()
		text := ansi.Strip(strings.Join(lines, "\n"))
		type at struct {
			name string
			pos  int
		}
		var found []at
		for _, n := range []string{"zulu", "alpha", "mike"} {
			p := strings.Index(text, n)
			if p < 0 {
				t.Fatalf("%s missing from the tree:\n%s", n, text)
			}
			found = append(found, at{n, p})
		}
		for i := range found {
			for j := i + 1; j < len(found); j++ {
				if found[j].pos < found[i].pos {
					found[i], found[j] = found[j], found[i]
				}
			}
		}
		var names []string
		for _, f := range found {
			names = append(names, f.name)
		}
		return names
	}
	want := "zulu alpha mike"
	if got := strings.Join(order(), " "); got != want {
		t.Fatalf("before a run: %q, want %q", got, want)
	}
	m.wb.results = []modeltest.TestResult{
		{Name: "a/alpha", Passed: true}, {Name: "a/mike", Passed: true}, {Name: "a/zulu", Passed: true},
	}
	if got := strings.Join(order(), " "); got != want {
		t.Errorf("after a run: %q, want %q", got, want)
	}
}

func TestNewAssertionAppendsAtEnd(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("a"))
	for _, r := range "user:zed" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("tab"))
	for _, r := range "admin" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("tab"))
	for _, r := range "repo:x" {
		m, _ = m.Update(key(string(r)))
	}
	for range 3 { // Expect, contextual tuples, context: leave them as they are
		m, _ = m.Update(key("tab"))
	}
	m, _ = m.Update(key("enter"))
	mod := m.(Model)
	if mod.formKind != formNone {
		t.Fatal("submitting should close the form")
	}
	origin := mod.mutationOrigin(mod.storeID, mod.assertModelID, mod.assertionWriteGen)
	m, _ = m.Update(assertionsWrittenMsg{origin: origin, modelID: "model-1"})
	mod = m.(Model)
	// The server hands the set back in its own order, new one first.
	m, _ = m.Update(assertionsLoadedMsg{storeID: mod.storeID, modelID: "model-1", gen: mod.assertLoadGen, assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:zed", Relation: "admin", Object: "repo:x"}, Expectation: true},
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}, Expectation: true},
	}})
	mod = m.(Model)
	if len(mod.assertions) != 2 || mod.assertions[0].TupleKey.User != "user:anne" || mod.assertions[1].TupleKey.User != "user:zed" {
		t.Fatalf("assertions = %+v, want anne then zed", mod.assertions)
	}
	it, ok := mod.assertionsList.Selected()
	if !ok || it.Index != 1 {
		t.Errorf("cursor on %+v (ok=%v), want the new second row", it, ok)
	}
}

func TestChangesListWidensToFitTitles(t *testing.T) {
	build := func(user string) Model {
		m := newTestModel().(Model)
		m.changes = []openfga.TupleChange{{
			TupleKey:  openfga.TupleKey{User: user, Relation: "viewer", Object: "doc:1"},
			Operation: "TUPLE_OPERATION_WRITE",
		}}
		m.section = secChanges
		m.focus = shell.FocusPanel
		tm, _ := m.Update(tea.WindowSizeMsg{Width: 150, Height: 32})
		m = tm.(Model)
		m.populateChanges()
		m.resize()
		return m
	}
	m := build("user:" + strings.Repeat("x", 38))
	rows := ansi.Strip(m.changesList.View())
	full := fga.FormatTuple(m.changes[0].TupleKey)
	if !strings.Contains(rows, full) {
		t.Fatalf("the list row is cut; want %q in:\n%s", full, rows)
	}
	w, _ := m.contentSize()
	if lw := m.listWidth(w); lw > w*6/10 {
		t.Errorf("list width %d is more than 60%% of the %d-column pane", lw, w)
	}
	short := build("user:a")
	if lw := short.listWidth(w); lw != listPaneWidth(w) {
		t.Errorf("short titles: list width %d, want the usual split %d", lw, listPaneWidth(w))
	}
}

func TestCostLegendExplainsInfinity(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 130, Height: 30})
	m, _ = m.Update(modelLoadedMsg{modelID: "gh", graph: githubSampleGraph(t)})
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("v"))
	mm := m.(Model)
	_ = mm.viewString()
	if mm.graphView != 1 {
		t.Fatal("v should open the cost view")
	}
	legend := ansi.Strip(mm.graphHeader)
	if !strings.Contains(legend, "∞ unbounded") {
		t.Errorf("the cost legend does not explain ∞:\n%s", legend)
	}
}

func TestEmptyStateGlyphReadableOnLight(t *testing.T) {
	t.Cleanup(func() { style.SetLight(false); style.Apply(theme.Default()) })
	style.SetLight(true)
	style.SetTheme("aurora")
	out := shell.EmptyState("★", "No assertions yet", "[a] add an assertion", 60, 12)
	muted := lipgloss.NewStyle().Foreground(style.Muted).Render("★")
	faint := lipgloss.NewStyle().Foreground(style.Faintc).Render("★")
	if muted == faint {
		t.Skip("muted and faint coincide on this palette")
	}
	if !strings.Contains(out, muted) || strings.Contains(out, faint) {
		t.Errorf("the empty-state glyph is not drawn in the muted colour:\n%q", out)
	}
}

func TestFailedAssertionWriteKeepsOrder(t *testing.T) {
	mk := func(u string) openfga.Assertion {
		return openfga.Assertion{TupleKey: openfga.CheckRequestTupleKey{User: u, Relation: "viewer", Object: "doc:1"}, Expectation: true}
	}
	server := []openfga.Assertion{mk("user:c"), mk("user:a"), mk("user:b")} // the server's own order
	users := func(m Model) string {
		var s []string
		for _, a := range m.assertions {
			s = append(s, a.TupleKey.User)
		}
		return strings.Join(s, " ")
	}
	load := func(m tea.Model, as []openfga.Assertion) Model {
		mod := m.(Model)
		nm, _ := m.Update(assertionsLoadedMsg{storeID: mod.storeID, modelID: "model-1", gen: mod.assertLoadGen, assertions: as})
		return nm.(Model)
	}
	fill := func(m tea.Model, vals ...string) tea.Model {
		for i, v := range vals {
			if i > 0 {
				m, _ = m.Update(key("tab"))
			}
			for _, r := range v {
				m, _ = m.Update(key(string(r)))
			}
		}
		return m
	}
	cases := map[string]func(tea.Model) tea.Model{
		"delete": func(m tea.Model) tea.Model {
			m, _ = m.Update(key("d"))
			m, _ = m.Update(key("y"))
			return m
		},
		"edit": func(m tea.Model) tea.Model {
			m, _ = m.Update(key("e"))
			m = fill(m, "x") // appended to the first field
			for range 5 {
				m, _ = m.Update(key("tab"))
			}
			m, _ = m.Update(key("enter"))
			return m
		},
		"add": func(m tea.Model) tea.Model {
			m, _ = m.Update(key("a"))
			m = fill(m, "user:new", "viewer", "doc:1")
			for range 3 {
				m, _ = m.Update(key("tab"))
			}
			m, _ = m.Update(key("enter"))
			return m
		},
	}
	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			m := newTestModel()
			m, _ = m.Update(key("7"))
			m = load(m, server)
			m, _ = m.Update(key("down")) // cursor on user:a
			before := users(m.(Model))
			sel, _ := m.(Model).assertionsList.Selected()
			m = act(m)
			mod := m.(Model)
			if !mod.assertionsWriting {
				t.Fatal("the write did not start")
			}
			m, _ = m.Update(assertionsWrittenMsg{origin: mod.mutationOrigin(mod.storeID, mod.assertModelID, mod.assertionWriteGen), err: errors.New("boom")})
			mod = load(m, server)
			if got := users(mod); got != before {
				t.Errorf("order after a failed %s = %q, want %q", name, got, before)
			}
			if it, ok := mod.assertionsList.Selected(); !ok || it.Index != sel.Index {
				t.Errorf("cursor on %+v, want row %d", it, sel.Index)
			}
		})
	}
}

func TestCappedHeadersFollowTheFilter(t *testing.T) {
	cases := []struct {
		sec            section
		plain, matched string
		cap            func(m *Model)
		filter         func(m *Model)
		clear          func(m *Model)
	}{
		{secTuples, "first 7 tuples (more exist)", "1 of first 7 tuples",
			func(m *Model) { m.tuplesCapped = true },
			func(m *Model) { m.tuplesList.Model.SetFilterText("qqq") },
			func(m *Model) { m.tuplesList.Model.SetFilterText("") }},
		{secChanges, "latest 7 of 250 changes", "1 of latest 7 changes",
			func(m *Model) { m.changesCapped, m.changesTotal = true, 250 },
			func(m *Model) { m.changesList.Model.SetFilterText("qqq") },
			func(m *Model) { m.changesList.Model.SetFilterText("") }},
	}
	for _, c := range cases {
		t.Run(sectionNames[c.sec], func(t *testing.T) {
			m := sevenRowsModel()
			m.section = c.sec
			c.cap(&m)
			if got := m.sectionStatus(); got != c.plain {
				t.Fatalf("unfiltered header = %q, want %q", got, c.plain)
			}
			c.filter(&m)
			if got := m.sectionStatus(); got != c.matched {
				t.Errorf("filtered header = %q, want %q", got, c.matched)
			}
			c.clear(&m)
			if got := m.sectionStatus(); got != c.plain {
				t.Errorf("cleared header = %q, want %q", got, c.plain)
			}
		})
	}
}

func TestProfilesPositionFollowsTheFilter(t *testing.T) {
	m := sevenRowsModel()
	m.section = secProfiles
	m.cli.Config.Profiles = map[string]config.Profile{}
	for _, n := range []string{"alpha", "beta", "qqq"} {
		m.cli.Config.Profiles[n] = config.Profile{}
	}
	m.profilesList.SetItems(manyItems(3))
	if got := m.positionText(); got != "profile 1/3" {
		t.Fatalf("unfiltered profile position = %q, want profile 1/3", got)
	}
	m.profilesList.Model.SetFilterText("02")
	if got := m.positionText(); got != "profile 1/1" {
		t.Fatalf("filtered profile position = %q, want profile 1/1", got)
	}
}

// After a successful write the order just written is the order shown, even
// when the server hands the set back in its own order.
func TestSuccessfulAssertionSaveAdoptsOrder(t *testing.T) {
	mk := func(u string) openfga.Assertion {
		return openfga.Assertion{TupleKey: openfga.CheckRequestTupleKey{User: u, Relation: "viewer", Object: "doc:1"}, Expectation: true}
	}
	load := func(m tea.Model, as []openfga.Assertion) tea.Model {
		mod := m.(Model)
		m, _ = m.Update(assertionsLoadedMsg{storeID: mod.storeID, modelID: "model-1", gen: mod.assertLoadGen, assertions: as})
		return m
	}
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m = load(m, []openfga.Assertion{mk("user:c"), mk("user:a"), mk("user:b")})
	m, _ = m.Update(key("down")) // cursor on user:a
	m, _ = m.Update(key("e"))
	m, _ = m.Update(key("x")) // user:a becomes xuser:a
	for range 5 {
		m, _ = m.Update(key("tab"))
	}
	m, _ = m.Update(key("enter"))
	mod := m.(Model)
	if !mod.assertionsWriting {
		t.Fatal("the write did not start")
	}
	m, _ = m.Update(assertionsWrittenMsg{origin: mod.mutationOrigin(mod.storeID, mod.assertModelID, mod.assertionWriteGen), modelID: "model-1"})
	m = load(m, []openfga.Assertion{mk("xuser:a"), mk("user:b"), mk("user:c")}) // the server's own order
	var got []string
	for _, a := range m.(Model).assertions {
		got = append(got, a.TupleKey.User)
	}
	if want := "user:c xuser:a user:b"; strings.Join(got, " ") != want {
		t.Fatalf("order = %q, want %q", strings.Join(got, " "), want)
	}
}
