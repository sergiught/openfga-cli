package playground

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var outcomeSizes = [][2]int{{40, 10}, {40, 12}, {44, 13}, {50, 14}, {60, 16}, {70, 18}, {80, 20}, {80, 24}}

// queryAt opens Tuple Queries at the given size, editing, with the given
// form values (and the context fields on when ctx is set).
func queryAt(t *testing.T, w, h int, ctx bool, vals ...string) Model {
	t.Helper()
	tm := queryModel(t)
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m := tm.(Model)
	m.qShowContext = ctx
	m.rebuildQueryForm()
	if len(vals) > 0 {
		all := m.qform.Values()
		copy(all, vals)
		m.qform.SetValues(all)
	}
	m.editing = true
	m.qform.Init()
	return m
}

// submit focuses the form's last field and presses enter.
func submitQuery(m Model) Model {
	m.qform.FocusIndex(len(m.qform.Values()) - 1)
	tm, _ := m.Update(key("enter"))
	return tm.(Model)
}

func plainView(m Model) string { return ansi.Strip(m.View().Content) }

func checkFrame(t *testing.T, m Model, w, h int, want ...string) {
	t.Helper()
	v := plainView(m)
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Fatalf("%dx%d: frame has %d rows, want %d", w, h, len(lines), h)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Fatalf("%dx%d: row wider than the terminal: %q", w, h, l)
		}
	}
	for _, s := range want {
		if !strings.Contains(v, s) {
			t.Fatalf("%dx%d: %q missing from view:\n%s", w, h, s, v)
		}
	}
}

func TestQueryOutcomeVisibleAtEverySize(t *testing.T) {
	full := []string{"user:anne", "viewer", "document:roadmap"}
	cases := []struct {
		name string
		run  func(w, h int) Model
		want []string
	}{
		{"allowed", func(w, h int) Model {
			m := submitQuery(queryAt(t, w, h, false, full...))
			tm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{full[0], full[1], full[2]}, ms: 3})
			return tm.(Model)
		}, []string{"ALLOWED"}},
		{"error", func(w, h int) Model {
			m := queryAt(t, w, h, false, full...)
			tm, _ := m.Update(queryResultMsg{mode: "check", err: fmt.Errorf("boom went the server"),
				vals: [3]string{full[0], full[1], full[2]}})
			return tm.(Model)
		}, []string{"error:", "boom"}},
		{"required", func(w, h int) Model {
			return submitQuery(queryAt(t, w, h, false))
		}, []string{"required"}},
		{"contextual parse", func(w, h int) Model {
			m := queryAt(t, w, h, true, full[0], full[1], full[2], "true", "", "garbage")
			return submitQuery(m)
		}, []string{"Write it as"}},
		{"context json", func(w, h int) Model {
			m := queryAt(t, w, h, true, full[0], full[1], full[2], "true", "{bad", "")
			return submitQuery(m)
		}, []string{"valid JSON"}},
	}
	for _, sz := range outcomeSizes {
		w, h := sz[0], sz[1]
		for _, c := range cases {
			t.Run(fmt.Sprintf("%s/%dx%d", c.name, w, h), func(t *testing.T) {
				m := c.run(w, h)
				checkFrame(t, m, w, h, c.want...)
				tm, _ := m.Update(key("esc"))
				checkFrame(t, tm.(Model), w, h, c.want...)
			})
		}
	}
}

func TestQueryVerdictSurvivesResizeTo40x10(t *testing.T) {
	m := queryAt(t, 80, 24, false, "user:anne", "viewer", "document:roadmap")
	tm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
	checkFrame(t, tm.(Model), 80, 24, "ALLOWED")
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	checkFrame(t, tm.(Model), 40, 10, "ALLOWED")
}

func TestQueryFormFollowsHeightOnlyResize(t *testing.T) {
	m := queryAt(t, 80, 24, false)
	var tm tea.Model = m
	tm, _ = tm.Update(key("i"))
	for _, h := range []int{24, 10, 24} {
		tm, _ = tm.Update(tea.WindowSizeMsg{Width: 80, Height: h})
		mm := tm.(Model)
		checkFrame(t, mm, 80, h, mm.qform.FocusedLabel())
	}
}

func TestBlockedSubmitErrorClearsOnceTheQueryRuns(t *testing.T) {
	m := queryAt(t, 80, 24, true, "user:anne", "viewer", "document:roadmap", "true", "{bad", "")
	m = submitQuery(m)
	if m.result.err == nil {
		t.Fatal("blocked submit left no error in the result panel")
	}
	vals := m.qform.Values()
	vals[4] = `{"a":1}`
	m.qform.SetValues(vals)
	m = submitQuery(m)
	tm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
	if got := tm.(Model); got.result.err != nil || strings.Contains(plainView(got), "valid JSON") {
		t.Fatalf("stale error after a successful run: %v", got.result.err)
	}
}
