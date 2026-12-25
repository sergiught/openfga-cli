package playground

import (
	"github.com/stretchr/testify/assert"
	"io"
	"regexp"
	"strings"
	"testing"

	bubbleslist "charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/optimize/bench"

	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

// newPaneModel builds a Model holding an editor on value, with a shell sized so contentSize() is deterministic.
func newPaneModel(value string, totalW int) Model {
	sh := shell.New()
	sh.SetSize(totalW, 30)
	ed := vimedit.New()
	ed.SetValue(value)
	return Model{sh: sh, editor: ed, clock: motion.NewClock(), cli: cli.New(log.New(io.Discard), config.New(), "test")}
}

func TestEditorBodyShowsFooterOnError(t *testing.T) {
	m := newPaneModel("model\n  schema 1.1\ntype user\n  relations\n    define x [user]\n", 80)
	m.editorDiags = dsl.Diagnostics(m.editor.Value())
	if len(m.editorDiags) == 0 {
		t.Fatal("precondition: expected a diagnostic")
	}
	if out := m.editorBody(); !strings.Contains(out, "error line") {
		t.Fatalf("expected footer 'error line', got:\n%s", out)
	}
}

func TestEditorBodyFooterShowsMoreCountForMultipleErrors(t *testing.T) {
	m := newPaneModel("model\n", 80)
	m.editorDiags = []dsl.Diagnostic{{Line: 5, Col: 1, Msg: "a"}, {Line: 6, Col: 1, Msg: "b"}}
	out := m.editorBody()
	if !strings.Contains(out, "(+1 more)") {
		t.Fatalf("expected '(+1 more)' in footer, got:\n%s", out)
	}
	if !strings.Contains(out, "error line 6") { // Line 5 shown 1-based
		t.Fatalf("expected 'error line 6' in footer, got:\n%s", out)
	}
}

func TestEditorPaneHighlightsAndDrawsCursor(t *testing.T) {
	m := newPaneModel("type user", 80)
	m.editor.HandleKey(vimedit.Key{Name: "right"})
	m.editor.HandleKey(vimedit.Key{Name: "right"})
	if c := m.editor.Cursor(); c != (vimedit.Pos{Row: 0, Col: 2}) {
		t.Fatalf("precondition: expected cursor at 0:2, got %+v", c)
	}
	out := m.editorPane(80, 10)
	if !strings.Contains(out, "\x1b[7m") {
		t.Fatalf("expected reverse-video cursor block, got:\n%q", out)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("expected syntax coloring, got:\n%q", out)
	}
}

func TestEditorPaneErrorMarkerNoRowShift(t *testing.T) {
	m := newPaneModel("model\n  schema 1.1\ntype user\n  relations\n    define x [user]\n", 80)
	m.editorDiags = dsl.Diagnostics(m.editor.Value())
	if len(m.editorDiags) == 0 {
		t.Fatal("precondition: expected a diagnostic")
	}
	out := m.editorPane(80, 10)
	// 5 non-empty source lines + 1 trailing empty line = 6 logical lines; the
	// render must not insert extra rows for the error (no caret row).
	if got := strings.Count(out, "\n") + 1; got != 6 {
		t.Fatalf("expected 6 rows (one per logical line, no inserted caret row), got %d:\n%s", got, out)
	}
	if !strings.Contains(out, "▸") {
		t.Fatalf("expected red gutter marker on the error line, got:\n%s", out)
	}
}

// TestResizeReflowsEditorScrollAfterShrink covers the tea.WindowSizeMsg path
// (model.go's resize()): shrinking the editor height must reflow editorTop
// immediately, not leave the cursor's line outside the visible window
// [editorTop, editorTop+Height()) until the next keypress.
func TestResizeReflowsEditorScrollAfterShrink(t *testing.T) {
	value := strings.Repeat("line\n", 30)
	m := newPaneModel(value, 100)
	// resize() touches every section list; give it real (empty) ones instead
	// of nils so driving it through Update below doesn't panic.
	m.profilesList = uilist.New()
	m.storesList = uilist.New()
	m.tuplesList = uilist.New()
	m.changesList = uilist.New()
	m.assertionsList = uilist.New()
	m.modelsList = uilist.New()
	m.historyList = uilist.New()
	m.editorOpen = true
	m.ready = true
	m.clock = motion.NewClock()

	// A generous size first: the editor is tall enough that the whole buffer
	// fits, so editorTop stays 0.
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = nm.(Model)

	// Move the cursor to the last line directly on the editor, bypassing
	// the model's own key-driven reflow (handleKey calls reflowEditorScroll
	// after every editor keystroke) so editorTop is left stale relative to
	// the cursor once we shrink below.
	for i := 0; i < 40; i++ {
		m.editor.HandleKey(vimedit.Key{Name: "down"})
	}
	last := m.editor.Cursor().Row
	if last == 0 {
		t.Fatal("precondition: expected cursor to have moved off line 0")
	}

	// Shrink the terminal drastically: the editor height drops well below
	// the cursor's line.
	nm, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 9})
	m = nm.(Model)

	if m.editorTop > last || last >= m.editorTop+m.editorViewportRows() {
		t.Fatalf("cursor line %d not in view [%d, %d) after resize", last, m.editorTop, m.editorTop+m.editorViewportRows())
	}
}

func TestEditorBodyWrapsLongErrorWithinWidth(t *testing.T) {
	m := newPaneModel("type user\n", 60)
	m.editorErr = "invalid_authorization_model: the relation viewer in type document " +
		"references relation ownr which does not exist on any type in the model"
	w, h := m.contentSize()
	lines := strings.Split(m.editorBody(), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected the long error to wrap across multiple footer lines, got %d:\n%s",
			len(lines), strings.Join(lines, "\n"))
	}
	for i, ln := range lines {
		if lipgloss.Width(ln) > w {
			t.Fatalf("line %d exceeds content width %d (shell would truncate it): %q", i, w, ln)
		}
	}
	if len(lines) > h {
		t.Fatalf("rendered %d rows exceeds main-area height %d (would be clipped)", len(lines), h)
	}
}

func TestEditorBodyPaneShrinksForTallFooter(t *testing.T) {
	short := newPaneModel("type user\n", 60)
	shortRows := short.editorViewportRows()
	tall := newPaneModel("type user\n", 60)
	tall.editorErr = strings.Repeat("very long error message that will certainly wrap. ", 8)
	if tall.editorViewportRows() >= shortRows {
		t.Fatalf("a tall wrapped footer should reduce the editor viewport rows (short=%d tall=%d)",
			shortRows, tall.editorViewportRows())
	}
}

func TestTuplePreviewUsesTupleNotationAndConditionRows(t *testing.T) {
	m := newPaneModel("", 80)
	m.tuples = []openfga.Tuple{{Key: openfga.TupleKey{
		User: "user:anne", Relation: "viewer", Object: "document:roadmap",
		Condition: &openfga.RelationshipCondition{Name: "in_hours", Context: map[string]any{"tz": "UTC"}},
	}}}
	m.tuplesList = uilist.New()
	m.tuplesList.SetSize(40, 12)
	m.populateTuples()
	m.tuplesList.SelectIndex(0)

	card := drawnTuple(m)
	card = ansi.Strip(card)
	for _, want := range []string{"anne", "── viewer ──", "roadmap", "in_hours", `"tz":"UTC"`} {
		if !strings.Contains(card, want) {
			t.Fatalf("tuple preview missing %q, got:\n%s", want, card)
		}
	}
	if strings.Contains(card, "document:roadmap#viewer@user:anne") {
		t.Fatalf("tuple preview should draw user, relation, object, got:\n%s", card)
	}
}

func TestTuplePreviewOmitsConditionRowsWhenAbsent(t *testing.T) {
	m := newPaneModel("", 100)
	m.tuples = []openfga.Tuple{{Key: openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}}}
	m.tuplesList = uilist.New()
	m.tuplesList.SetSize(40, 12)
	m.populateTuples()
	m.tuplesList.SelectIndex(0)

	if card := drawnTuple(m); strings.Contains(card, "Condition") {
		t.Fatalf("unconditioned tuple should not render a Condition row, got:\n%s", card)
	}
}

func TestAssertionPreviewShowsContextualTuplesAndContext(t *testing.T) {
	m := newPaneModel("", 90)
	m.assertions = []openfga.Assertion{{
		TupleKey:    openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"},
		Expectation: true,
		ContextualTuples: []openfga.TupleKey{
			{User: "user:anne", Relation: "member", Object: "org:acme"},
			{User: "document:roadmap", Relation: "parent", Object: "folder:plans", Condition: &openfga.RelationshipCondition{Name: "in_hours"}},
		},
		Context: map[string]any{"hour": float64(9)},
	}}
	m.assertionsList = uilist.New()
	m.assertionsList.SetSize(40, 12)
	m.populateAssertions()
	m.assertionsList.SelectIndex(0)

	title, card := m.assertionPreview()
	if title != "Selected assertion" {
		t.Fatalf("want title Selected assertion, got %q", title)
	}
	for _, want := range []string{
		"user:anne viewer document:roadmap", // main tuple, user relation object
		"allow",                             // expectation
		"user:anne member org:acme",         // contextual tuple
		"document:roadmap parent folder:plans [in_hours]", // conditioned contextual tuple
		"Contextual Tuples",
		`"hour":9`, // context JSON
	} {
		if !strings.Contains(card, want) {
			t.Fatalf("assertion preview missing %q, got:\n%s", want, card)
		}
	}
}

// TestSidebarNavAdvertisesDigits checks the labels exist and are unique, so a
// tab cannot silently ship without one or share another's digit. What the
// label *means* is asserted by TestSidebarNavDigitsMatchTheirBinding.
func TestSidebarNavAdvertisesDigits(t *testing.T) {
	m := newTestModel().(Model)
	items := m.sidebarNav()
	if len(items) != len(sectionNames) {
		t.Fatalf("got %d nav items, want %d", len(items), len(sectionNames))
	}
	seen := map[string]int{}
	for i, it := range items {
		if it.Key == "" {
			t.Fatalf("nav item %d (%s) advertises no digit", i, sectionNames[i])
		}
		if prev, dup := seen[it.Key]; dup {
			t.Fatalf("nav items %d and %d both advertise %q", prev, i, it.Key)
		}
		seen[it.Key] = i
	}
}

// TestSidebarNavDigitsMatchTheirBinding is the claim the digit labels rest on:
// the digit a tab displays is the digit that reaches it. Asserting the label
// against the expression that produced it would pass even if the key handler
// resolved digits to entirely different sections, which is the one failure
// worth catching here.
func TestSidebarNavDigitsMatchTheirBinding(t *testing.T) {
	items := newTestModel().(Model).sidebarNav()

	for i, it := range items {
		// Start somewhere else every time, so a jump that silently did nothing
		// cannot be mistaken for a jump that landed correctly.
		m := newTestModel().(Model)
		m.section = section((i + 1) % len(items))
		m.focus = shell.FocusSidebar

		var tm tea.Model = m
		tm, _ = tm.Update(key(it.Key))
		if got := tm.(Model).section; got != section(i) {
			t.Fatalf("tab %q advertises [%s], but pressing it lands on %q",
				sectionNames[i], it.Key, sectionNames[got])
		}
	}
}

// At a small terminal the help overlay is taller than the screen: it keeps its
// border inside the frame and scrolls its content with the arrow keys.
func TestHelpOverlayIsCappedAndScrolls(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	m, _ = m.Update(key("3")) // Model has the longest help
	m, _ = m.Update(key("?"))
	first := ansi.Strip(m.(Model).viewString())
	lines := strings.Split(first, "\n")
	if len(lines) != 24 {
		t.Fatalf("frame is %d rows, want 24", len(lines))
	}
	if !strings.Contains(first, "╭") || !strings.Contains(first, "╰") || !strings.Contains(first, "more") {
		t.Fatalf("help overlay should be a closed box with a scroll hint:\n%s", first)
	}
	if strings.Contains(first, "ctrl+c") {
		t.Fatalf("the last help row should start below the fold:\n%s", first)
	}
	for i := 0; i < 80; i++ {
		m, _ = m.Update(key("down"))
	}
	last := ansi.Strip(m.(Model).viewString())
	if !strings.Contains(last, "ctrl+c") || strings.Contains(last, " more") || !strings.Contains(last, "↑↓ pgup/pgdn scroll") {
		t.Fatalf("scrolling down should reach the end of the help, footer kept, no more cue:\n%s", last)
	}
	if !strings.Contains(last, "╭") || !strings.Contains(last, "╰") {
		t.Fatalf("the border moved:\n%s", last)
	}
	m, _ = m.Update(key("esc"))
	if m.(Model).helpOpen {
		t.Error("esc should still close the help")
	}
	m, _ = m.Update(key("?"))
	if got := ansi.Strip(m.(Model).viewString()); strings.Contains(got, "ctrl+c") {
		t.Errorf("reopening the help should start at the top:\n%s", got)
	}
}

// A heading counts what its section holds; Tuple Queries has nothing to count.
// None of these has a tree or a diagram, so no position is claimed.
func TestEverySectionHasHeadingAndStatusCounters(t *testing.T) {
	m := newTestModel().(Model)
	m.recorder = apilog.NewRecorder(10)
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://x/stores", Status: 200})
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://x/models", Status: 200})
	m.wb.files = []*modeltest.TestFile{{Path: "a.test.yaml", Tests: []modeltest.Test{{Name: "t1"}, {Name: "t2"}, {Name: "t3"}}}}
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:a", "r", "doc:b"}}}
	for _, c := range []struct {
		sec     section
		heading string
	}{
		{secTestResults, "1 file · 3 tests"},
		{secQuery, ""},
		{secAPILogs, "2"},
		{secAssertions, "1"},
	} {
		m.section = c.sec
		if got := m.sectionStatus(); got != c.heading {
			t.Errorf("%s heading counter = %q, want %q", sectionNames[c.sec], got, c.heading)
		}
		if got := m.positionText(); got != "" {
			t.Errorf("%s position = %q, want none", sectionNames[c.sec], got)
		}
	}
}

// The count is how much the section holds, and how much of it a filter leaves.
func TestSectionStatusCounts(t *testing.T) {
	m := sectionOf(twoRowsEach(t, 150), secTuples)
	assert.Equal(t, "2", m.sectionStatus())
	m.tuplesList.Model.SetFilterText("bob")
	m.tuplesList.Model.SetFilterState(bubbleslist.FilterApplied)
	assert.Equal(t, "1 of 2", m.sectionStatus())

	m.section = secModel
	assert.Equal(t, "2 types · 2 relations", m.sectionStatus())

	m.section = secTestResults
	wbSeedDocuments(&m)
	assert.Equal(t, plural(len(m.wb.files), "file")+" · "+plural(m.testCount(), "test"), m.sectionStatus())
	assert.Regexp(t, `^\d+ files? · \d+ tests?$`, m.sectionStatus())
}

// The footer's actions name the keys of the mode that has the keyboard, the same keys
// the status line lists: the form's while a query is being edited, the
// optimizer's and the DSL editor's own rather than the Model graph's.
func TestFooterActionsFollowTheModeThatHasTheKeyboard(t *testing.T) {
	m := newTestModel().(Model)
	m.storeID = "s1"
	m.section = secQuery
	m.focus = shell.FocusPanel
	if !strings.Contains(ansi.Strip(footerText(m)), "↵ edit") {
		t.Fatalf("idle query footer = %q", ansi.Strip(footerText(m)))
	}
	m.editing = true
	if m.focus != shell.FocusPanel {
		t.Errorf("a focused query form means the panel has focus, got %v", m.focus)
	}
	tb := ansi.Strip(footerText(m))
	for _, want := range []string{"field", "↵ next"} {
		if !strings.Contains(tb, want) {
			t.Errorf("editing footer %q lacks %q", tb, want)
		}
	}
	if strings.Contains(tb, "i edit") {
		t.Errorf("editing footer still shows the idle keys: %q", tb)
	}
	m.editing = false
	m.section = secModel
	m.opt.view, m.opt.keys = optReview, make([]optimize.FindingKey, 1)
	if tb := ansi.Strip(footerText(m)); !strings.Contains(tb, "accept") || strings.Contains(tb, "weighted") {
		t.Errorf("optimizer footer = %q", tb)
	}
	m.opt.view = optNone
	m.editorOpen = true
	if tb := ansi.Strip(footerText(m)); !strings.Contains(tb, "apply") || strings.Contains(tb, "weighted") {
		t.Errorf("DSL editor footer = %q", tb)
	}
}

// Clicking a footer action fires its key: "a add" on Tuples opens the tuple form.
func TestClickingAFooterActionFiresItsKey(t *testing.T) {
	m := newTestModel().(Model)
	m.storeID = "s1"
	m.section = secTuples
	m.focus = shell.FocusPanel
	m.width, m.height = 140, 40
	m.resize()
	frame := strings.Split(ansi.Strip(m.viewString()), "\n")
	row := len(frame) - 1
	col := lipgloss.Width(frame[row][:strings.Index(frame[row], "/ filter")])
	if m.filterTyping() {
		t.Fatal("already typing a filter")
	}
	next, _ := m.Update(tea.MouseClickMsg{X: col + 1, Y: row, Button: tea.MouseLeft})
	if !next.(Model).filterTyping() {
		t.Errorf("clicking \"/ filter\" in the footer opened no filter")
	}
}

func footerText(m Model) string {
	acts, _ := m.footerActions()
	parts := make([]string, len(acts))
	for i, a := range acts {
		parts[i] = a.Key + " " + a.Label
	}
	return strings.Join(parts, "  ")
}

// There is one hint bar: the footer carries the section's actions and the
// exit/help tail, and no frame has a second hint row under the top rule.
func TestFooterCarriesTheSectionActionsAndNoToolbarRow(t *testing.T) {
	m := newTestModel().(Model)
	m.storeID = "s1"
	m.section = secTuples
	m.focus = shell.FocusPanel
	m.width, m.height = 140, 40
	frame := strings.Split(ansi.Strip(m.viewString()), "\n")
	foot := frame[len(frame)-1]
	for _, want := range []string{"a add", "d delete", "/ filter", "? help"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer %q lacks %q", foot, want)
		}
	}
	for y := 0; y < 3; y++ {
		if strings.Contains(frame[y], "d delete") {
			t.Errorf("row %d still carries a hint row: %q", y, frame[y])
		}
	}
	if !strings.Contains(frame[2], "Tuples") {
		t.Errorf("the heading must follow the rule: %q", frame[2])
	}
}

// The optimizer's heading names where you are, like the DSL editor's does.
func TestOptimizerHasABreadcrumb(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secModel
	m.opt.view = optReview
	if got := m.mainTitle(); got != "Model ▸ Optimize" {
		t.Errorf("title = %q", got)
	}
}

// With glyphs off the nav is plain words: no row is left carrying a bare ✓.
func TestIconsOffNoCheckmark(t *testing.T) {
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
	m := newTestModel().(Model)
	for _, it := range m.sidebarNav() {
		if strings.Contains(it.Icon+it.Label, "✓") {
			t.Errorf("nav item %q carries a checkmark: icon %q", it.Label, it.Icon)
		}
	}
}

func TestTopBarElidesModelID(t *testing.T) {
	const id = "01HZXABCDEFGHJKMNPQRSTVWXY" // 26 characters
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: id, graph: sampleGraph()})
	mm := m.(Model)
	want := midElide(id)
	if got := mm.topBar().Model; got != want {
		t.Fatalf("top bar model text = %q, want %q", got, want)
	}
	top := strings.SplitN(mm.viewString(), "\n", 2)[0]
	if !strings.Contains(ansi.Strip(top), want) || strings.Contains(ansi.Strip(top), id) {
		t.Fatalf("top bar should show the elided id %q: %q", want, ansi.Strip(top))
	}
	probe := lipgloss.NewStyle().Foreground(style.Orange).Render("x")
	orange := probe[:strings.Index(probe, "x")]
	if !strings.Contains(top, orange) {
		t.Errorf("model id should stay orange: %q", top)
	}
}

func TestModelFooterLabels(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("tab")) // edges act on a selected card
	foot := footerText(m.(Model))
	for _, want := range []string{"tab next type", "v cost view"} {
		if !strings.Contains(foot, want) {
			t.Errorf("model footer missing %q: %q", want, foot)
		}
	}
	if !inHelp(m.(Model), "a") {
		t.Error("? should name the edges of the selected card")
	}
}

// boxMargins returns the blank columns left and right of the rounded box in a
// frame, from its top border row.
func boxMargins(t *testing.T, view string) (int, int) {
	t.Helper()
	for _, ln := range strings.Split(ansi.Strip(view), "\n") {
		if l := strings.Index(ln, "╭"); l >= 0 {
			rs := []rune(ln)
			lc := len([]rune(ln[:l]))
			rc := -1
			for i, r := range rs {
				if r == '╮' {
					rc = i
				}
			}
			if rc < 0 {
				continue
			}
			return lc, len(rs) - 1 - rc
		}
	}
	t.Fatalf("no box in view:\n%s", ansi.Strip(view))
	return 0, 0
}

func TestOverlaysCentredInWindow(t *testing.T) {
	open := map[string]func(Model) Model{
		"help": func(m Model) Model {
			nm, _ := m.Update(key("?"))
			return nm.(Model)
		},
		"dialog": func(m Model) Model {
			nm, _ := m.Update(key("a")) // add profile form
			return nm.(Model)
		},
	}
	for name, fn := range open {
		m := newTestModel().(Model)
		nm, _ := m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
		m = fn(nm.(Model))
		l, r := boxMargins(t, m.viewString())
		if d := l - r; d < -1 || d > 1 {
			t.Errorf("%s: margins %d/%d differ by more than 1", name, l, r)
		}
	}
}

func TestGlyphsOffNoGlyphs(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	// Box drawing, block elements, dashes and the arrows and enter mark the off
	// mode keeps on purpose: they are structure, not glyphs.
	kept := func(r rune) bool {
		return (r >= 0x2500 && r <= 0x259F) || r == '·' || r == '…' || r == '—' || r == '–'
	}
	check := func(name, view string) {
		t.Helper()
		seen := map[rune]bool{}
		for _, r := range view {
			if r > 0x2000 && !kept(r) && !seen[r] {
				seen[r] = true
				t.Errorf("%s: glyphs off, but %q (U+%04X) remains", name, r, r)
			}
		}
	}
	m := newTestModel().(Model)
	m.assertions = append(m.assertions, m.assertions[0])
	m.assertResults = []assertResult{
		{ran: true, expected: true, got: true, pass: true},
		{ran: true, expected: false, got: true, pass: false},
	}
	m.populateAssertions()
	m.history = []histEntry{
		{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, ok: true},
		{mode: "check", vals: [3]string{"user:bob", "viewer", "document:roadmap"}, ok: false},
		{mode: "list-objects", vals: [3]string{"user:anne", "viewer", "document"}},
	}
	m.result = queryResultMsg{badge: true, ok: true, mode: "check", vals: m.history[0].vals}
	m.hasResult = true
	m.toasts.Push(toast.Success, "saved")
	m.toasts.Push(toast.Error, "failed")
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		sm, _ := tm.Update(key(k))
		view := ansi.Strip(sm.(Model).viewString())
		if sm.(Model).section == secModel {
			// The Model section draws the authorization graph: its weight dots,
			// inherited marker and port arrows are diagram notation, not UI
			// glyphs, and the same drawing is used outside the TUI.
			view = strings.NewReplacer("◦", "", "◉", "", "●", "", "∞", "", "⇡", "", "▸", "", "←", "", "→", "", "▶", "").Replace(view)
		}
		check("section "+k, view)
		if sm.(Model).section == secAssertions && (!strings.Contains(view, "x failed") || !strings.Contains(view, "+ passed")) {
			t.Errorf("assertions should show the ASCII fail mark:\n%s", view)
		}
		// Assertions: select a row so the detail pane renders its Result row.
		if sm.(Model).section == secAssertions {
			dm, _ := sm.Update(key("tab"))
			check("assertions detail", ansi.Strip(dm.(Model).viewString()))
		}
	}

	// With results present: passing and failing badges, tree and detail.
	rm := seedTreeModel(t)
	wm, _ := rm.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	rm = wm.(Model)
	check("tests with results", ansi.Strip(rm.viewString()))
	for range 2 { // onto the failing test
		wm, _ = rm.Update(key("down"))
		rm = wm.(Model)
	}
	check("failing test selected", ansi.Strip(rm.viewString()))

	// Overlays and transient states: busy marker and spinner, palette, help,
	// the optimizer, the history picker, and every section's footer.
	om := newTestModel().(Model)
	om.history = m.history
	om.loading = true
	var ot tea.Model = om
	ot, _ = ot.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	check("loading", ansi.Strip(ot.(Model).viewString()))
	om = ot.(Model)
	om.loading = false
	for name, mut := range map[string]func(*Model){
		"palette":      func(x *Model) { x.openPalette() },
		"help":         func(x *Model) { x.helpOpen = true },
		"optimizer":    func(x *Model) { x.opt.view = optBench; x.opt.safeN = 2; x.opt.profile = &bench.Result{} },
		"optimizer-ok": func(x *Model) { x.opt.view = optReview },
	} {
		x := om
		mut(&x)
		check(name, ansi.Strip(x.viewString()))
	}
	lm := om
	lm.recorder = apilog.NewRecorder(apiLogHistory)
	lm.recorder.Add(sampleEntry())
	lt, _ := tea.Model(lm).Update(key("9"))
	check("api logs with an entry", ansi.Strip(lt.(Model).viewString()))
	for _, sec := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		sm, _ := ot.Update(key(sec))
		for _, k := range []string{"tab", "?", "esc", "H"} {
			sm2, _ := sm.Update(key(k))
			if sm2.(Model).section == secModel {
				continue
			}
			check("section "+sec+" after "+k, ansi.Strip(sm2.(Model).viewString()))
		}
		for _, k := range []string{"ctrl+k", "?"} {
			sm2, _ := sm.Update(key(k))
			v := ansi.Strip(sm2.(Model).viewString())
			if sm2.(Model).section == secModel {
				v = strings.NewReplacer("◦", "", "◉", "", "●", "", "∞", "", "⇡", "", "▸", "", "←", "", "→", "", "▶", "").Replace(v)
			}
			check("section "+sec+" "+k, v)
		}
	}
}

func TestSidebarNoIconGapWhenGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	m := newTestModel().(Model)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	view := ansi.Strip(nm.(Model).viewString())
	for _, want := range []string{" 2  Stores", " 3  Model", " 8  Tests", " 9  API Logs"} {
		if !strings.Contains(view, want) {
			t.Errorf("sidebar should put the label right after the key column, missing %q:\n%s", want, view)
		}
	}
}

func TestCostViewNaming(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("v"))
	view := ansi.Strip(m.(Model).viewString())
	if !strings.Contains(view, "cost view") || strings.Contains(view, "weighted graph") {
		t.Errorf("cost screen should be called cost view, never weighted graph:\n%s", view)
	}
}

// The footer names one way to close the tree; w works too, and ? and the
// palette have it.
func TestResolutionFooterNamesTheCloseKeys(t *testing.T) {
	q := newTestModel().(Model)
	q.section, q.focus, q.showRes = secQuery, shell.FocusPanel, true
	footer := strings.Join(q.statusKeys(), " | ")
	assert.Contains(t, footer, "esc close")
	assert.NotContains(t, footer, "w close")
	assert.True(t, inHelp(q, "w"))
	_, ok := paletteRow(q, "Close the tree")
	assert.True(t, ok)
	assert.False(t, press(t, q, "w").showRes)
}

func TestSectionSubtitleShownOnWideTitleRow(t *testing.T) {
	m := newTestModel()
	// At 150 a section with a side panel has its title over the list alone, where
	// the subtitle is the first thing to go; Model's buttons need more room.
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	nm, _ = nm.Update(key("3"))
	// A loaded model's count takes the subtitle's place.
	if v := ansi.Strip(nm.(Model).viewString()); !strings.Contains(v, "Model  2 types · 2 relations") || strings.Contains(v, sectionSubtitles[secModel]) {
		t.Errorf("Model should be headed by its count at 200:\n%s", v)
	}
	bare := nm.(Model)
	bare.graph.Types = nil
	if v := ansi.Strip(bare.viewString()); !strings.Contains(v, "Model  "+sectionSubtitles[secModel]) {
		t.Errorf("Model subtitle missing with nothing to count:\n%s", v)
	}
	nm, _ = nm.Update(key("6"))
	if v := ansi.Strip(nm.(Model).viewString()); !strings.Contains(v, "Tuple Queries  ask who can access what") {
		t.Errorf("Tuple Queries subtitle missing at 200:\n%s", v)
	}
	nm, _ = nm.Update(tea.WindowSizeMsg{Width: 250, Height: 40})
	nm, _ = nm.Update(key("2"))
	if v := ansi.Strip(nm.(Model).viewString()); !strings.Contains(v, "Stores  2  isolated sets of models and tuples") {
		t.Errorf("Stores subtitle missing:\n%s", v)
	}
	if got := sectionSubtitles[secQuery]; got != "ask who can access what" {
		t.Errorf("Tuple Queries subtitle = %q, want the plain-language line, not the mode strip's words", got)
	}
	nm, _ = nm.Update(key("6"))
	if v := ansi.Strip(nm.(Model).viewString()); !strings.Contains(v, "Tuple Queries  ask who can access what") {
		t.Errorf("Tuple Queries subtitle missing:\n%s", v)
	}
	nm, _ = nm.Update(key("1")) // has no count, so nothing stands between the two
	if v := ansi.Strip(nm.(Model).viewString()); !strings.Contains(v, "Profiles  servers and their credentials") {
		t.Errorf("Profiles subtitle missing or set apart by a gap:\n%s", v)
	}
	if len(sectionSubtitles) != len(sectionNames) {
		t.Fatalf("%d subtitles for %d sections", len(sectionSubtitles), len(sectionNames))
	}
}

var tuplesHelpRow = regexp.MustCompile(`│\s+(?:up/down|/|f)\s{2,}(move|filter the loaded rows|server filter)\s*│`)

const foldedChromeRunes = "↑↓←→↵⏎●▸▾▏›"

// Glyphs off folds the dialog's chrome, never the store name the user sees in
// it: the name is server data.
func TestDeleteConfirmKeepsDataGlyphsWithGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	m := newTestModel().(Model)
	m.confirm = &confirmAction{action: "Delete store", subject: "a→b · c", require: "a→b · c", run: func(*Model) tea.Cmd { return nil }}
	got := ansi.Strip(m.viewString())
	if !strings.Contains(got, "a→b · c") {
		t.Errorf("the store name was rewritten:\n%s", got)
	}
}

// With glyphs off the help overlay is laid out on the folded key names, so
// every description in a block starts in the same column and no line outgrows
// the terminal.
func TestHelpOverlayAlignedWithGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = m.Update(key("4"))
	mm := m.(Model)
	mm.helpOpen = true
	lines := strings.Split(ansi.Strip(mm.viewString()), "\n")
	col := -1
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 120 {
			t.Errorf("line %d wide, terminal is 120: %q", w, l)
		}
		if sm := tuplesHelpRow.FindStringSubmatchIndex(l); sm != nil {
			if c := lipgloss.Width(l[:sm[2]]); col < 0 {
				col = c
			} else if c != col {
				t.Errorf("description starts at column %d, want %d: %q", c, col, l)
			}
		}
	}
	if col < 0 {
		t.Fatal("no help rows found")
	}
	for _, l := range lines {
		if i := strings.IndexAny(l, foldedChromeRunes); i >= 0 {
			t.Errorf("help overlay keeps chrome glyph %q: %q", l[i:i+3], l)
		}
	}
}
