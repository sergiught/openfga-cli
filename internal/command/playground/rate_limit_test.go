package playground

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
)

// limitedModel is a model with no load in flight but the tuples', an empty
// Tuples section, a recorder, and a clock the test moves.
func limitedModel(t *testing.T, width, height int) (Model, *time.Time) {
	t.Helper()
	m := newLoadServer(t).model(t, width, height)
	m.recorder = apilog.NewRecorder(5)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	m.clock.SetNow(func() time.Time { return now })
	m.section = secTuples
	m.beginLoad()
	return m, &now
}

// attempt records one attempt and lets the program hear of it.
func attempt(t *testing.T, m Model, e apilog.Entry) (Model, tea.Cmd) {
	t.Helper()
	if e.URL == "" {
		e.URL = m.activeAPIURL() + "/stores"
	}
	m.recorder.Add(e)
	tm, cmd := m.Update(apiLogMsg{})
	return tm.(Model), cmd
}

func tooMany(retryAfter string) apilog.Entry {
	e := apilog.Entry{Status: http.StatusTooManyRequests, RespHeaders: http.Header{}}
	if retryAfter != "" {
		e.RespHeaders.Set("Retry-After", retryAfter)
	}
	return e
}

func pill(m Model) string {
	_, label := m.connState()
	return label
}

func TestRateLimitIsShown(t *testing.T) {
	const bare = "rate limited, trying again"
	wantLine := func(t *testing.T, m Model, want string) {
		t.Helper()
		if got := bodyText(m); !strings.HasSuffix(got, " "+want) {
			t.Errorf("loading line = %q, want it to end %q", got, want)
		}
	}

	t.Run("retry-after", func(t *testing.T) {
		m, now := limitedModel(t, 110, 32)
		m, cmd := attempt(t, m, tooMany("30"))
		if got := pill(m); got != "rate limited" {
			t.Errorf("pill = %q", got)
		}
		wantLine(t, m, bare+" in 30 s")
		if cmd == nil {
			t.Fatal("nothing redraws the countdown")
		}
		*now = now.Add(12 * time.Second)
		wantLine(t, m, bare+" in 18 s")
		*now = now.Add(20 * time.Second)
		wantLine(t, m, bare)
		if pill(m) != "rate limited" {
			t.Errorf("the pill gave up with the countdown: %q", pill(m))
		}
	})
	for name, header := range map[string]struct{ value, want string }{
		"capped":     {"60", bare + " in 30 s"},
		"date":       {"Fri, 02 Jan 2026 03:04:15 GMT", bare + " in 10 s"},
		"no header":  {"", bare},
		"not a time": {"soon", bare},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := limitedModel(t, 110, 32)
			m, _ = attempt(t, m, tooMany(header.value))
			wantLine(t, m, header.want)
		})
	}
	t.Run("ahead of every other state", func(t *testing.T) {
		m, _ := limitedModel(t, 110, 32)
		m.heard(&url.Error{Op: "Get", URL: "http://x", Err: errors.New("refused")})
		m, _ = attempt(t, m, tooMany("30"))
		if got := pill(m); got != "rate limited" {
			t.Errorf("pill = %q", got)
		}
	})
	// The load's end is newer news than the 429 before it.
	gone := &url.Error{Op: "Get", URL: "http://x", Err: &net.OpError{Op: "dial", Err: errors.New("connection refused")}}
	for name, end := range map[string]func(m Model) tea.Msg{
		"a load": func(m Model) tea.Msg {
			return tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, err: gone}
		},
		"a question": func(m Model) tea.Msg {
			return queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: m.queryGen, mode: "check", err: gone}
		},
	} {
		t.Run("the server goes away, told by "+name, func(t *testing.T) {
			m, _ := limitedModel(t, 110, 32)
			m, _ = attempt(t, m, tooMany("30"))
			// One attempt without an answer may yet be repeated.
			m, _ = attempt(t, m, apilog.Entry{Err: gone.Error()})
			if got := pill(m); got != "rate limited" {
				t.Fatalf("pill = %q after one failed attempt", got)
			}
			tm, _ := m.Update(end(m))
			m = tm.(Model)
			if got := pill(m); got != "connection lost" {
				t.Errorf("pill = %q", got)
			}
			m.beginLoad()
			m.tuples = nil
			if got := ansi.Strip(m.viewString()); strings.Contains(got, "rate limited") {
				t.Errorf("rate words left:\n%s", got)
			}
			m, _ = attempt(t, m, tooMany("30"))
			if got := pill(m); got != "rate limited" {
				t.Errorf("pill = %q after a new 429", got)
			}
		})
	}
	t.Run("only the API's answers count", func(t *testing.T) {
		m, _ := limitedModel(t, 110, 32)
		other := tooMany("30")
		other.URL = "https://token.example/oauth/token"
		m, _ = attempt(t, m, other)
		m, _ = attempt(t, m, apilog.Entry{Err: "context canceled"})
		if got := pill(m); got == "rate limited" {
			t.Fatalf("pill = %q before any 429 of the API", got)
		}
		m, _ = attempt(t, m, tooMany("30"))
		m, _ = attempt(t, m, apilog.Entry{Err: "context canceled"})
		m, _ = attempt(t, m, apilog.Entry{Status: http.StatusOK, URL: "https://token.example/oauth/token"})
		if got := pill(m); got != "rate limited" {
			t.Errorf("pill = %q", got)
		}
		m, _ = attempt(t, m, apilog.Entry{Status: http.StatusNotFound})
		if got := pill(m); got == "rate limited" {
			t.Error("another answer should clear the limit")
		}
		wantLine(t, m, "loading tuples…")
	})
	t.Run("answers that arrive together", func(t *testing.T) {
		m, _ := limitedModel(t, 110, 32)
		m.recorder.Add(apilog.Entry{Status: http.StatusOK, URL: m.activeAPIURL()})
		m, _ = attempt(t, m, tooMany("30"))
		m.recorder.Add(tooMany("30"))
		m, _ = attempt(t, m, apilog.Entry{Status: http.StatusOK})
		if got := pill(m); got == "rate limited" {
			t.Error("the last answer was not a 429")
		}
	})
	for name, leave := range map[string]func(t *testing.T, m *Model){
		"store switch": func(t *testing.T, m *Model) {
			m.selectStore(openfga.Store{ID: "01BRZ3NDEKTSV4RRFFQ69G5FAV", Name: "b"})
		},
		"profile switch": func(t *testing.T, m *Model) {
			m.activateResolved(config.Resolved{Profile: "p", APIURL: m.apiURL}, m.client, "switched")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := limitedModel(t, 110, 32)
			m, _ = attempt(t, m, tooMany("30"))
			leave(t, &m)
			if got := pill(m); got == "rate limited" {
				t.Error("the limit survived the switch")
			}
			// Hearing of an attempt that says nothing must not read the old 429 again.
			m, _ = attempt(t, m, apilog.Entry{Err: "context canceled"})
			if got := pill(m); got == "rate limited" {
				t.Error("the old 429 came back")
			}
		})
	}
}

func TestRateLimitTicksOnlyWhileCountingDown(t *testing.T) {
	m, now := limitedModel(t, 110, 32)
	m, cmd := attempt(t, m, tooMany("2"))
	if cmd == nil {
		t.Fatal("no tick")
	}
	// A second 429 joins the tick already running.
	m, cmd = attempt(t, m, tooMany("2"))
	if cmd != nil {
		t.Error("a second chain of ticks")
	}
	*now = now.Add(time.Second)
	tm, cmd := m.Update(rateTickMsg{})
	if cmd == nil {
		t.Fatal("the countdown stopped early")
	}
	*now = now.Add(time.Second)
	if _, cmd = tm.Update(rateTickMsg{}); cmd != nil {
		t.Error("still ticking after the countdown")
	}
}

func TestEveryLoadingLineSaysRateLimited(t *testing.T) {
	const want = "rate limited, trying again in 30 s"
	lines := map[string]func(m *Model) string{
		"stores":     func(m *Model) string { m.section = secStores; return m.sectionBody() },
		"model":      func(m *Model) string { m.section = secModel; return m.sectionBody() },
		"tuples":     func(m *Model) string { m.section = secTuples; return m.sectionBody() },
		"changes":    func(m *Model) string { m.section = secChanges; return m.sectionBody() },
		"assertions": func(m *Model) string { m.section = secAssertions; return m.sectionBody() },
		"models": func(m *Model) string {
			m.section, m.modelPicking = secModel, true
			_, body := m.dialogContent()
			return body
		},
		"query": func(m *Model) string {
			m.section, m.queryPendingGen = secQuery, m.queryGen
			return m.sectionBody()
		},
		"footer": func(m *Model) string {
			m.mutationStatus = "writing tuple…"
			return m.viewString()
		},
	}
	for name, line := range lines {
		t.Run(name, func(t *testing.T) {
			m, _ := limitedModel(t, 110, 32)
			m, _ = attempt(t, m, tooMany("30"))
			if got := ansi.Strip(line(&m)); !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		})
	}
}

func TestRateLimitFitsSmallScreens(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {60, 16}, {80, 24}} {
		for _, sec := range []section{secStores, secModel, secTuples, secChanges, secQuery, secAssertions} {
			m, _ := limitedModel(t, size[0], size[1])
			m, _ = attempt(t, m, tooMany("30"))
			m.section = sec
			if sec == secQuery {
				m.queryPendingGen = m.queryGen
			}
			lines := strings.Split(ansi.Strip(m.viewString()), "\n")
			if len(lines) > size[1] {
				t.Errorf("%v %s: %d rows", size, sectionNames[sec], len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%v %s: row too wide %q", size, sectionNames[sec], l)
				}
			}
			if view := strings.Join(lines, "\n"); !strings.Contains(view, "rate limited") {
				t.Errorf("%v %s: nothing says the server is limiting us:\n%s", size, sectionNames[sec], view)
			}
		}
	}
}

// pressR presses r and reports whether it started a load.
func pressR(t *testing.T, m Model) (Model, bool) {
	t.Helper()
	before := m.pendingLoads
	tm, cmd := m.Update(key("r"))
	got := tm.(Model)
	switch got.pendingLoads - before {
	case 0:
		if cmd != nil {
			t.Error("r returned a command without a load")
		}
		return got, false
	case 1:
		return got, true
	}
	t.Fatalf("r started %d loads", got.pendingLoads-before)
	return got, false
}

func TestReloadWaitsForTheRunningOne(t *testing.T) {
	gens := func(m Model) [5]int {
		return [5]int{m.storesGen, m.modelGen, m.tuplesGen, m.changesGen, m.assertLoadGen}
	}
	for _, c := range loadedSections {
		t.Run(c.what, func(t *testing.T) {
			s := newLoadServer(t)
			m := reload(t, s.model(t, 110, 32), c.sec) // the first load has landed

			m, ok := pressR(t, m)
			if !ok {
				t.Fatal("r did nothing with no load running")
			}
			was := gens(m)
			m, ok = pressR(t, m)
			if ok || gens(m) != was {
				t.Fatalf("a second r while loading: sent=%v gens %v -> %v", ok, was, gens(m))
			}
			m = reload(t, m, c.sec)
			if m, ok = pressR(t, m); !ok {
				t.Fatal("r did nothing after the load finished")
			}
			s.mode.Store("403")
			m = reload(t, m, c.sec)
			if _, ok = pressR(t, m); !ok {
				t.Fatal("r did nothing after a failed load")
			}
		})
	}
}

func TestAReplacedLoadDoesNotBlockReload(t *testing.T) {
	for _, c := range loadedSections {
		if c.sec == secStores {
			continue
		}
		// The new store's load is the one r waits for.
		t.Run("store switch/"+c.what, func(t *testing.T) {
			s := newLoadServer(t)
			m := reload(t, s.model(t, 110, 32), c.sec)
			m, _ = pressR(t, m)
			m.selectStore(openfga.Store{ID: "01BRZ3NDEKTSV4RRFFQ69G5FAV", Name: "b"})
			m.section = c.sec
			m, ok := pressR(t, m)
			if ok {
				t.Fatal("r doubled the load the switch started")
			}
			m = reload(t, m, c.sec)
			if _, ok = pressR(t, m); !ok {
				t.Fatal("r is still blocked")
			}
		})
	}
	t.Run("a write drops the changes search", func(t *testing.T) {
		s := newLoadServer(t)
		m := reload(t, s.model(t, 110, 32), secChanges)
		m, _ = pressR(t, m)
		// Away from Changes: on screen, the write reads the log again itself.
		m.section = secTuples
		tm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen)})
		m = tm.(Model)
		m.section = secChanges
		if _, ok := pressR(t, m); !ok {
			t.Fatal("r is still blocked")
		}
		m.section = secTuples
		if _, ok := pressR(t, m); ok {
			t.Fatal("r doubled the reload after the write")
		}
	})
	t.Run("a newer model lands while on Assertions", func(t *testing.T) {
		s := newLoadServer(t)
		m := s.model(t, 110, 32)
		land := func(id string) {
			t.Helper()
			tm, _ := m.Update(modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: id})
			m = tm.(Model)
		}
		land("01ARZ3NDEKTSV4RRFFQ69G5FAV")
		m = reload(t, m, secAssertions)
		land("01BRZ3NDEKTSV4RRFFQ69G5FAV") // sends that model's assertions
		if _, ok := pressR(t, m); ok {
			t.Fatal("r doubled the load of the new model's assertions")
		}
		m = reload(t, m, secAssertions)
		if _, ok := pressR(t, m); !ok {
			t.Fatal("r is still blocked")
		}
	})
	t.Run("a model switch replaces the assertions", func(t *testing.T) {
		s := newLoadServer(t)
		m := reload(t, s.model(t, 110, 32), secAssertions)
		m.modelID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		m, _ = pressR(t, m)
		m.modelID = "01BRZ3NDEKTSV4RRFFQ69G5FAV"
		if _, ok := pressR(t, m); !ok {
			t.Fatal("r is still blocked")
		}
	})
}
