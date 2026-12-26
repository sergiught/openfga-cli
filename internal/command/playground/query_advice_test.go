package playground

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
)

const (
	missingOneMsg = "failed to evaluate relationship condition: 'temporal_access' - tuple 'document:1#viewer@user:anne' is missing context parameters '[current_time]'"
	missingTwoMsg = "failed to evaluate relationship condition: 'temporal_access' - tuple 'document:1#viewer@user:anne' is missing context parameters '[current_time region]'"
	noModelsMsg   = "No authorization models found for store '01MAKZ0000000000000000000A'"
)

func TestQueryAdvice(t *testing.T) {
	for _, c := range []struct{ err, want string }{
		{missingOneMsg, "The condition temporal_access needs current_time: turn on Context and add it."},
		{"error: " + missingTwoMsg + " (and more)", "The condition temporal_access needs current_time, region: turn on Context and add them."},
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
	const turnOn, addIt = "The condition temporal_access needs current_time: turn on Context and add it.", "The condition temporal_access needs current_time: add it to Context."
	sent := queryCtx{context: map[string]any{"region": "eu"}}
	for _, size := range [][2]int{{40, 10}, {80, 24}, {120, 34}} {
		for _, c := range []struct {
			on   bool
			qctx queryCtx
			want string
		}{
			{false, queryCtx{}, turnOn},
			{true, queryCtx{}, addIt},
			// The question carried context, though the switch is off by now.
			{false, sent, addIt},
		} {
			m := sizedModel(t, size[0], size[1])
			m = press(t, m, "6")
			m.qShowContext = c.on
			m.rebuildQueryForm()
			m.result, m.hasResult = queryResultMsg{err: errors.New(missingOneMsg), qctx: c.qctx}, true
			got := strings.Join(strings.Fields(ansi.Strip(m.sectionBody())), " ")
			if !strings.Contains(got, c.want) || strings.Contains(got, "relationship condition") || strings.Contains(got, "error:") {
				t.Errorf("%v context %v: %s", size, c.on, got)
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

// modellessServer is a store without a model until written is set, as when
// someone writes one from another terminal. With fail set, a check gets a 500
// saying that instead.
type modellessServer struct {
	checks  atomic.Int32
	written atomic.Bool
	fail    atomic.Value
}

func (s *modellessServer) screen(t *testing.T) Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/check") {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		s.checks.Add(1)
		msg, _ := s.fail.Load().(string)
		if msg == "" && !s.written.Load() {
			msg = noModelsMsg
		}
		if msg == "" {
			_, _ = io.WriteString(w, `{"allowed":true}`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 2020, "message": msg})
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m := newLoadServer(t).model(t, 120, 34)
	m.client = cl
	m = reload(t, m, secModel)
	if !m.knownNoModel() {
		t.Fatal("setup: the store should be known to have no model")
	}
	return m
}

// checkAnswered sends the check and feeds its answer back.
func checkAnswered(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := askCheck(t, m)
	if cmd == nil || m.queryPendingGen == 0 {
		t.Fatalf("nothing was sent: %s", bodyText(m))
	}
	tm, _ := m.Update(cmd())
	return tm.(Model)
}

func TestAStoreWithoutAModelIsStillAsked(t *testing.T) {
	s := &modellessServer{}
	m := checkAnswered(t, s.screen(t))
	if got := bodyText(m); !strings.Contains(got, "This store has no model yet. esc, 3, then e") {
		t.Errorf("body: %s", got)
	}
	if n := s.checks.Load(); n != 1 {
		t.Errorf("checks = %d, want 1", n)
	}

	s.written.Store(true)
	m = checkAnswered(t, m)
	if !m.answerShown() || !m.result.ok {
		t.Errorf("no verdict: %s", bodyText(m))
	}
}

func TestAnAdvisedAnswerKeepsThePillConnected(t *testing.T) {
	for msg, want := range map[string]string{
		noModelsMsg:   "connected",
		missingOneMsg: "connected",
		"it broke":    "server error",
	} {
		s := &modellessServer{}
		s.fail.Store(msg)
		if got := checkAnswered(t, s.screen(t)).topBar().ConnLabel; got != want {
			t.Errorf("%q: pill = %q, want %q", msg, got, want)
		}
	}
}

// askRelations submits a list-relations question.
func askRelations(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m.section = secQuery
	m.setQueryMode(queryModeIndex("list-relations"))
	m = press(t, m, "i")
	m.qform.SetValues([]string{"user:anne", "document:1", "false"})
	tm, cmd := m.Update(key("ctrl+s"))
	return tm.(Model), cmd
}

func TestListRelationsWithoutAModelIsNotSent(t *testing.T) {
	s := &modellessServer{}
	m := s.screen(t)

	refused := func(m Model, cmd tea.Cmd) {
		t.Helper()
		if cmd != nil || m.queryPendingGen != 0 || m.pendingLoads != 0 {
			t.Fatalf("a request was sent: cmd %v, pending %d, loads %d", cmd != nil, m.queryPendingGen, m.pendingLoads)
		}
		want := "This store has no model yet. 3, then e"
		if m.editing { // a digit would be typed, so it says how to get out first
			want = "This store has no model yet. esc, 3, then e"
		}
		if got := bodyText(m); !strings.Contains(got, want) {
			t.Errorf("body: %s", got)
		}
		if l := m.topBar().ConnLabel; l != "connected" {
			t.Errorf("pill = %q", l)
		}
	}
	asked, cmd := askRelations(t, m)
	refused(asked, cmd)

	tm, cmd := asked.rerunHistory(histEntry{mode: "list-relations", vals: [3]string{"user:anne", "document:1"}})
	refused(tm.(Model), cmd)
}

func TestNoModelIsNotClaimedWhileTheModelIsNotKnown(t *testing.T) {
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
		m, _ := askRelations(t, prepare(s.model(t, 120, 34)))
		if got := bodyText(m); strings.Contains(got, "has no model") {
			t.Errorf("%s: %s", name, got)
		}
	}
}
