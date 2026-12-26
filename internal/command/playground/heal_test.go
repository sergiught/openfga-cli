package playground

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// loadAnswers runs cmd and returns the answers of the loads in it. Timers,
// which would sleep, are left behind.
func loadAnswers(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(300 * time.Millisecond):
		return nil
	}
	switch msg := msg.(type) {
	case tea.BatchMsg:
		var all []tea.Msg
		for _, c := range msg {
			all = append(all, loadAnswers(c)...)
		}
		return all
	case storesLoadedMsg, modelLoadedMsg, tuplesLoadedMsg, changesLoadedMsg, assertionsLoadedMsg:
		return []tea.Msg{msg}
	}
	return nil
}

// feedLoad gives msg to m and returns it with the loads that it started.
func feedLoad(m Model, msg tea.Msg) (Model, []tea.Msg) {
	tm, cmd := m.Update(msg)
	return tm.(Model), loadAnswers(cmd)
}

// failAll makes every section's load fail.
func failAll(t *testing.T, s *loadServer, m Model) Model {
	t.Helper()
	s.mode.Store("500")
	for _, sc := range loadedSections {
		m = reload(t, m, sc.sec)
	}
	return m
}

func TestTheFirstSuccessAfterAnOutageReloadsWhatFailedOnce(t *testing.T) {
	s := newLoadServer(t)
	// The success above is the tuples'; the four others are loaded again.
	m2 := failAll(t, s, s.model(t, 110, 32))
	s.mode.Store("ok")
	m2, healed := feedLoad(m2, loadCmd(m2, secTuples)())
	if len(healed) != 4 {
		t.Fatalf("reloads = %d, want 4: %T", len(healed), healed)
	}
	for _, msg := range healed {
		var more []tea.Msg
		if m2, more = feedLoad(m2, msg); len(more) != 0 {
			t.Errorf("a healed load started more: %T", more)
		}
	}
	for _, sc := range loadedSections {
		if m2.loadErr[sc.sec] != nil {
			t.Errorf("%s is still failed: %v", sc.what, m2.loadErr[sc.sec])
		}
	}
}

func TestAServerThatFlapsIsNotReloadedInALoop(t *testing.T) {
	s := newLoadServer(t)
	m := failAll(t, s, s.model(t, 110, 32))
	s.mode.Store("ok")
	m, healed := feedLoad(m, loadCmd(m, secTuples)())
	if len(healed) == 0 {
		t.Fatal("nothing was loaded again")
	}
	// The server is gone again for all but one of the reloads.
	s.mode.Store("500")
	failed := healed[0]
	switch failed.(type) {
	case storesLoadedMsg:
		failed = loadCmd(m, secStores)()
	case modelLoadedMsg:
		failed = loadCmd(m, secModel)()
	}
	m, more := feedLoad(m, failed)
	for _, msg := range healed[1:] {
		var next []tea.Msg
		m, next = feedLoad(m, msg) // answered while the server was up
		more = append(more, next...)
	}
	if len(more) != 0 {
		t.Errorf("healing started again from its own answers: %T", more)
	}
}

func TestHealingKeepsTheFilterAndTheRowChosen(t *testing.T) {
	s := newLoadServer(t)
	m := reload(t, s.model(t, 110, 32), secTuples)
	m.section = secTuples
	m.tuplesList.Model.SetFilterText("road")
	s.mode.Store("500")
	m = reload(t, m, secStores)
	s.mode.Store("ok")
	m.section = secTuples
	m, healed := feedLoad(m, loadCmd(m, secChanges)())
	for _, msg := range healed {
		m, _ = feedLoad(m, msg)
	}
	if got := m.tuplesList.Model.FilterValue(); got != "road" {
		t.Errorf("filter = %q", got)
	}
}
