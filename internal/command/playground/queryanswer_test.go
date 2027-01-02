package playground

import (
	"errors"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

var (
	longPath = nodes(at("user:diane"), at("team:openfga/backend", "member"), at("team:openfga/core", "member"),
		at("repo:openfga/openfga", "admin"))
	longQuestion = [3]string{"user:diane", "reader", "repo:openfga/openfga"}
)

// checked is a model that shows the answer to longQuestion.
func checked(t *testing.T, w, h int, ok bool) Model {
	t.Helper()
	m := inMode(t, w, h, "check", longQuestion[:]...)
	msg := queryResultMsg{vals: longQuestion, ok: ok, ms: 14}
	if ok {
		msg.path = &longPath
	}
	return withAnswer(m, msg)
}

// drawn is the answer as read, w by rows.
func drawn(m Model, w, rows int) string { return ansi.Strip(hit.Strip(m.answerView(w, rows, false))) }

func TestAnswerStaysInItsBox(t *testing.T) {
	t.Parallel()
	recent := []histEntry{
		{mode: "check", vals: longQuestion, ok: true},
		{mode: "list-users", vals: [3]string{"user", "reader", "repo:openfga/openfga"}, found: 3},
	}
	failed := withAnswer(inMode(t, 150, 42, "check", longQuestion[:]...),
		queryResultMsg{vals: longQuestion, err: errors.New(strings.Repeat("the server said no ", 20))})
	listed := withAnswer(inMode(t, 150, 42, "list-objects", "user:diane", "reader", "repo"),
		queryResultMsg{vals: [3]string{"user:diane", "reader", "repo"}, lines: []string{"repo:a", "repo:b", "user:*", strings.Repeat("repo:long", 20)}})
	for name, m := range map[string]Model{
		"allowed": checked(t, 150, 42, true), "denied": checked(t, 150, 42, false), "failed": failed, "listed": listed,
	} {
		m.history = recent
		for w := 36; w <= 140; w++ {
			for _, rows := range []int{3, 4, 5, 6, 8, 11, 16, 24} {
				out := strings.Split(drawn(m, w, rows), "\n")
				require.LessOrEqual(t, len(out), rows, "%s %dx%d", name, w, rows)
				for _, l := range out {
					require.LessOrEqual(t, lipgloss.Width(l), w, "%s %dx%d: %q", name, w, rows, l)
				}
			}
		}
	}
}

// The content sizes of 150x42, 100x30, 80x24 and 60x16 windows, roughly.
var answerSizes = []struct {
	w, rows int
	across  bool
}{{120, 26, true}, {88, 18, false}, {70, 14, false}, {50, 7, false}}

func TestPathRunsAcrossWhereItFits(t *testing.T) {
	m := checked(t, 150, 42, true)
	for _, c := range answerSizes {
		out := drawn(m, c.w, c.rows)
		assert.Regexp(t, `ALLOWED +14ms`, out, "%dx%d", c.w, c.rows)
		row := ""
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "user:diane") && row == "" {
				row = l
			}
		}
		assert.Equal(t, c.across, strings.Contains(row, "repo:openfga/openfga"), "%dx%d:\n%s", c.w, c.rows, out)
		if c.across {
			assert.Contains(t, out, "admin")
			assert.Equal(t, c.w, lipgloss.Width(row), "spread over the width:\n%s", out)
		}
	}
	// Too tall for the rows, it says what is left out.
	assert.Contains(t, drawn(m, 40, 8), "more …")
	assert.Contains(t, drawn(m, 40, 3), "3 steps not shown")
}

func TestDeniedSaysWhy(t *testing.T) {
	m := checked(t, 150, 42, false)
	out := drawn(m, 120, 20)
	assert.Contains(t, out, "DENIED")
	assert.Contains(t, out, "No tuple mentions repo:openfga/openfga.")
	// The words stay in a few rows.
	assert.Contains(t, drawn(m, 120, 5), "No tuple mentions")
}

func TestUnsureAndFailedSayItInWords(t *testing.T) {
	m := inMode(t, 150, 42, "list-relations", "user:diane", "repo:x")
	vals := [3]string{"user:diane", "repo:x"}
	unsure := withAnswer(m, queryResultMsg{vals: vals, unchecked: []string{"reader"}, note: "needs context"})
	assert.Contains(t, drawn(unsure, 80, 10), "? UNSURE")
	failed := withAnswer(m, queryResultMsg{vals: vals, err: errors.New("boom")})
	assert.Contains(t, drawn(failed, 80, 10), "! FAILED")
}

func repos(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "repo:r" + itoa(i)
	}
	return out
}

func TestLongListScrollsUnderTheWheel(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{150, 42}, {100, 30}} {
		m := inMode(t, size[0], size[1], "list-objects", "user:diane", "reader", "repo")
		m = withAnswer(m, queryResultMsg{vals: [3]string{"user:diane", "reader", "repo"}, lines: repos(500)})
		require.Contains(t, seen(m), "repo:r0 ", "%v", size)
		m = wheelID(t, m, "scroll:answer", 1)
		assert.NotContains(t, seen(m), "repo:r0 ", "%v", size)
		assert.Contains(t, seen(m), "more · y copies all", "%v", size)
		// It stops at the end, and comes back from there at once.
		m = wheelID(t, m, "scroll:answer", 200)
		assert.Contains(t, seen(m), "repo:r499", "%v", size)
		end := m.result.top
		m = wheelID(t, m, "scroll:answer", -1)
		assert.Equal(t, end-wheelRows, m.result.top, "%v", size)
	}
}

func TestAListIsDrawnAfreshWhenItChanges(t *testing.T) {
	m := inMode(t, 150, 42, "list-objects", "user:diane", "reader", "repo")
	vals := [3]string{"user:diane", "reader", "repo"}
	first := withAnswer(m, queryResultMsg{vals: vals, lines: []string{"repo:one"}})
	assert.Contains(t, drawn(first, 80, 10), "repo:one")
	assert.Contains(t, drawn(first, 80, 10), "repo:one")
	second := withAnswer(first, queryResultMsg{vals: vals, lines: []string{"repo:two"}})
	assert.Contains(t, drawn(second, 80, 10), "repo:two")
}

func recentChecks(n int) []histEntry {
	out := make([]histEntry, n)
	for i := range out {
		out[i] = histEntry{mode: "check", vals: [3]string{"user:u" + itoa(i), "reader", "doc:x"}, ok: i%2 == 0}
	}
	return out
}

func TestRecentStandsInColumns(t *testing.T) {
	m := inMode(t, 150, 42, "check")
	m.history = []histEntry{
		{mode: "check", vals: [3]string{"user:anne", "reader", "doc:new"}, ok: true},
		{mode: "list-objects", vals: [3]string{"user:bartholomew", "owner", "doc"}, found: 12},
	}
	for _, c := range answerSizes {
		want := []string{
			"Recent",
			"        " + icons.I().Check + "  user:anne             reader      doc:new",
			" 12 found  user:bartholomew      owner       doc:?",
		}
		if c.w == 50 { // the columns close up to leave room for the count
			want = []string{
				"Recent",
				"        " + icons.I().Check + "  user:anne            reader     doc:new",
				" 12 found  user:bartholomew     owner      doc:?",
			}
		}
		assert.Equal(t, want, strings.Split(regexpTrimRight(drawn(m, c.w, c.rows)), "\n"), "%dx%d", c.w, c.rows)
	}
	// It gives way to the answer.
	long := withAnswer(inMode(t, 150, 42, "list-objects", "user:diane", "reader", "repo"),
		queryResultMsg{vals: [3]string{"user:diane", "reader", "repo"}, lines: repos(500)})
	long.history = m.history
	assert.NotContains(t, drawn(long, 80, 10), "Recent")
}

// The answer on screen is marked among the recent questions.
func TestRecentHighlightsTheQuestionOnScreen(t *testing.T) {
	asked := recentChecks(3)[1]
	m := inMode(t, 150, 42, "check", asked.vals[:]...)
	m.history = recentChecks(3)
	m = withAnswer(m, queryResultMsg{mode: asked.mode, vals: asked.vals, ok: asked.ok})
	bg, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.BgPanel).Render("x"), "x")
	rows := m.recentRows(80, 10)
	require.Len(t, rows, 4) // the label and one row each
	for i, row := range rows[1:] {
		assert.Equal(t, i == 1, strings.Contains(row, bg), "row %d: %q", i, row)
	}
}

func regexpTrimRight(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

func TestPressingARecentQuestionAsksItAgain(t *testing.T) {
	// In one column too, where the rows stand under the stacked fields.
	for _, c := range []struct {
		w, h    int
		editing bool
	}{{150, 42, false}, {150, 42, true}, {80, 24, false}, {80, 24, true}} {
		editing := c.editing
		m := inMode(t, c.w, c.h, "list-objects")
		m.history = recentChecks(3)
		m.graph = fga.Graph{} // the questions are of another model
		m.editing = editing
		m = clickID(t, m, "do:recent:1")
		assert.Equal(t, "check", queryModes[m.qmode], "editing %v", editing)
		assert.Equal(t, []string{"user:u1", "reader", "doc:x"}, m.qform.Values()[:3], "editing %v", editing)
		assert.NotZero(t, m.queryPendingGen, "editing %v", editing)
		assert.False(t, m.editing, "editing %v", editing)
	}
}

func TestRecentScrollsUnderTheWheel(t *testing.T) {
	m := checked(t, 150, 42, true)
	m.history = recentChecks(5)
	// Rows enough for two of them under the answer.
	_, h := m.contentSize()
	for !strings.Contains(seen(m), "3 more") && h > 14 {
		h--
		m = sized(t, m, 150, h)
	}
	require.Contains(t, seen(m), "3 more")
	require.NotContains(t, seen(m), "user:u4")
	m = wheelID(t, m, "scroll:recent", 5)
	assert.Contains(t, seen(m), "user:u4")
	assert.Equal(t, 3, m.recentTop)
}

func TestWhyTreeClosesByItsCross(t *testing.T) {
	m := playground(t, 100, 30)
	m = clickID(t, m, nav(secQuery))
	m.showRes = true
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}
	m = clickID(t, m, "key:w")
	assert.False(t, m.showRes)
}

// Every row of a long list can be reached without a mouse, while the question is
// being typed too.
func TestLongListScrollsByKey(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {100, 30}} {
		m := inMode(t, size[0], size[1], "list-objects", "user:diane", "reader", "repo")
		m.editing = false
		m = withAnswer(m, queryResultMsg{vals: [3]string{"user:diane", "reader", "repo"}, lines: repos(500)})
		require.Contains(t, seen(m), "pgup/pgdn to see", "%v", size)
		// down goes into the list, on the first name in view.
		m = press(t, m, "down")
		assert.Equal(t, 1, m.result.pick, "%v", size)
		assert.Zero(t, m.result.top, "%v", size)
		m = press(t, m, "pgdown")
		assert.Greater(t, m.result.top, wheelRows, "%v", size)
		assert.NotContains(t, seen(m), "repo:r0 ", "%v", size)
		m = press(t, m, "end")
		assert.Contains(t, seen(m), "repo:r499", "%v", size)
		m = press(t, m, "home")
		assert.Contains(t, seen(m), "repo:r0 ", "%v", size)

		m.editing = true
		vals := m.qform.Values()
		seen(m)
		m = press(t, m, "pgdown")
		assert.Greater(t, m.result.top, wheelRows, "%v", size)
		m = press(t, m, "pgup")
		assert.Zero(t, m.result.top, "%v", size)
		assert.True(t, m.editing, "%v", size)
		assert.Equal(t, vals, m.qform.Values(), "%v", size)
	}
}

func TestRecentScrollsByKey(t *testing.T) {
	m := checked(t, 150, 42, true)
	m.history = recentChecks(60)
	require.Contains(t, seen(m), "more · pgup/pgdn to see")
	require.NotContains(t, seen(m), "user:u59 ")
	m = press(t, m, "down")
	assert.Equal(t, 1, m.recentTop)
	m = press(t, m, "end")
	assert.Contains(t, seen(m), "user:u59 ")
	m = press(t, m, "pgup")
	assert.NotContains(t, seen(m), "user:u59 ")
	m = press(t, m, "home")
	assert.Contains(t, seen(m), "user:u0 ")
}
