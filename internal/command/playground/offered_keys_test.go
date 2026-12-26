package playground

import (
	"slices"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sectionWith is the walk's playground on sec, with the keys in it.
func sectionWith(t *testing.T, sec section, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	nm, _ := walkData(t, w, h).pressSection(sec)
	m := sized(t, nm.(Model), w, h)
	m.focus = shell.FocusPanel
	return m
}

func spell(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = press(t, m, string(r))
	}
	return m
}

// A delete confirmed while a write is on its way is not done, so its question
// stays and a toast says why.
func TestDeleteDuringAWriteKeepsItsQuestion(t *testing.T) {
	for name, tc := range map[string]struct {
		sec     section
		confirm func(t *testing.T, m Model) Model
		typed   string
		want    string
	}{
		"assertion": {
			sec:     secAssertions,
			confirm: func(t *testing.T, m Model) Model { return press(t, m, "y") },
			want:    "An assertion is still being saved. Wait for it to finish.",
		},
		"store": {
			sec:     secStores,
			confirm: func(t *testing.T, m Model) Model { return press(t, spell(t, m, "store-1"), "enter") },
			typed:   "store-1",
			want:    "A store is still being deleted. Wait for it to finish.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := sectionWith(t, tc.sec, 150, 42)
			m = tc.confirm(t, press(t, m, "d"))
			require.Nil(t, m.confirm, "the first delete goes")
			m = tc.confirm(t, press(t, m, "d"))
			require.NotNil(t, m.confirm)
			assert.Equal(t, tc.typed, m.confirm.input)
			assert.Contains(t, toastWords(m), tc.want)
		})
	}
}

// A form that cannot open during a write says why.
func TestFormDuringAWriteSaysWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		sec  section
		key  string
		busy func(m *Model)
		want string
	}{
		"new store":      {secStores, "a", func(m *Model) { m.storeCreating = true }, "A store is still being created. Wait for it to finish."},
		"new tuple":      {secTuples, "a", func(m *Model) { m.tupleMutating = true }, "A tuple change is still being sent. Wait for it to finish."},
		"new assertion":  {secAssertions, "a", func(m *Model) { m.assertionsWriting = true }, "An assertion is still being saved. Wait for it to finish."},
		"edit assertion": {secAssertions, "e", func(m *Model) { m.assertionsWriting = true }, "An assertion is still being saved. Wait for it to finish."},
	} {
		t.Run(name, func(t *testing.T) {
			m := sectionWith(t, tc.sec, 150, 42)
			tc.busy(&m)
			m = press(t, m, tc.key)
			assert.Nil(t, m.form)
			assert.Contains(t, toastWords(m), tc.want)
		})
	}
}

func coverageShowing(t *testing.T, w, h int) Model {
	t.Helper()
	m := sectionWith(t, secTestResults, w, h)
	m.wb.results = failingTestResults()
	m.wb.coverage, m.wb.showCoverage = manyRelationCoverage(3), true
	return m
}

// The coverage is over the tree: no key acts on the file that is not seen.
func TestCoverageTakesNoTreeKeys(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := coverageShowing(t, size[0], size[1])
		for _, a := range m.actions() {
			assert.NotContains(t, []string{"enter", "T", "e", "d"}, a.key, "%v: offered %q", size, a.label)
			if a.key == "v" {
				assert.Equal(t, "show panel", a.label, "%v", size)
			}
		}
		for _, k := range []string{"enter", "space", "T", "e", "d"} {
			nm, cmd := m.Update(key(k))
			got := nm.(Model)
			assert.Nil(t, cmd, "%v %s", size, k)
			assert.Nil(t, got.confirm, "%v %s", size, k)
			assert.False(t, got.wb.running, "%v %s", size, k)
			assert.Empty(t, got.wb.collapsed, "%v %s", size, k)
		}
	}
}

// "v" leaves the coverage for the panel, whatever the panel was set to.
func TestPanelKeyLeavesCoverage(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for _, verbose := range []bool{false, true} {
			m := coverageShowing(t, size[0], size[1])
			m.wb.verbose = verbose
			m = press(t, m, "v")
			assert.False(t, m.wb.showCoverage, "%v %v", size, verbose)
			assert.True(t, m.panelShown(), "%v %v", size, verbose)
			assert.Contains(t, ansi.Strip(m.toasts.View()), "Side panel shown", "%v %v", size, verbose)
		}
	}
}

// A run that brings no coverage closes the coverage instead of leaving its
// heading over the tree.
func TestARunWithoutCoverageClosesIt(t *testing.T) {
	m := coverageShowing(t, 150, 42)
	m.wb.running = true
	m = feed(t, m, testsRanMsg{gen: m.wb.runGen, results: &modeltest.Results{Tests: failingTestResults()}})
	assert.False(t, m.wb.showCoverage)
}

func labels(m Model) []string {
	var out []string
	for _, a := range m.actions() {
		out = append(out, a.label)
	}
	return out
}

// "space" is offered only on a row that can be accepted.
func TestAcceptOnlyOnARewrite(t *testing.T) {
	m := sectionWith(t, secModel, 150, 42)
	m.opt.view = optReview
	m.opt.report = &optimize.Report{}
	m.opt.rows = []optimize.Finding{{ID: "S1"}}
	m.opt.keys = optimize.Keys(m.opt.rows)
	m.opt.advice = []optimize.Finding{{ID: "T1"}}
	for cursor, want := range []bool{true, false} {
		m.opt.cursor = cursor
		assert.Equal(t, want, slices.Contains(labels(m), "accept"), "row %d", cursor)
	}
}

// A type with no relations has nothing to expand.
func TestExpandOnlyWithRelations(t *testing.T) {
	m := sectionWith(t, secModel, 150, 42)
	for typ, want := range map[string]bool{"user": false, "doc": true} {
		m.graphSel = typ
		assert.Equal(t, want, slices.Contains(labels(m), "expand") || slices.Contains(labels(m), "collapse"), typ)
	}
}

// From the sidebar "esc" does not leave a run, so it is not named there.
func TestRunningTestsNameEscOnlyInThePanel(t *testing.T) {
	m := sectionWith(t, secTestResults, 150, 42)
	m.wb.running = true
	for focus, want := range map[shell.Focus]bool{shell.FocusPanel: true, shell.FocusSidebar: false} {
		m.focus = focus
		assert.Equal(t, want, slices.Contains(m.statusKeys(), "esc back"), "focus %v", focus)
	}
}

// The sentence for an empty answer keeps its colour on every row.
func TestEmptyAnswerKeepsItsColourWhenWrapped(t *testing.T) {
	got := listAnswer(queryResultMsg{mode: "list-objects", vals: [3]string{"user:" + strings.Repeat("a", 30), "viewer", "document"}}, 20, 0, false)
	rows := strings.Split(got, "\n")[2:]
	require.Greater(t, len(rows), 2)
	for _, row := range rows {
		assert.True(t, strings.HasPrefix(row, "\x1b["), "%q", row)
		assert.LessOrEqual(t, lipgloss.Width(row), 20)
	}
}

// toastWords is what the toasts say, joined where a chip has wrapped it.
func toastWords(m Model) string {
	return spaced(strings.ReplaceAll(ansi.Strip(m.toasts.View()), "▎", ""))
}
