package playground

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
	if got := bodyText(m); !strings.Contains(got, "You stopped waiting") || !strings.Contains(got, "r try again") {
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
