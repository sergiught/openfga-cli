package playground

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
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
	m.tuplesList.Model.SetFilterText("road")
	m.tuplesList.Model.Select(1)
	s.mode.Store("500")
	m = reload(t, m, secTuples)
	s.mode.Store("ok")
	m, healed := feedLoad(m, loadCmd(m, secChanges)())
	if len(healed) != 1 {
		t.Fatalf("reloads = %d, want the tuples': %T", len(healed), healed)
	}
	m, _ = feedLoad(m, healed[0])
	if got := m.tuplesList.Model.FilterValue(); got != "road" {
		t.Errorf("filter = %q", got)
	}
	if k, ok := m.selectedTuple(); !ok || k.Object != "document:roadtrip" {
		t.Errorf("row = %q", k.Object)
	}
}

// A section that keeps failing by itself is read again once, not after every
// later success, and says nothing over another section.
func TestASectionThatKeepsFailingIsHealedOnce(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("changes500")
	m := reload(t, s.model(t, 110, 32), secChanges)
	m.section = secTuples
	m.tuplesGen++ // r is ignored while a load of this generation is on its way
	before := s.changesReads.Load()
	for range 2 {
		var loads []tea.Msg
		m, loads = feedLoad(m, tea.KeyPressMsg{Code: 'r', Text: "r"})
		for i := 0; i < len(loads); i++ {
			var more []tea.Msg
			m, more = feedLoad(m, loads[i])
			loads = append(loads, more...)
		}
	}
	if got := s.changesReads.Load() - before; got > 1 {
		t.Errorf("changes read %d more times, want at most 1", got)
	}
	if got := ansi.Strip(m.toasts.View()); strings.Contains(got, "server failed") {
		t.Errorf("toast about a section not on screen: %s", got)
	}
	if l := m.topBar().ConnLabel; l != "connected" {
		t.Errorf("pill = %q", l)
	}
}

// While the server is out the footer names the key that tries again, in every
// section, and the key works there.
func TestROffersAndTriesAgainInEverySectionDuringAnOutage(t *testing.T) {
	s := newLoadServer(t)
	for _, sec := range []section{secProfiles, secStores, secTuples, secQuery, secAPILogs} {
		s.mode.Store("500")
		m := failAll(t, s, s.model(t, 110, 32))
		m.storesGen++ // nothing of these is on its way
		m.tuplesGen++
		m.section = sec
		if got := screenText(m); !strings.Contains(got, "r try again") {
			t.Errorf("%s: no hint: %s", sectionNames[sec], got)
		}
		s.mode.Store("ok")
		m, loads := feedLoad(m, tea.KeyPressMsg{Code: 'r', Text: "r"})
		for i := 0; i < len(loads); i++ {
			var more []tea.Msg
			m, more = feedLoad(m, loads[i])
			loads = append(loads, more...)
		}
		for _, sc := range loadedSections {
			if m.loadErr[sc.sec] != nil {
				t.Errorf("%s: %s still failed", sectionNames[sec], sc.what)
			}
		}
		if got := strings.Join(m.statusKeys(), ", "); strings.Contains(got, "try again") {
			t.Errorf("%s: hint after recovery: %s", sectionNames[sec], got)
		}
	}
}

// With nothing failed to load, as after a question the server did not answer,
// r still asks the server something.
func TestRAsksTheServerWhenNoListFailed(t *testing.T) {
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	m.section, m.outage = secQuery, true
	m.storesGen++
	m, loads := feedLoad(m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	for _, msg := range loads {
		m, _ = feedLoad(m, msg)
	}
	if len(loads) != 1 || m.outage {
		t.Errorf("loads = %d, outage %v", len(loads), m.outage)
	}
}

func TestHealingStoresKeepsTheRowChosen(t *testing.T) {
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	stores := []openfga.Store{{ID: loadStoreID, Name: "in use"}, {ID: "01ARZ3NDEKTSV4RRFFQ69G5FAW", Name: "other"}}
	m, _ = feedLoad(m, storesLoadedMsg{gen: m.storesGen, stores: stores})
	m.storesList.SelectID(stores[1].ID)
	m.storesGen++
	m.healing[secStores] = m.storesGen
	m, _ = feedLoad(m, storesLoadedMsg{gen: m.storesGen, stores: stores})
	if it, ok := m.storesList.Selected(); !ok || it.ID != stores[1].ID {
		t.Errorf("row = %q", it.ID)
	}
}
