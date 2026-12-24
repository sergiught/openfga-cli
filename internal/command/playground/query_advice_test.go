package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	missingOneMsg = "failed to evaluate relationship condition: 'temporal_access' - tuple 'document:1#viewer@user:anne' is missing context parameters '[current_time]'"
	missingTwoMsg = "failed to evaluate relationship condition: 'temporal_access' - tuple 'document:1#viewer@user:anne' is missing context parameters '[current_time region]'"
	noModelsMsg   = "No authorization models found for store '01MAKZ0000000000000000000A'"
)

func TestQueryAdvice(t *testing.T) {
	for _, c := range []struct{ err, want string }{
		{missingOneMsg, "needs current_time: turn on Context and add it"},
		{"error: " + missingTwoMsg + " (and more)", "needs current_time, region: turn on Context and add them"},
		{"is missing context parameters '[\x1b[31mcurrent_time]'", "needs current_time: turn on Context and add it"},
		{noModelsMsg, noModelAdvice},
		{"openfga: no authorization models found", noModelAdvice},
		{"authorization_model_not_found", ""},
		{"it broke", ""},
	} {
		if got := queryAdvice(errors.New(c.err)); got != c.want {
			t.Errorf("queryAdvice(%q) = %q, want %q", c.err, got, c.want)
		}
	}
	if got := queryAdvice(nil); got != "" {
		t.Errorf("queryAdvice(nil) = %q", got)
	}
}

func TestQueryAdviceStandsForTheServerText(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {80, 24}, {120, 34}} {
		for _, contextOn := range []bool{false, true} {
			m := sizedModel(t, size[0], size[1])
			m = press(t, m, "6")
			m.qShowContext = contextOn
			m.rebuildQueryForm()
			m.result, m.hasResult = queryResultMsg{err: errors.New(missingOneMsg)}, true
			want := "needs current_time: turn on Context and add it"
			if contextOn {
				want = "needs current_time: add it to Context"
			}
			got := strings.Join(strings.Fields(ansi.Strip(m.sectionBody())), " ")
			// The shortest pane has room for the start of the advice only.
			head := want
			if size[1] == 10 {
				head = "needs current_time:"
			}
			if !strings.Contains(got, head) || strings.Contains(got, "temporal_access") || strings.Contains(got, "error:") {
				t.Errorf("%v context %v: %s", size, contextOn, got)
			}
		}
	}
}

// askCheck fills the check fields and submits them.
func askCheck(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m.section = secQuery
	m.rebuildQueryForm()
	m = press(t, m, "i")
	m.qform.SetValues([]string{"user:anne", "viewer", "document:1", "false"})
	tm, cmd := m.Update(key("ctrl+s"))
	return tm.(Model), cmd
}

func TestAStoreWithoutAModelIsNotAsked(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("nomodel")
	m := reload(t, s.model(t, 120, 34), secModel)

	refused := func(m Model, cmd tea.Cmd) {
		t.Helper()
		if cmd != nil || m.queryPendingGen != 0 || m.pendingLoads != 0 {
			t.Fatalf("a request was sent: cmd %v, pending %d, loads %d", cmd != nil, m.queryPendingGen, m.pendingLoads)
		}
		if m.editing {
			t.Error("the fields kept the keyboard, so 3 cannot be pressed")
		}
		if got := bodyText(m); !strings.Contains(got, "This store has no model yet") {
			t.Errorf("body: %s", got)
		}
	}
	asked, cmd := askCheck(t, m)
	refused(asked, cmd)

	tm, cmd := asked.rerunHistory(histEntry{mode: "list-relations", vals: [3]string{"user:anne", "document:1"}})
	refused(tm.(Model), cmd)
}

func TestAQueryIsSentWhileTheModelIsNotKnown(t *testing.T) {
	s := newLoadServer(t)
	for name, prepare := range map[string]func(Model) Model{
		"never loaded": func(m Model) Model { return m },
		"load failed": func(m Model) Model {
			s.mode.Store("500")
			return reload(t, m, secModel)
		},
		"loading again": func(m Model) Model {
			s.mode.Store("nomodel")
			m = reload(t, m, secModel)
			m.modelGen++
			m.markLoading(secModel)
			return m
		},
	} {
		m, cmd := askCheck(t, prepare(s.model(t, 120, 34)))
		if cmd == nil || m.queryPendingGen == 0 {
			t.Errorf("%s: nothing was sent", name)
		}
	}
}
