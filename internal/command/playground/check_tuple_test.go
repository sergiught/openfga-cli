package playground

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// checkedServer records every request made to it and allows every check.
type checkedServer struct {
	refuse string // when set, every request is refused with it
	mu     sync.Mutex
	sent   []string // path and body
}

func (s *checkedServer) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sent...)
}

// screen is the Tuples section with tuples listed.
func (s *checkedServer) screen(t *testing.T, w, h int, tuples ...openfga.TupleKey) Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.sent = append(s.sent, r.URL.Path+" "+string(body))
		s.mu.Unlock()
		rw.Header().Set("Content-Type", "application/json")
		if s.refuse != "" {
			rw.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(rw).Encode(map[string]string{"code": "validation_error", "message": s.refuse})
			return
		}
		_, _ = io.WriteString(rw, `{"allowed":true}`)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m := newLoadServer(t).model(t, w, h)
	m.client, m.section = cl, secTuples
	for _, k := range tuples {
		m.tuples = append(m.tuples, openfga.Tuple{Key: k})
	}
	m.populateTuples()
	m.changeAgesTicking = true // the rows' clock is not what these count
	return m
}

var (
	annesTuple = openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "doc:budget"}
	bethsTuple = openfga.TupleKey{User: "user:beth", Relation: "viewer", Object: "doc:2021-roadmap"}
)

// wantChecked presses c, answers the check and verifies the one question asked.
func wantChecked(t *testing.T, s *checkedServer, m Model, k openfga.TupleKey) Model {
	t.Helper()
	before := len(s.requests())
	tm, cmd := m.Update(key("c"))
	return wantAsked(t, s, tm.(Model), cmd, before, k)
}

func wantAsked(t *testing.T, s *checkedServer, m Model, cmd tea.Cmd, before int, k openfga.TupleKey) Model {
	t.Helper()
	if m.section != secQuery || m.qmode != 0 || m.editing || m.showRes || cmd == nil {
		t.Fatalf("section %d, mode %d, editing %v, tree %v, sent %v", m.section, m.qmode, m.editing, m.showRes, cmd != nil)
	}
	vals := m.qform.Values()
	if m.qShowContext || len(vals) != 4 || vals[0] != k.User || vals[1] != k.Relation || vals[2] != k.Object {
		t.Fatalf("context %v, fields %q", m.qShowContext, vals)
	}
	tm, _ := m.Update(cmd())
	m = tm.(Model)
	sent := s.requests()[before:]
	if len(sent) != 1 || !strings.Contains(sent[0], "/check ") {
		t.Fatalf("requests: %q", sent)
	}
	for _, v := range []string{k.User, k.Relation, k.Object} {
		if !strings.Contains(sent[0], `"`+v+`"`) {
			t.Errorf("request lacks %q: %s", v, sent[0])
		}
	}
	if strings.Contains(sent[0], `"context"`) || strings.Contains(sent[0], "contextual_tuples") {
		t.Errorf("request carries context: %s", sent[0])
	}
	if !m.answerShown() || !m.result.badge || !strings.Contains(plainView(m), "ALLOWED") {
		t.Fatalf("no answer shown:\n%s", plainView(m))
	}
	if len(m.history) == 0 || m.history[0].vals != [3]string{k.User, k.Relation, k.Object} {
		t.Errorf("not in recent questions: %+v", m.history)
	}
	return m
}

func TestCheckSelectedTuple(t *testing.T) {
	t.Run("selected row", func(t *testing.T) {
		s := &checkedServer{}
		m := wantChecked(t, s, s.screen(t, 120, 30, bethsTuple, annesTuple), bethsTuple)
		if m = press(t, m, "esc"); m.section != secTuples || m.focus != shell.FocusPanel {
			t.Error("esc should go back to the tuple")
		}
	})
	t.Run("relation, wildcard and userset go as they are", func(t *testing.T) {
		for _, k := range []openfga.TupleKey{
			{User: "user:*", Relation: "can_read", Object: "doc:1"},
			{User: "team:a#member", Relation: "viewer", Object: "doc:1"},
		} {
			s := &checkedServer{}
			wantChecked(t, s, s.screen(t, 120, 30, k), k)
		}
	})
	t.Run("filtered list checks the highlighted row", func(t *testing.T) {
		s := &checkedServer{}
		m := s.screen(t, 120, 30, annesTuple, bethsTuple)
		m.tuplesList.Model.SetFilterText("beth")
		wantChecked(t, s, m, bethsTuple)
	})
	t.Run("nothing selected", func(t *testing.T) {
		s := &checkedServer{}
		empty := s.screen(t, 120, 30)
		none := s.screen(t, 120, 30, annesTuple)
		none.tuplesList.Model.SetFilterText("zzz")
		for _, m := range []Model{empty, none} {
			tm, cmd := m.Update(key("c"))
			if got := tm.(Model); cmd != nil || got.section != secTuples || got.pendingLoads != 0 {
				t.Errorf("c with no row: section %d, sent %v", got.section, cmd != nil)
			}
		}
		if len(s.requests()) != 0 {
			t.Errorf("requests: %q", s.requests())
		}
	})
	t.Run("no store", func(t *testing.T) {
		s := &checkedServer{}
		m := s.screen(t, 120, 30, annesTuple)
		m.storeID = ""
		tm, _ := m.Update(key("c"))
		if got := tm.(Model); got.section != secTuples || got.status != "Select a store first (press 2)." {
			t.Errorf("section %d, status %q", got.section, got.status)
		}
	})
	t.Run("another mode keeps its own answer and typed context", func(t *testing.T) {
		s := &checkedServer{}
		m := s.screen(t, 120, 30, bethsTuple)
		m.section = secQuery
		m.setQueryMode(1)
		kept := queryResultMsg{mode: "list-objects", title: "kept"}
		m.result, m.hasResult = kept, true
		m.qShowContext = true
		m.rebuildQueryForm()
		m.qform.SetValues([]string{"doc", "viewer", "user:anne", "true", `{"a":1}`, "user:bob viewer doc:x"})
		m.section = secTuples
		m = wantChecked(t, s, m, bethsTuple)
		if m.qCtxJSON != `{"a":1}` || m.qCtxTuples != "user:bob viewer doc:x" {
			t.Errorf("typed context lost: %q %q", m.qCtxJSON, m.qCtxTuples)
		}
		m.setQueryMode(1)
		if !m.hasResult || m.result.title != kept.title {
			t.Errorf("list-objects answer lost: %+v", m.result)
		}
	})
	t.Run("an older parked tree does not cover the question", func(t *testing.T) {
		s := &checkedServer{}
		m := s.screen(t, 120, 30, bethsTuple)
		m.modeKept[0].tree = &fga.ResNode{}
		wantChecked(t, s, m, bethsTuple)
	})
	t.Run("full-width detail", func(t *testing.T) {
		s := &checkedServer{}
		m := press(t, s.screen(t, 80, 24, bethsTuple), "tab")
		if !m.detailShown() {
			t.Fatal("setup: the detail should be full width")
		}
		if !slices.Contains(regionIDs(m), "key:c") {
			t.Errorf("no way to press c: %s", seen(m))
		}
		wantChecked(t, s, m, bethsTuple)
	})
	t.Run("footer and help", func(t *testing.T) {
		s := &checkedServer{}
		for _, size := range [][2]int{{40, 10}, {80, 24}, {120, 30}, {130, 34}} {
			m := s.screen(t, size[0], size[1], bethsTuple)
			checkFrame(t, m, size[0], size[1])
			if size[0] >= 120 && !slices.Contains(regionIDs(m), "key:c") {
				t.Errorf("%dx%d: nothing to press for c:\n%s", size[0], size[1], plainView(m))
			}
			m.helpOpen = true
			// The key column is as wide as GLOBAL's, so a narrow window wraps.
			if !strings.Contains(strings.Join(strings.Fields(ansi.Strip(m.helpBody())), " "), "check the selected tuple") {
				t.Errorf("help: %s", m.helpBody())
			}
		}
		m := s.screen(t, 120, 30, bethsTuple)
		m.focus = shell.FocusSidebar
		if got := footerText(m); strings.Contains(got, "c check") {
			t.Errorf("the tabs offer c: %s", got)
		}
		if got := footerText(s.screen(t, 120, 30)); strings.Contains(got, "c check") {
			t.Errorf("an empty list offers c: %s", got)
		}
	})
	t.Run("palette", func(t *testing.T) {
		s := &checkedServer{}
		m := s.screen(t, 120, 30, bethsTuple)
		before := len(s.requests())
		m, cmd := pickPalette(t, openPaletteOn(t, m), "Check this tuple")
		wantAsked(t, s, m, cmd, before, bethsTuple)

		for _, c := range s.screen(t, 120, 30).paletteCommands() {
			if c.title == "Check this tuple" {
				t.Error("listed with no tuple selected")
			}
		}
	})
}

// A tuple's condition is not sent along, so the server asks for its values.
func TestCheckingATupleWithAConditionSaysWhatToAdd(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {80, 24}, {130, 34}} {
		k := annesTuple
		k.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
		s := &checkedServer{refuse: "tuple 'doc:budget#owner@user:anne' is missing context parameters '[current_time]'"}
		tm, cmd := s.screen(t, size[0], size[1], k).Update(key("c"))
		tm, _ = tm.Update(cmd())
		m := tm.(Model)
		checkFrame(t, m, size[0], size[1])
		if body := bodyText(m); !strings.Contains(body, "needs current_time: turn on Context and add it") {
			t.Errorf("%v: %s", size, body)
		}
	}
}

func TestContextTurnedOnAfterCheckingATupleKeepsItsText(t *testing.T) {
	s := &checkedServer{}
	m := s.screen(t, 120, 30, bethsTuple)
	m.section, m.qShowContext = secQuery, true
	m.rebuildQueryForm()
	m.qform.SetValues([]string{"user:anne", "viewer", "doc:x", "true", `{"a":1}`, "user:bob viewer doc:x"})
	m.section = secTuples
	m = wantChecked(t, s, m, bethsTuple)
	m = press(t, m, "enter")
	m.qform.FocusIndex(queryFieldCount("check"))
	m = press(t, m, "space")
	if v := m.qform.Values(); !m.qShowContext || len(v) != 6 || v[4] != `{"a":1}` || v[5] != "user:bob viewer doc:x" {
		t.Errorf("context %v, fields %q", m.qShowContext, v)
	}
}

func TestCIsOnlyALetterInAFilterADialogAndTheHelp(t *testing.T) {
	for name, open := range map[string]string{"filter": "/", "add dialog": "a", "delete dialog": "d", "help": "?"} {
		s := &checkedServer{}
		m := press(t, press(t, s.screen(t, 120, 30, bethsTuple), open), "c")
		if m.section != secTuples || len(s.requests()) != 0 {
			t.Errorf("%s: section %d, requests %q", name, m.section, s.requests())
		}
		switch {
		case name == "filter" && m.tuplesList.Model.FilterValue() != "c":
			t.Errorf("filter = %q", m.tuplesList.Model.FilterValue())
		case name == "add dialog" && (m.form == nil || m.form.Values()[0] != "c"):
			t.Error("the letter did not reach the form")
		case name == "delete dialog" && m.confirm == nil:
			t.Error("the confirmation closed")
		case name == "help" && !m.helpOpen:
			t.Error("the help closed")
		}
	}
}
