package playground

import (
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
)

// failedWith is the answer to a load, as it would be had it ended in err.
func failedWith(msg tea.Msg, err error) tea.Msg {
	switch msg := msg.(type) {
	case storesLoadedMsg:
		msg.err = err
		return msg
	case modelLoadedMsg:
		msg.err = err
		return msg
	case tuplesLoadedMsg:
		msg.err = err
		return msg
	case changesLoadedMsg:
		msg.err = err
		return msg
	case assertionsLoadedMsg:
		msg.err = err
		return msg
	}
	return msg
}

// A server that goes away, or is still warming up, while what failed is loaded
// again is a new outage.
func TestAnOutageThatStartsWhileHealingIsHealedToo(t *testing.T) {
	status := func(code int) error {
		return &openfga.ErrorResponse{Response: &http.Response{StatusCode: code}, Code: "c", Message: "not yet"}
	}
	for name, c := range map[string]struct {
		err  error
		some int // how many of the loads fail, the first ones
	}{
		"gone":                  {netErr("dial"), 4},
		"gone and back at once": {netErr("read"), 1},
		"502":                   {status(http.StatusBadGateway), 4},
		"503":                   {status(http.StatusServiceUnavailable), 1},
		"504":                   {status(http.StatusGatewayTimeout), 4},
	} {
		t.Run(name, func(t *testing.T) {
			s := newLoadServer(t)
			m := failAll(t, s, s.model(t, 110, 32))
			s.mode.Store("ok")
			m, healed := feedLoad(m, loadCmd(m, secTuples)())
			if len(healed) != 4 {
				t.Fatalf("reloads = %d, want 4", len(healed))
			}
			for i, msg := range healed {
				if i < c.some {
					msg = failedWith(msg, c.err)
				}
				var more []tea.Msg
				if m, more = feedLoad(m, msg); len(more) != 0 {
					t.Errorf("a healed load started more: %T", more)
				}
			}
			m.section = secProfiles
			if got := screenText(m); !strings.Contains(got, "r try again") {
				t.Errorf("no way to try again: %s", got)
			}
			m.tuplesGen++
			_, loads := feedLoad(m, loadCmd(m, secTuples)())
			if len(loads) != c.some {
				t.Errorf("the next success loads %d sections, want %d", len(loads), c.some)
			}
		})
	}
}

// At 40 columns the status row has no room for how long it has waited, so the
// key says what it stops.
func TestANarrowFooterSaysWhatEscStops(t *testing.T) {
	for _, outage := range []bool{false, true} {
		s := newLoadServer(t)
		m := reload(t, s.model(t, 40, 24), secTuples)
		now := time.Now()
		m.clock.SetNow(func() time.Time { return now })
		tm, _ := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
		m = tm.(Model)
		m.outage = outage
		now = now.Add(8 * time.Second)
		if got := screenText(m); !strings.Contains(got, "esc stop waiting") {
			t.Errorf("outage %v: %s", outage, got)
		}
	}
}

func TestRFromAnotherSectionKeepsTheStoreRowChosen(t *testing.T) {
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	stores := []openfga.Store{{ID: loadStoreID, Name: "in use"}, {ID: "01ARZ3NDEKTSV4RRFFQ69G5FAW", Name: "other"}}
	m, _ = feedLoad(m, storesLoadedMsg{gen: m.storesGen, stores: stores})
	m.storesList.SelectID(stores[1].ID)
	m.section, m.outage = secQuery, true
	m.storesGen++
	m, _ = feedLoad(m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	m, _ = feedLoad(m, storesLoadedMsg{gen: m.storesGen, stores: stores})
	if it, ok := m.storesList.Selected(); !ok || it.ID != stores[1].ID {
		t.Errorf("row = %q", it.ID)
	}
}
