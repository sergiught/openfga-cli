package playground

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var fullQuery = []string{"user:anne", "viewer", "document:roadmap"}

// pressCmd is m after key k, with the command the key returned.
func pressCmd(m Model, k string) (Model, tea.Cmd) {
	tm, cmd := m.Update(key(k))
	return tm.(Model), cmd
}

// sent reports whether a query is on its way.
func sent(m Model) bool { return m.queryPendingGen != 0 }

// checkAnswer delivers the pending check's answer.
func checkAnswer(m Model, ok bool, err error) Model {
	tm, _ := m.Update(queryResultMsg{badge: err == nil, ok: ok, err: err, mode: "check", vals: [3]string(fullQuery), gen: m.queryPendingGen, ms: 3})
	return tm.(Model)
}

func footer(m Model) string { return strings.Join(offered(m), " | ") }

// runCheck is a check just sent with enter from the Object field.
func runCheck(t *testing.T) Model {
	t.Helper()
	m := queryAt(t, 100, 30, false, fullQuery...)
	m.qform.FocusIndex(2)
	m, _ = pressCmd(m, "enter")
	if !sent(m) {
		t.Fatal("enter on Object did not send the check")
	}
	return m
}

// Enter sends the question from whichever field has the keys once nothing is
// missing. Until then it moves on, and from the last field back to the gap.
func TestEnterRunsFromAnyFieldOnceAllAreFilled(t *testing.T) {
	for from := range fullQuery {
		m := queryAt(t, 100, 30, false, fullQuery...)
		m.qform.FocusIndex(from)
		if h := footer(m); !strings.Contains(h, "↵ run") {
			t.Fatalf("field %d: footer = %s", from, h)
		}
		if m, _ = pressCmd(m, "enter"); !sent(m) {
			t.Fatalf("field %d: enter did not send: %v", from, m.result.err)
		}
	}
	for from, want := range map[int]int{0: 1, 2: 1} {
		m := queryAt(t, 100, 30, false, "user:anne", "", "document:roadmap")
		m.qform.FocusIndex(from)
		m, _ = pressCmd(m, "enter")
		if sent(m) || m.qform.FocusedIndex() != want {
			t.Fatalf("field %d with a gap: sent=%v field=%d, want %d", from, sent(m), m.qform.FocusedIndex(), want)
		}
	}
}

func TestEnterOnTheLastPartRuns(t *testing.T) {
	m := queryAt(t, 100, 30, false)
	for i, label := range []string{"User", "Relation"} {
		if h := footer(m); !strings.Contains(h, "↵ next") || strings.Contains(h, "↵ run") {
			t.Fatalf("%s: footer = %s", label, h)
		}
		m, _ = pressCmd(m, "enter")
		if sent(m) || !m.editing || m.qform.FocusedIndex() != i+1 {
			t.Fatalf("enter on %s: sent=%v editing=%v field=%d", label, sent(m), m.editing, m.qform.FocusedIndex())
		}
	}
	m.qform.SetValues(append(slices.Clone(fullQuery), m.qform.Values()[len(fullQuery):]...))
	if h := footer(m); !strings.Contains(h, "↵ run") || strings.Contains(h, "↵ next") {
		t.Fatalf("Object: footer = %s", h)
	}
	m, cmd := pressCmd(m, "enter")
	if !sent(m) || cmd == nil {
		t.Fatal("enter on Object did not send the query")
	}

	m = queryAt(t, 100, 30, false)
	m.setQueryMode(queryModeIndex("list-relations"))
	m.qform.SetValues([]string{"user:anne", "document:roadmap", "false"})
	m.qform.FocusIndex(1)
	if h := footer(m); !strings.Contains(h, "↵ run") {
		t.Fatalf("list-relations Object: footer = %s", h)
	}
	if m, _ = pressCmd(m, "enter"); !sent(m) {
		t.Fatalf("list-relations: enter on Object did not send: %v", m.result.err)
	}

	// The context switch is reached with the down arrow, and enter still runs there.
	m = queryAt(t, 100, 30, false, fullQuery...)
	m.qform.FocusIndex(2)
	m, _ = pressCmd(m, "down")
	if m.qform.FocusedIndex() != 3 || !strings.Contains(footer(m), "↵ run") {
		t.Fatalf("switch: field=%d footer=%s", m.qform.FocusedIndex(), footer(m))
	}
	if m, _ = pressCmd(m, "enter"); !sent(m) {
		t.Fatal("enter on the switch did not send")
	}
}

func TestEnterGoesThroughOpenContextFields(t *testing.T) {
	m := queryAt(t, 100, 40, true, fullQuery...)
	m.qform.FocusIndex(2)
	for want := 3; want <= 5; want++ {
		if h := footer(m); !strings.Contains(h, "↵ next") {
			t.Fatalf("field %d: footer = %s", want-1, h)
		}
		m, _ = pressCmd(m, "enter")
		if sent(m) || m.qform.FocusedIndex() != want {
			t.Fatalf("sent=%v field=%d, want field %d", sent(m), m.qform.FocusedIndex(), want)
		}
	}
	if h := footer(m); !strings.Contains(h, "↵ run") {
		t.Fatalf("last context field: footer = %s", h)
	}
	if m, _ = pressCmd(m, "enter"); !sent(m) || m.editing {
		t.Fatalf("last context field: sent=%v editing=%v", sent(m), m.editing)
	}
}

func TestARunFromAFieldFreesTheKeys(t *testing.T) {
	for _, k := range []string{"enter", "ctrl+s", "ctrl+enter"} {
		m := queryAt(t, 100, 30, false, fullQuery...)
		m.qform.FocusIndex(2)
		press := key(k)
		if k == "ctrl+enter" {
			press = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
		}
		tm, _ := m.Update(press)
		m = tm.(Model)
		if !sent(m) || m.editing || hasCursor(m.qform.View()) {
			t.Fatalf("%s: sent=%v editing=%v cursor=%v", k, sent(m), m.editing, hasCursor(m.qform.View()))
		}
		if got := m.qform.Values()[:3]; !slices.Equal(got, fullQuery) {
			t.Fatalf("%s: fields = %q", k, got)
		}
	}
}

func TestKeysWhileAQueryRuns(t *testing.T) {
	// A second run, so there is an earlier answer that "w" must not explain.
	m := checkAnswer(runCheck(t), false, nil)
	m, _ = pressCmd(m, "ctrl+s")
	if h := footer(m); strings.Contains(h, "why") {
		t.Fatalf("why offered while the query runs: %s", h)
	}
	before, gen := m.qform.Values(), m.resGen
	m, _ = pressCmd(m, "w")
	if m.showRes || m.resGen != gen || m.editing {
		t.Fatalf("w while running: showRes=%v asked=%v editing=%v", m.showRes, m.resGen != gen, m.editing)
	}
	m, _ = pressCmd(m, "enter") // back to the fields while it runs
	m, _ = pressCmd(m, "ctrl+w")
	if m.resGen != gen || !m.editing {
		t.Fatalf("ctrl+w while running: asked=%v editing=%v", m.resGen != gen, m.editing)
	}
	if !slices.Equal(m.qform.Values(), before) {
		t.Fatalf("fields = %q, want %q", m.qform.Values(), before)
	}
}

func TestWAfterACheck(t *testing.T) {
	m := checkAnswer(runCheck(t), false, nil)
	h := footer(m)
	if !strings.Contains(h, "↵ edit") || !strings.Contains(h, "w why") || strings.Contains(h, "ctrl+w") {
		t.Fatalf("after a denied check: footer = %s", h)
	}
	gen := m.resGen
	m, cmd := pressCmd(m, "w")
	if cmd == nil || m.resGen == gen {
		t.Fatal("w did not ask for the reason")
	}
	tm, _ := m.Update(treeReply(m))
	if m = tm.(Model); !m.showRes {
		t.Fatal("w did not open the reason")
	}
	if got := m.qform.Values()[:3]; !slices.Equal(got, fullQuery) {
		t.Fatalf("fields = %q", got)
	}
}

func TestAnErrorLeavesTheFieldsAlone(t *testing.T) {
	m := checkAnswer(runCheck(t), false, errors.New("boom-from-server"))
	if m.editing || !slices.Equal(m.qform.Values()[:3], fullQuery) || !strings.Contains(plainView(m), "boom-from-server") {
		t.Fatalf("editing=%v view:\n%s", m.editing, plainView(m))
	}

	for _, err := range []error{nil, errors.New("boom")} {
		m = runCheck(t)
		m, _ = pressCmd(m, "enter")
		if !m.editing {
			t.Fatal("enter did not resume editing")
		}
		if m = checkAnswer(m, true, err); !m.editing || !hasCursor(m.qform.View()) {
			t.Fatalf("err=%v: the answer took the keyboard: editing=%v", err, m.editing)
		}
	}
}

func TestAnUnsendableQuestionKeepsTheFields(t *testing.T) {
	for _, c := range []struct {
		name       string
		mode       string
		vals       []string
		from, want int
	}{
		{"empty relation", "check", []string{"user:anne", "", "document:roadmap", "false"}, 2, 1},
		{"empty user", "check", []string{"", "viewer", "document:roadmap", "false"}, 2, 0},
		{"refused user", "check", []string{"anne", "viewer", "document:roadmap", "false"}, 2, 0},
		{"unknown object type", "list-relations", []string{"user:anne", "nothing:x", "false"}, 1, 1},
		{"context", "check", []string{"user:anne", "viewer", "document:roadmap", "true", "[1]", ""}, 5, 4},
		{"contextual tuples", "check", []string{"user:anne", "viewer", "document:roadmap", "true", "{}", "nope"}, 3, 5},
	} {
		m := queryAt(t, 100, 40, len(c.vals) == 6)
		m.setQueryMode(queryModeIndex(c.mode))
		m.qform.SetValues(c.vals)
		m.qform.FocusIndex(c.from)
		k := "enter"
		if c.from == 3 {
			k = "ctrl+s"
		}
		m, _ = pressCmd(m, k)
		if sent(m) || !m.editing || m.qform.FocusedIndex() != c.want || !hasCursor(m.qform.View()) {
			t.Errorf("%s: sent=%v editing=%v field=%d want %d", c.name, sent(m), m.editing, m.qform.FocusedIndex(), c.want)
		}
		if !m.hasResult || m.result.err == nil {
			t.Errorf("%s: no error shown", c.name)
		}
	}
}

func TestEnterReturnsToTheFieldLastUsed(t *testing.T) {
	m := checkAnswer(runCheck(t), true, nil)
	m, _ = pressCmd(m, "enter")
	if m.qform.FocusedIndex() != 0 || !hasCursor(m.qform.View()) {
		t.Fatalf("after an answer: field = %d, want User", m.qform.FocusedIndex())
	}
	m.hasResult = false // with no answer on screen, the field last used it is
	m.qform.FocusIndex(2)
	m, _ = pressCmd(m, "up")
	m, _ = pressCmd(m, "esc")
	m, _ = pressCmd(m, "i")
	if m.qform.FocusedIndex() != 1 {
		t.Fatalf("after esc: field = %d, want Relation", m.qform.FocusedIndex())
	}

	// Another mode, picked while browsing, keeps the field by its label.
	m, _ = pressCmd(m, "down")
	m, _ = pressCmd(m, "esc")
	for queryModes[m.qmode] != "list-relations" {
		m, _ = pressCmd(m, "]")
	}
	m, _ = pressCmd(m, "enter")
	if got := m.qform.FocusedLabel(); got != "Object" {
		t.Fatalf("list-relations: field = %q, want Object", got)
	}

	// So does a rerun from Recent.
	m, _ = pressCmd(m, "esc")
	tm, _ := m.rerunHistory(histEntry{mode: "check", vals: [3]string(fullQuery)})
	m, _ = pressCmd(tm.(Model), "enter")
	if got := m.qform.FocusedLabel(); got != "Object" {
		t.Fatalf("after a rerun: field = %q, want Object", got)
	}
}

func TestTabMovesBetweenFieldsWhileTyping(t *testing.T) {
	// Past the last field tab is on Run, and the field stays the last one used,
	// both ways round.
	for _, tc := range []struct {
		ctx       bool
		want, way []int
	}{
		{false, []int{1, 2, 3, 3, 0}, []int{0, 3, 2, 1, 0}},
		{true, []int{1, 2, 3, 4, 5, 5, 0}, []int{0, 5, 4, 3, 2, 1, 0}},
	} {
		m := queryAt(t, 100, 40, tc.ctx, fullQuery...)
		press := func(k string, want int) {
			next := "tab next field"
			if m.qbtn != "" {
				next = "tab next"
			}
			if h := footer(m); !strings.Contains(h, next) || strings.Contains(h, "tab mode") {
				t.Fatalf("ctx=%v: footer = %s", tc.ctx, h)
			}
			m, _ = pressCmd(m, k)
			// A button has no caret; a field has one.
			if m.qform.FocusedIndex() != want || m.editing != (m.qbtn == "") || m.qmode != 0 || sent(m) {
				t.Fatalf("ctx=%v %s: field %d, want %d (editing=%v mode=%d)", tc.ctx, k, m.qform.FocusedIndex(), want, m.editing, m.qmode)
			}
		}
		for _, want := range tc.want {
			press("tab", want)
		}
		// shift+tab goes the same way round backwards, from the first field.
		for _, want := range tc.way {
			press("shift+tab", want)
		}
	}
}

// A refusal is shown at once: the answer of the run still on its way must not
// take its place.
func TestARefusalOutlastsTheEarlierAnswer(t *testing.T) {
	cases := []struct {
		name, mode, refusal string
		vals                []string
	}{
		{"a field emptied", "check", "required", []string{"user:anne", "", "document:roadmap"}},
		{"refused after the form", "list-relations", "nosuchtype", []string{"user:anne", "nosuchtype:x"}},
	}
	for _, c := range cases {
		for _, w := range []int{140, 100} {
			m := inMode(t, w, 34, c.mode, "user:anne", "document:roadmap")
			if c.mode == "check" {
				m.qform.SetValues([]string{"user:anne", "viewer", "document:roadmap"})
			}
			m, _ = pressCmd(m, "ctrl+s")
			if !sent(m) {
				t.Fatalf("%s: not sent: %q", c.name, m.status)
			}
			late := queryResultMsg{gen: m.queryGen, mode: c.mode, badge: c.mode == "check", ok: true}
			m, _ = pressCmd(m, "i")
			m.qform.SetValues(c.vals)
			m, _ = pressCmd(m, "ctrl+s")
			check := func(step string) {
				if v := plainView(m); m.result.err == nil || !strings.Contains(v, c.refusal) || strings.Contains(v, "asking") || strings.Contains(v, "running…") {
					t.Errorf("%s, %d columns, %s: err=%v\n%s", c.name, w, step, m.result.err, v)
				}
			}
			check("at once")
			m, _ = send(t, m, late)
			check("after the late answer")
			if m.loading || m.queryPendingGen != 0 {
				t.Errorf("%s, %d columns: left loading: %d pending", c.name, w, m.pendingLoads)
			}
		}
	}
}
