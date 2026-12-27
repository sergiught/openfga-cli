package playground

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
)

// slowModel is a model whose stores are being loaded, at a clock the test moves.
func slowModel(t *testing.T) (Model, *time.Time) {
	t.Helper()
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	m.cli.RequestTimeout = 30 * time.Second
	m.section = secStores
	m.storesGen++
	m.beginLoad()
	m.markLoading(secStores)
	return m, &now
}

func TestASlowLoadSaysHowLongItWaitsAndEscStopsIt(t *testing.T) {
	m, now := slowModel(t)
	if got := bodyText(m); strings.Contains(got, "waiting") {
		t.Errorf("a load just started: %s", got)
	}
	ctx := m.ctxFor(secStores)
	*now = now.Add(8 * time.Second)
	for _, want := range []string{"waiting 8 s", "esc stops it"} {
		if got := bodyText(m); !strings.Contains(got, want) {
			t.Errorf("want %q in: %s", want, got)
		}
	}
	tm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = tm.(Model)
	if ctx.Err() == nil {
		t.Error("the request goes on")
	}
	if got := bodyText(m); !strings.Contains(got, "You stopped waiting") || !strings.Contains(got, "r tries again") {
		t.Errorf("after esc: %s", got)
	}
	if m.focus == 0 {
		t.Error("esc left the panel as well")
	}
	// The stopped request's own answer changes nothing.
	tm, _ = m.Update(storesLoadedMsg{gen: m.storesGen - 1, err: errors.New("late")})
	if got := bodyText(tm.(Model)); !strings.Contains(got, "You stopped waiting") {
		t.Errorf("after the late answer: %s", got)
	}
}

func TestEscIsNotOfferedWhereSomethingNearerTakesIt(t *testing.T) {
	m, now := slowModel(t)
	*now = now.Add(8 * time.Second)
	m.helpOpen = true
	tm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m = tm.(Model); m.helpOpen || !m.sectionLoading(secStores) {
		t.Errorf("help open %v, loading %v", m.helpOpen, m.sectionLoading(secStores))
	}
	m.openPalette()
	if got := ansi.Strip(m.sectionBody()); strings.Contains(got, "esc stops") {
		t.Errorf("under the palette: %s", got)
	}
}

// The timeout is each request's own, so it is the load's only when the load is
// one request: a list is read page by page.
func TestOnlyALoadOfOneRequestSaysWhenItGivesUp(t *testing.T) {
	for _, tc := range []struct {
		what    string
		sec     section
		modelID string
		says    bool
	}{
		{"stores", secStores, "", false},
		{"latest model", secModel, "", true},
		{"chosen model", secModel, loadStoreID, false},
		{"tuples", secTuples, "", false},
		{"changes", secChanges, "", false},
		{"latest model's assertions", secAssertions, "", false},
		{"chosen model's assertions", secAssertions, loadStoreID, true},
	} {
		t.Run(tc.what, func(t *testing.T) {
			m, now := slowModel(t)
			m.section, m.modelID = tc.sec, tc.modelID
			switch tc.sec {
			case secStores:
				m.storesGen++
				m.markLoading(tc.sec)
			case secModel:
				m.modelGen++
				m.markLoading(tc.sec)
			case secTuples:
				m.tuplesGen++
				m.markLoading(tc.sec)
			case secChanges:
				m.changesGen++
				m.loadChanges()
			case secAssertions:
				m.assertLoadGen++
				m.loadAssertions(tc.modelID)
			}
			*now = now.Add(8 * time.Second)
			got := bodyText(m)
			if !strings.Contains(got, "waiting 8 s") {
				t.Fatalf("not waiting: %s", got)
			}
			if says := strings.Contains(got, "gives up at 30 s"); says != tc.says {
				t.Errorf("says when it gives up = %v: %s", says, got)
			}
		})
	}
}

// A reload over rows says so in the footer, and the rows stay as they are.
func TestASlowReloadOverRowsSaysSoAndEscKeepsTheRows(t *testing.T) {
	s := newLoadServer(t)
	m := reload(t, s.model(t, 110, 32), secTuples)
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	body := bodyText(m)
	tm, _ := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = tm.(Model)
	ctx := m.ctxFor(secTuples)
	if got := screenText(m); strings.Contains(got, "waiting") || strings.Contains(got, "esc stop") {
		t.Errorf("a reload just started: %s", got)
	}
	now = now.Add(8 * time.Second)
	for _, want := range []string{"waiting 8 s", "esc stop", "roadmap"} {
		if got := screenText(m); !strings.Contains(got, want) {
			t.Errorf("want %q in: %s", want, got)
		}
	}
	if got := bodyText(m); got != body {
		t.Errorf("the list changed: %s", got)
	}
	tm, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = tm.(Model)
	if ctx.Err() == nil || m.sectionLoading(secTuples) {
		t.Error("the request goes on")
	}
	if got := bodyText(m); got != body {
		t.Errorf("after esc: %s", got)
	}
	if got := screenText(m); strings.Contains(got, "waiting 8 s") || !strings.Contains(got, "You stopped waiting") {
		t.Errorf("after esc: %s", got)
	}
}

func TestASlowCheckSaysHowLongItWaitsAndEscStopsIt(t *testing.T) {
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	m.cli.RequestTimeout = 30 * time.Second
	nm, _ := m.gotoSection(secQuery)
	m = nm.(Model)
	send := m.sendQuery("check", [3]string{"user:anne", "owner", "document:roadmap"}, nil, queryCtx{})
	now = now.Add(8 * time.Second)
	for _, want := range []string{"asking…", "waiting 8 s, gives up at 30 s", "esc stops it"} {
		if got := screenText(m); !strings.Contains(got, want) {
			t.Errorf("want %q in: %s", want, got)
		}
	}
	tm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = tm.(Model)
	if m.queryPendingGen != 0 {
		t.Error("still asking")
	}
	// The command sees its context cancelled, and its answer changes nothing.
	answer := send().(queryResultMsg)
	if !staleCancel(answer.err) {
		t.Errorf("the request goes on: %v", answer.err)
	}
	tm, _ = m.Update(answer)
	if got := screenText(tm.(Model)); !strings.Contains(got, "You stopped waiting") {
		t.Errorf("after esc: %s", got)
	}
}

// screenText is everything drawn, as one line of words.
func screenText(m Model) string {
	return strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
}

// An answer that was on its way when the person stopped waiting fills nothing.
func TestASuccessAfterEscFillsNothing(t *testing.T) {
	m, now := slowModel(t)
	sent := m.storesGen
	*now = now.Add(8 * time.Second)
	tm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm, _ = tm.Update(storesLoadedMsg{gen: sent, stores: []openfga.Store{{ID: loadStoreID, Name: "late"}}})
	m = tm.(Model)
	if got := bodyText(m); len(m.stores) != 0 || !strings.Contains(got, "You stopped waiting") {
		t.Errorf("the late answer filled the list: %s", got)
	}
}

func TestALoadStartedAgainCancelsTheOneBefore(t *testing.T) {
	m, _ := slowModel(t)
	old := m.ctxFor(secStores)
	m.storesGen++
	m.markLoading(secStores)
	if old.Err() == nil {
		t.Error("the replaced request goes on")
	}
	if m.ctxFor(secStores).Err() != nil {
		t.Error("the new request is cancelled")
	}
}
