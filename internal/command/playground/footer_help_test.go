package playground

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/apilog"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"

	"github.com/stretchr/testify/assert"
)

// TestNoHelpHintWhereQuestionMarkIsTyped covers the states whose handleKey
// types or swallows "?": the footer must not offer "? help" or "? more" there,
// and "?" must not open the help.
func TestNoHelpHintWhereQuestionMarkIsTyped(t *testing.T) {
	tests := []struct {
		name string
		sec  section
		keys []string
		set  func(*Model)
	}{
		{"tuple form", secTuples, []string{"a"}, nil},
		{"error dialog", secTuples, nil, func(m *Model) { m.formErr = "the server said no" }},
		{"dsl editor", secModel, []string{"e"}, nil},
		{"query editing", secQuery, []string{"enter"}, nil},
		{"model picker", secModel, []string{"m"}, nil},
		{"history picker", secQuery, []string{"H"}, func(m *Model) {
			m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, ok: true}}
		}},
		{"new test prompt", secTestResults, nil, func(m *Model) { m.wb.newPromptOpen = true }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.section, m.focus = tc.sec, shell.FocusPanel
			if tc.set != nil {
				tc.set(&m)
			}
			var tm tea.Model = m
			for _, k := range tc.keys {
				tm, _ = tm.Update(key(k))
			}
			m = tm.(Model)
			if !m.questionIsTyped() {
				t.Fatalf("state not reached: %+v", m.formKind)
			}
			row := statusRow(m)
			for _, bad := range []string{"? help", "? more"} {
				if strings.Contains(row, bad) {
					t.Errorf("status row offers %q: %s", bad, row)
				}
			}
			tm, _ = m.Update(key("?"))
			if tm.(Model).helpOpen {
				t.Error("? opened the help")
			}
		})
	}
}

// With glyphs off the "1–9" hint is spelled "1-9" everywhere it appears.
func TestGlyphsOffFoldsTheDigitRangeDash(t *testing.T) {
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
	m := newTestModel().(Model)
	m.helpOpen = true
	if got := ansi.Strip(m.viewString()); strings.Contains(got, "–") || !strings.Contains(got, "1-9") {
		t.Errorf("help body with glyphs off:\n%s", got)
	}
	m.helpOpen = false
	m.focus = shell.FocusSidebar
	if row := statusRow(m); strings.Contains(row, "–") {
		t.Errorf("status row with glyphs off keeps an en dash: %s", row)
	}
	m.firstRun = true
	texts := bootNoticeTexts(m.Init())
	if len(texts) == 0 {
		t.Fatal("Init emitted no first-run notice")
	}
	for _, tx := range texts {
		if strings.Contains(tx, "–") {
			t.Errorf("first-run notice with glyphs off keeps an en dash: %s", tx)
		}
	}
}

func footerKeys(m Model) string {
	acts, _ := m.footerActions()
	var parts []string
	for _, a := range acts {
		parts = append(parts, a.Key+" "+a.Label)
	}
	return strings.Join(parts, " | ")
}

func TestModelFooterWithoutSelectionLeadsWithTab(t *testing.T) {
	m := newTestModel().(Model)
	m = press(t, m, "3") // opening the section lays the model out
	m.focus = shell.FocusPanel
	m.graphSel = "" // as on a model none of whose types has relations
	got := footerKeys(m)
	if !strings.HasPrefix(got, "tab select") || strings.Contains(got, "↵ ") || strings.Contains(got, "a edges") {
		t.Errorf("no selection: %s", got)
	}
	if hasKey(m, "enter") || hasKey(m, "a") {
		t.Error("no selection: enter and a have nothing to act on")
	}
	m = press(t, m, "tab")
	if got := footerKeys(m); !strings.Contains(got, "tab next type") || !hasKey(m, "a") {
		t.Errorf("after tab (sel %q): %s", m.graphSel, got)
	}
	m = press(t, m, "tab") // the first type has no relations to show
	if !hasKey(m, "enter") {
		t.Errorf("%q has relations, yet enter does nothing", m.graphSel)
	}
}

func TestSidebarFooterOffersOnlyKeysThatWork(t *testing.T) {
	for _, sec := range []section{secQuery, secAPILogs} {
		m := newTestModel().(Model)
		m.section, m.focus = sec, shell.FocusSidebar
		got := footerKeys(m)
		for _, bad := range []string{"tab ", "ctrl+s", "J/K"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s sidebar footer offers %q: %s", sectionNames[sec], bad, got)
			}
		}
	}
}

// With the resolution tree open beside it, the sidebar still says its own keys:
// esc closes the tree from the panel only.
func TestSidebarFooterSaysItsOwnKeysBesideAnOpenTree(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.focus, m.storeID, m.showRes = secQuery, shell.FocusSidebar, "s", true
	assert.Equal(t, []string{"↑↓ move", "↵ open", "1–9 jump", "ctrl+k palette", "q quit"}, m.statusKeys())
	m.focus = shell.FocusPanel
	assert.Contains(t, m.statusKeys(), "esc close")
}

func TestSidebarEnterSaysOpen(t *testing.T) {
	for i, name := range sectionNames {
		m := newTestModel().(Model)
		m.section, m.focus = section(i), shell.FocusSidebar
		got := footerKeys(m)
		want := "↵ open"
		if section(i) == secQuery {
			want = "↵ edit"
		}
		if !strings.Contains(got, want) {
			t.Errorf("%s sidebar footer lacks %q: %s", name, want, got)
		}
	}
}

func TestPaletteSameNameStoresSwitchToTheirOwnStore(t *testing.T) {
	m := newTestModel().(Model)
	m.stores = []openfga.Store{{ID: "01AAAAAAAAAAAAAAAAAAAAAAA1", Name: "staging"}, {ID: "01BBBBBBBBBBBBBBBBBBBBBBB2", Name: "staging"}}
	var tm tea.Model = m
	for _, k := range []string{"ctrl+k", "s", "t", "a", "g", "i", "n", "g", "down", "enter"} {
		tm, _ = tm.Update(key(k))
	}
	if got := tm.(Model).storeID; got != "01BBBBBBBBBBBBBBBBBBBBBBB2" {
		t.Errorf("storeID = %q, want the second staging store", got)
	}
	titles := map[string]bool{}
	for _, c := range m.paletteCommands() {
		if strings.Contains(c.title, "staging") {
			titles[c.title] = true
		}
	}
	if len(titles) != 2 {
		t.Errorf("same-name store rows are not told apart: %v", titles)
	}
}

func TestCostViewFooters(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.graphView = secModel, 1
	m.focus = shell.FocusSidebar
	if got := footerKeys(m); !strings.Contains(got, "v diagram") || strings.Contains(got, "a edges") {
		t.Errorf("sidebar: %s", got)
	}
	m.focus = shell.FocusPanel
	got := footerKeys(m)
	for _, w := range []string{"v diagram", "e ", "m ", "o "} {
		if !strings.Contains(got, w) {
			t.Errorf("panel footer lacks %q: %s", w, got)
		}
	}
	for _, k := range []string{"B", "r"} { // these have no footer entry
		if !hasKey(m, k) {
			t.Errorf("cost view lacks the action on %q", k)
		}
	}
	row := func(m Model) string {
		for _, c := range m.paletteCommands() {
			if c.title == "Cost view" || c.title == "Diagram view" {
				return c.title
			}
		}
		return ""
	}
	if got := row(m); got != "Diagram view" {
		t.Errorf("cost view palette row = %q", got)
	}
	m.graphView = 0
	if got := row(m); got != "Cost view" {
		t.Errorf("diagram palette row = %q", got)
	}
}

// While a list's "/" filter is being typed the footer shows the filter's own
// keys: every other hinted key would type a letter, and "?" is typed too.
func TestFilterTypingFooter(t *testing.T) {
	for _, sec := range []section{secProfiles, secStores, secTuples, secChanges, secAssertions} {
		m := newTestModel().(Model)
		m.section, m.focus = sec, shell.FocusPanel
		tm, _ := m.Update(key("/"))
		m = tm.(Model)
		if lst := m.activeList(); lst == nil || !lst.SettingFilter() {
			t.Fatalf("%s: filter not open", sectionNames[sec])
		}
		// There is nothing to apply in a blank filter, nor in one with no hit,
		// and no store's name has an a.
		letter := "a"
		if sec == secStores {
			letter = "o"
		}
		tm, _ = m.Update(key(letter))
		m = tm.(Model)
		got := footerKeys(m)
		if row := statusRow(m); !strings.Contains(got, "↵ apply") || !strings.Contains(row, "esc cancel") {
			t.Errorf("%s: footer lacks the filter keys: %s / %s", sectionNames[sec], got, row)
		}
		for _, bad := range []string{"? help", "a add", "d delete", "esc back"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: footer offers %q while typing: %s", sectionNames[sec], bad, got)
			}
		}
		if row := statusRow(m); strings.Contains(row, "? help") || strings.Contains(row, "? more") {
			t.Errorf("%s: status row offers help while typing: %s", sectionNames[sec], row)
		}
	}
}

func TestAssertionsHelpListsReload(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.focus = secAssertions, shell.FocusPanel
	m.helpOpen = true
	if got := ansi.Strip(m.viewString()); !strings.Contains(got, "reload") {
		t.Errorf("assertions help lacks the reload row:\n%s", got)
	}
}

func TestTestsFooterCoverageLabelFlips(t *testing.T) {
	m := testsPanel(t)
	if got := titleTexts(m); !slices.Contains(got, "Coverage") {
		t.Errorf("coverage hidden: %q", got)
	}
	m.wb.showCoverage = true
	if got := titleTexts(m); !slices.Contains(got, "* Coverage") || slices.Contains(got, "Coverage") {
		t.Errorf("coverage shown: %q", got)
	}
}

func TestRunningFooterHasEscBack(t *testing.T) {
	m := testsPanel(t)
	m.wb.running = true
	if row := statusRow(m); !strings.Contains(row, "esc back") {
		t.Errorf("running status row: %s", row)
	}
}

func TestTestsExpandHintFlips(t *testing.T) {
	m := testsPanel(t)
	if got := footerKeys(m); !strings.Contains(got, "↵ collapse") || strings.Contains(got, "↵ expand") {
		t.Errorf("expanded file row: %s", got)
	}
	tm, _ := m.Update(key("enter"))
	m = tm.(Model)
	if got := footerKeys(m); !strings.Contains(got, "↵ expand") || strings.Contains(got, "↵ collapse") {
		t.Errorf("collapsed file row: %s", got)
	}
}

func TestAPILogsRawHintNeedsDetail(t *testing.T) {
	m := newTestModel().(Model)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry())
	m.section, m.focus = secAPILogs, shell.FocusPanel
	m.apiLogTab = apiLogTabReqBody
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m = tm.(Model)
	if !m.splitNarrow() || m.detailFull {
		t.Fatalf("setup: want a narrow window on the list (narrow=%v full=%v)", m.splitNarrow(), m.detailFull)
	}
	if got := footerKeys(m); strings.Contains(got, "v raw/pretty") {
		t.Errorf("no detail pane drawn, footer offers raw/pretty: %s", got)
	}
	if row := strings.Join(m.statusKeys(), "|"); strings.Contains(row, "v raw/pretty") {
		t.Errorf("status keys offer raw/pretty: %s", row)
	}
	tm, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m = tm.(Model)
	if got := footerKeys(m); !strings.Contains(got, "v raw/pretty") {
		t.Errorf("detail drawn, footer lacks raw/pretty: %s", got)
	}
}

func TestAddAssertionFieldOrderMatchesQueries(t *testing.T) {
	order := func(f interface{ View() string }, labels []string) []string {
		// The query form keeps a margin for its resting bar.
		view := strings.ReplaceAll(ansi.Strip(f.View()), "\n  ", "\n")
		var got []string
		for len(labels) > 0 {
			best, bi := -1, -1
			for i, l := range labels {
				if p := strings.Index(view, "\n"+l); p >= 0 && (best < 0 || p < best) {
					best, bi = p, i
				}
			}
			if bi < 0 {
				break
			}
			got = append(got, labels[bi])
			labels = append(labels[:bi], labels[bi+1:]...)
		}
		return got
	}
	g := sampleGraph()
	qf := buildQueryForm("check", 100, true, g)
	af := buildWriteAssertionForm(100, g)
	af.SetValues([]string{"", "", "", "true", "true"})
	syncAssertionContext(af)
	q := order(qf, []string{"Context (JSON)", "Contextual Tuples"})
	a := order(af, []string{"Context (JSON)", "Contextual Tuples"})
	if strings.Join(q, ",") != strings.Join(a, ",") {
		t.Errorf("assertion form order %v, queries %v", a, q)
	}
}

func TestToggleHintOnlyOnToggleField(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.focus = secAssertions, shell.FocusPanel
	tm, _ := m.Update(key("a"))
	m = tm.(Model)
	if m.formKind != formWriteAssertion {
		t.Fatalf("form not open: %v", m.formKind)
	}
	if got := strings.Join(m.formHints(), " · "); strings.Contains(got, "space toggle") {
		t.Errorf("User field offers the toggle: %s", got)
	}
	for m.form.FocusedLabel() != "Expect" {
		tm, _ = m.Update(key("tab"))
		m = tm.(Model)
	}
	if got := strings.Join(m.formHints(), " · "); !strings.Contains(got, "space toggle") {
		t.Errorf("Expect field lacks the toggle hint: %s", got)
	}
	for range 4 { // past the context switch and the two buttons, back to User
		tm, _ = m.Update(key("tab"))
		m = tm.(Model)
	}
	if got := strings.Join(m.formHints(), " · "); strings.Contains(got, "space toggle") {
		t.Errorf("%s field offers the toggle: %s", m.form.FocusedLabel(), got)
	}
}

func TestSelectStoreFirstWordingIsUniform(t *testing.T) {
	const want = "Select a store first (press 2)"
	for sec := range sectionNames {
		m := newTestModel().(Model)
		m.storeID = ""
		m.tuples, m.changes, m.assertions = nil, nil, nil
		m.section, m.focus = section(sec), shell.FocusPanel
		v := ansi.Strip(m.viewString())
		switch section(sec) {
		case secProfiles, secStores, secModel, secAPILogs, secTestResults:
			continue // these do not need a store
		}
		if !strings.Contains(v, want) {
			t.Errorf("%s: no %q in:\n%s", sectionNames[sec], want, v)
		}
		if strings.Contains(v, "—") {
			t.Errorf("%s: em dash wording left over", sectionNames[sec])
		}
	}
}

func TestModelTabSelectNotOfferedInOptimizerViews(t *testing.T) {
	for _, v := range []optView{optReview, optBench} {
		m := newTestModel().(Model)
		m.section, m.focus = secModel, shell.FocusPanel
		m.opt.view = v
		if got := footerKeys(m); strings.Contains(got, "tab select") {
			t.Errorf("optimizer view %v offers tab select: %s", v, got)
		}
	}
}

// The cost view says "pan" in the status cue, like its footer.
func TestCostViewCueSaysPan(t *testing.T) {
	tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	tm, _ = tm.Update(modelLoadedMsg{modelID: "m", graph: largeGraph()})
	m := tm.(Model)
	m.section, m.focus, m.graphView = secModel, shell.FocusPanel, 1
	_ = m.viewString()
	if got := m.positionText(); strings.Contains(got, "scroll") {
		t.Errorf("cost view cue: %q", got)
	}
}

func TestDeletedAssertionDropsResultToast(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(assertTestMsg{
		results: []assertResult{{ran: true, pass: true}, {ran: true}},
		passed:  1, total: 2,
	})
	if v := stripANSIView(m.(Model).toasts.View()); !strings.Contains(v, "1/2 passed") {
		t.Fatalf("setup: the result toast is missing:\n%s", v)
	}
	mod := m.(Model)
	m, _ = m.Update(assertionsWrittenMsg{origin: mod.mutationOrigin(mod.storeID, mod.assertModelID, mod.assertionWriteGen), modelID: "model-1"})
	if v := stripANSIView(m.(Model).toasts.View()); strings.Contains(v, "1/2 passed") {
		t.Fatalf("the result toast outlived the edit it described:\n%s", v)
	}
	// A second run replaces, not stacks.
	m, _ = m.Update(assertTestMsg{results: []assertResult{{ran: true}}, passed: 0, total: 1})
	m, _ = m.Update(assertTestMsg{results: []assertResult{{ran: true, pass: true}}, passed: 1, total: 1})
	if v := stripANSIView(m.(Model).toasts.View()); strings.Contains(v, "0/1 passed") {
		t.Fatalf("a rerun must replace the previous result:\n%s", v)
	}
}

func TestHelpAt41x10ShowsBindingsAndPagesByScreen(t *testing.T) {
	m := helpModel(41, 10, secTuples)
	m.helpOpen = true
	if view := ansi.Strip(m.viewString()); !strings.Contains(view, "A tuple is one fact") {
		t.Fatalf("the small help does not open with what a tuple is:\n%s", view)
	}
	// The sentences may take the first screens; the keys are a page or two on.
	hasBinding := false
	for range 6 {
		m = press(t, m, "pgdown")
		for _, l := range strings.Split(ansi.Strip(m.viewString()), "\n") {
			hasBinding = hasBinding || strings.Contains(l, "move") || strings.Contains(l, "filter")
		}
	}
	if !hasBinding {
		t.Fatalf("paging reaches no key binding row:\n%s", ansi.Strip(m.viewString()))
	}
	_, body := m.dialogContent()
	rows := len(m.sh.DialogBodyLines(body)) - m.sh.DialogMaxScroll(body)
	if rows < 2 {
		t.Fatalf("setup: %d visible rows", rows)
	}
	if got := m.helpPage(); got != rows {
		t.Fatalf("helpPage = %d, want the %d visible rows", got, rows)
	}
}

func TestHelpFooterHidesScrollWhenItFits(t *testing.T) {
	m := helpModel(148, 39, secProfiles)
	m.helpOpen = true
	_ = m.viewString()
	if got := m.helpFooterText(); strings.Contains(got, "scroll") {
		t.Fatalf("help fits at 148x39 but the footer offers scrolling: %q", got)
	}
	m = helpModel(41, 10, secTuples)
	m.helpOpen = true
	_ = m.viewString()
	if got := m.helpFooterText(); !strings.Contains(got, "scroll") {
		t.Fatalf("help overflows at 41x10 but the footer lacks the scroll keys: %q", got)
	}
}

// A key that only answers "select a store first" is not advertised until a
// store is selected.
func TestFooterHidesStoreKeysWithoutAStore(t *testing.T) {
	for _, tc := range []struct {
		name    string
		section section
		hints   []string
		quiet   []string // keys with no footer entry
	}{
		{"model", secModel, []string{"e edit", "m switch model", "o optimize"}, []string{"B", "r"}},
		{"tuples", secTuples, []string{"a add", "d delete", "f server filter"}, []string{"r"}},
		{"changes", secChanges, nil, []string{"r"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := sizedModel(t, 160, 40)
			m.section, m.focus = tc.section, shell.FocusPanel
			if got := strings.Join(offered(m), " | "); !hasAll(got, tc.hints) {
				t.Fatalf("with a store, footer %q must carry %q", got, tc.hints)
			}
			for _, k := range tc.quiet {
				if !hasKey(m, k) {
					t.Errorf("with a store, no action on %q", k)
				}
			}
			m.storeID = ""
			for _, k := range tc.quiet {
				if hasKey(m, k) {
					t.Errorf("no store: the action on %q still applies", k)
				}
			}
			got := footerKeys(m)
			for _, h := range tc.hints {
				if strings.Contains(got, h) {
					t.Errorf("no store: footer %q still advertises %q", got, h)
				}
			}
			keys := strings.Join(m.statusKeys(), " | ")
			for _, h := range []string{"e edit", "m switch", "f server filter", "a add", "r reload"} {
				if strings.Contains(keys, h) {
					t.Errorf("no store: status keys %q still advertise %q", keys, h)
				}
			}
		})
	}
}

// hasKey is whether an action on key applies.
func hasKey(m Model, key string) bool {
	return slices.ContainsFunc(m.actions(), func(a action) bool { return a.key == key })
}

func hasAll(s string, parts []string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
