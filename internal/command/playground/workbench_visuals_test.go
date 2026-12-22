package playground

import (
	"errors"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func TestPassMeterColours(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Default())

	got := passMeter(2, 2, 4, 60)
	if !strings.Contains(stripANSIView(got), "2/4 passed") || !strings.HasPrefix(got, strings.TrimSuffix(viz.Fg(style.Green, "━"), "━\x1b[m")) {
		t.Errorf("all shown passed: want a green 2/4, got %q", got)
	}
	if !strings.Contains(got, viz.Bold(style.Green, "2/4")) {
		t.Errorf("tally not green: %q", got)
	}
	if got := passMeter(1, 2, 4, 60); !strings.Contains(got, viz.Bold(style.Red, "1/4")) {
		t.Errorf("a shown failure turns it red: %q", got)
	}
	// Half of the four pass so far, so half the meter is filled.
	w := len([]rune(stripANSIView(passMeter(2, 2, 4, 30)))) - len("  2/4 passed")
	if want := viz.Meter(0.5, w, style.Green); !strings.HasPrefix(passMeter(2, 2, 4, 30), want) {
		t.Errorf("meter should fill to pass/total")
	}
	for w := range 40 {
		if got := lipgloss.Width(passMeter(3, 4, 5, w)); got > w {
			t.Errorf("w=%d: width %d", w, got)
		}
	}
}

// tick moves the clock's time on and delivers its frame.
type tick func(time.Duration, Model) Model

// revealModel is a Tests screen that has just received a run of one pass and
// one failure, on a clock the test moves.
func revealModel(t *testing.T) (Model, tick) {
	t.Helper()
	m := seedTreeModel(t)
	m.wb.results = nil
	now := time.Unix(1000, 0)
	m.clock.SetNow(func() time.Time { return now })
	m, cmd := send(t, m, testsRanMsg{gen: m.wb.runGen, results: &modeltest.Results{Tests: []modeltest.TestResult{
		{Name: "documents/owner-is-viewer", Passed: true},
		{Name: "documents/stranger-denied", Passed: false},
	}}})
	frames := frameMsgs(cmd)
	return m, func(d time.Duration, m Model) Model {
		now = now.Add(d)
		if len(frames) > 0 { // none with motion off
			m, _ = send(t, m, frames[0])
		}
		return m
	}
}

// screen is the tree plus the selected node's detail pane, without colour.
func screen(m Model) string {
	lines, _, _ := m.wbTreeRowNodes()
	_, card := m.wbDetail()
	return stripANSIView(strings.Join(lines, "\n") + "\n---\n" + card)
}

func TestResultsAppearOneAfterAnother(t *testing.T) {
	defer motion.Enable(motion.Enable(true))
	m, after := revealModel(t)
	m.wb.treeSel = 2 // the failing test

	wantAll := func(when string, got string, want, not []string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(got, s) {
				t.Errorf("%s: missing %q:\n%s", when, s, got)
			}
		}
		for _, s := range not {
			if strings.Contains(got, s) {
				t.Errorf("%s: gives away %q:\n%s", when, s, got)
			}
		}
	}
	pass, fail := testPassMark()+" owner", testFailMark()+" stranger"

	wantAll("start", screen(m), []string{"0/2 passed", "documents.test.yaml  …", "· owner-is-viewer"},
		[]string{pass, fail, testFailMark(), "1/2"})
	if m.wbVisibleNodes()[m.wb.treeSel].kind != wbNodeTest {
		t.Error("hidden rows stay selectable")
	}
	_, sel, _ := m.wbTreeRowNodes()
	lines, _, _ := m.wbTreeRowNodes()
	if !strings.Contains(lines[sel], "┃") {
		t.Errorf("a selected hidden row keeps the cursor: %q", lines[sel])
	}

	m = after(testReveal, m)
	wantAll("half", screen(m), []string{"1/2 passed", "documents.test.yaml  1/2", pass, "· stranger-denied"},
		[]string{fail, testFailMark()})
	lines, _, _ = m.wbTreeRowNodes()
	if !strings.Contains(lines[3], style.Success.Render("1/2")) {
		t.Errorf("half: no shown failure, so the file is green: %q", lines[3])
	}
	m.wb.treeSel = 0
	wantAll("half, file detail", screen(m), []string{"---\n1/2 passed"}, nil)
	if _, card := m.wbDetail(); card != style.Success.Render("1/2 passed") {
		t.Errorf("half: the file detail is green: %q", card)
	}
	m.wb.collapsed = map[string]bool{m.wb.files[0].Path: true}
	wantAll("half, collapsed", screen(m), []string{"documents.test.yaml  1/2"}, nil)
	m.wb.collapsed = nil

	m = after(testReveal, m)
	wantAll("end", screen(m), []string{"1/2 passed", "documents.test.yaml  1/2", pass, fail}, []string{"· stranger"})
	if _, card := m.wbDetail(); card != style.Failure.Render("1/2 passed") {
		t.Errorf("end: a failed file is red: %q", card)
	}
}

// Time passes while a frame is drawn; the summary, the file and the rows must
// still agree on how many results are shown.
func TestOneFrameAgreesOnWhatIsShown(t *testing.T) {
	defer motion.Enable(motion.Enable(true))
	m := seedTreeModel(t)
	now := time.Unix(1000, 0)
	m.clock.SetNow(func() time.Time { return now })
	results := &modeltest.Results{}
	for i := range 8 {
		results.Tests = append(results.Tests, modeltest.TestResult{Name: "documents/t" + itoa(i), Passed: true})
	}
	m, cmd := send(t, m, testsRanMsg{gen: m.wb.runGen, results: results})
	frames := frameMsgs(cmd)
	if len(frames) != 1 {
		t.Fatalf("frames: %d", len(frames))
	}
	now = now.Add(testReveal)
	m.clock.SetNow(func() time.Time { now = now.Add(testReveal); return now })
	m, _ = send(t, m, frames[0])
	m.wb.treeSel = 0 // the file, for its detail pane

	got := screen(m)
	shown := strings.Count(got, testPassMark()+" t")
	if shown == 0 || shown == 8 {
		t.Fatalf("want a frame part way through, %d shown:\n%s", shown, got)
	}
	tally := itoa(shown) + "/8"
	for _, want := range []string{tally + " passed\n", "documents.test.yaml  " + tally, "---\n" + tally + " passed"} {
		if !strings.Contains(got, want) {
			t.Errorf("%d rows shown, missing %q:\n%s", shown, want, got)
		}
	}
}

// Turning motion off during a reveal shows everything at once.
func TestMotionOffEndsTheReveal(t *testing.T) {
	defer motion.Enable(motion.Enable(true))
	m, _ := revealModel(t)
	motion.Enable(false)
	if got := screen(m); !strings.Contains(got, "1/2 passed") || !strings.Contains(got, testFailMark()+" stranger") {
		t.Errorf("want the final state:\n%s", got)
	}
}

func TestResultsAppearAtOnceWithMotionOff(t *testing.T) {
	defer motion.Enable(motion.Enable(false))
	m, _ := revealModel(t)
	if got := screen(m); !strings.Contains(got, "1/2 passed") || !strings.Contains(got, testFailMark()+" stranger") {
		t.Errorf("want the final state:\n%s", got)
	}
}

func TestRunFailureStopsTheReveal(t *testing.T) {
	defer motion.Enable(motion.Enable(true))
	for name, stop := range map[string]func(Model) Model{
		"failed run": func(m Model) Model {
			m, _ = send(t, m, testsRanMsg{gen: m.wb.runGen, err: errors.New("boom")})
			return m
		},
		"workspace switch": func(m Model) Model {
			m.sandboxWorkspaces = map[string]*modeltest.Workspace{}
			m.applySandboxWorkspace()
			return m
		},
	} {
		m, _ := revealModel(t)
		if m = stop(m); m.clock.Linear("tests") != 1 {
			t.Errorf("%s: the reveal is still running", name)
		}
	}
}

func coverageFixture() *modeltest.Coverage {
	return &modeltest.Coverage{
		Covered: 3, Total: 6, Percent: 50,
		Types: []modeltest.TypeCov{
			{Type: "document", Covered: 2, Total: 2, Relations: []modeltest.RelCov{{Relation: "viewer", Covered: 2, Total: 2}}},
			{Type: "folder", Covered: 1, Total: 2, Relations: []modeltest.RelCov{{Relation: "a_long_relation_name", Covered: 1, Total: 2, Missed: []string{"direct"}}}},
			{Type: "group", Covered: 0, Total: 2, Relations: []modeltest.RelCov{{Relation: "member", Covered: 0, Total: 2}}},
			{Type: "user"},
		},
	}
}

func TestCoverageMeters(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Default())
	got := renderWorkbenchCoverage(coverageFixture(), 100)
	lines := strings.Split(got, "\n")
	row := func(prefix string) string {
		for _, l := range lines {
			if strings.HasPrefix(stripANSIView(l), prefix) {
				return l
			}
		}
		t.Fatalf("no row %q:\n%s", prefix, stripANSIView(got))
		return ""
	}
	meter := func(c int, frac float64) string {
		w := strings.Count(stripANSIView(row("total")), "━")
		return viz.Meter(frac, w, []color.Color{style.Green, style.Amber, style.Red, style.Subtle}[c])
	}
	for _, tc := range []struct {
		prefix string
		colour int
		frac   float64
		tally  string
	}{
		{"document ", 0, 1, "2/2"},
		{"folder ", 1, 0.5, "1/2"},
		{"group ", 2, 0, "0/2"},
		{"user ", 3, 0, "0/0"},
		{"total ", 1, 0.5, "3/6"},
	} {
		r := row(tc.prefix)
		if !strings.Contains(r, meter(tc.colour, tc.frac)) || !strings.Contains(stripANSIView(r), tc.tally) {
			t.Errorf("%q: want meter and %s: %q", tc.prefix, tc.tally, r)
		}
	}
	// The relation column is aligned, and coloured by how much is covered.
	col := -1
	for prefix, st := range map[string]string{
		"  document.viewer":             style.Success.Render("2/2"),
		"  folder.a_long_relation_name": style.Warn.Render("1/2"),
		"  group.member":                style.Failure.Render("0/2"),
	} {
		r := row(prefix)
		if !strings.Contains(r, st) {
			t.Errorf("%q: want %q in %q", prefix, st, r)
		}
		at := strings.Index(stripANSIView(r), "/")
		if col >= 0 && at != col {
			t.Errorf("relation column not aligned:\n%s", stripANSIView(got))
		}
		col = at
	}
}

func TestTestsVisualsFitThePane(t *testing.T) {
	defer motion.Enable(motion.Enable(true))
	cov := coverageFixture()
	for _, w := range []int{20, 40, 60, 80, 200} {
		for _, l := range strings.Split(renderWorkbenchCoverage(cov, w), "\n") {
			if got := lipgloss.Width(l); got > w {
				t.Errorf("coverage w=%d: %d %q", w, got, stripANSIView(l))
			}
		}
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}, {220, 60}} {
		m, after := revealModel(t)
		m, _ = send(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.wb.verbose = true
		for range 3 {
			for sel := range m.wbVisibleNodes() {
				m.wb.treeSel = sel
				w, h := m.contentSize()
				body := m.wbTreeBody(w, h)
				if lipgloss.Width(body) > w || lipgloss.Height(body) > h {
					t.Errorf("%v sel=%d: %dx%d in %dx%d", size, sel, lipgloss.Width(body), lipgloss.Height(body), w, h)
				}
			}
			m = after(testReveal, m)
		}
	}
}
