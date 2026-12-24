package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
)

const (
	droppedNote = "The tuples changed, so the last answer is gone"
	askAgain    = "ctrl+s asks again"
)

// answeredModel is Tuple Queries at w x h holding a check answer with its Why
// tree open, a list-objects answer parked in its own mode and a passed
// assertion run.
func answeredModel(t *testing.T, w, h int) Model {
	t.Helper()
	m := whyModel(t)
	m = deliver(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m = deliver(t, m, queryResultMsg{mode: "list-objects", vals: [3]string{"user:anne", "viewer", "document"}, lines: []string{"document:roadmap"}})
	m.assertions = []openfga.Assertion{{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}, Expectation: true}}
	m.assertOrder, m.assertModelID, m.assertionsLoaded = m.assertions, m.modelID, true
	m = deliver(t, m, assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, results: []assertResult{{ran: true, pass: true, got: true}}, passed: 1, total: 1})
	m = deliver(t, m, key("ctrl+w"))
	m = deliver(t, m, treeReply(m))
	if !m.showRes || !m.hasResult || !m.modeKept[1].has || len(m.assertResults) == 0 || len(m.history) != 2 {
		t.Fatalf("setup: showRes=%v hasResult=%v parked=%v results=%d history=%d",
			m.showRes, m.hasResult, m.modeKept[1].has, len(m.assertResults), len(m.history))
	}
	return m
}

func deliver(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	m, _ = send(t, m, msg)
	return m
}

func tupleReply(m Model, deleted bool, err error) tupleWrittenMsg {
	return tupleWrittenMsg{
		origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen),
		label:  "user:anne viewer document:roadmap", deleted: deleted, err: err,
	}
}

func TestTupleWriteDropsAnswers(t *testing.T) {
	for name, deleted := range map[string]bool{"write": false, "delete": true} {
		t.Run(name, func(t *testing.T) {
			m := answeredModel(t, 140, 38)
			fields := m.qform.Values()
			m = deliver(t, m, tupleReply(m, deleted, nil))

			if m.hasResult || m.showRes || m.resTree != nil {
				t.Fatalf("answer still held: hasResult=%v showRes=%v tree=%v", m.hasResult, m.showRes, m.resTree)
			}
			for i, k := range m.modeKept {
				if k.has || k.tree != nil {
					t.Fatalf("mode %s still holds an answer", queryModes[i])
				}
			}
			if m.assertResults != nil || m.assertSummary != "" {
				t.Fatalf("assertion results still held: %v %q", m.assertResults, m.assertSummary)
			}
			if got := m.qform.Values(); strings.Join(got, "|") != strings.Join(fields, "|") {
				t.Fatalf("fields = %q, want %q", got, fields)
			}
			checkFrame(t, m, 140, 38, droppedNote, askAgain, "user:anne", "document:roadmap")
			for _, gone := range []string{"ALLOWED", "a assert", "y copy", "Resolution"} {
				if v := plainView(m); strings.Contains(v, gone) {
					t.Fatalf("%q still on screen:\n%s", gone, v)
				}
			}
			m = deliver(t, m, key("tab"))
			checkFrame(t, m, 140, 38, "list-objects", droppedNote)
			m = deliver(t, m, key("7"))
			for _, gone := range []string{"PASS", "passed"} {
				if v := plainView(m); strings.Contains(v, gone) {
					t.Fatalf("%q still in Assertions:\n%s", gone, v)
				}
			}
		})
	}
}

// The note stands where the answer would, in one column and two, and keeps the
// frame its size down to the smallest terminal.
func TestDroppedNoteAtEverySize(t *testing.T) {
	for _, size := range [][2]int{{180, 50}, {100, 30}, {80, 24}, {60, 20}, {40, 10}} {
		w, h := size[0], size[1]
		m := answeredModel(t, w, h)
		m = deliver(t, m, tupleReply(m, false, nil))
		checkFrame(t, m, w, h)
		// The body, so that a toast lying over it does not count.
		body := strings.Join(strings.Fields(ansi.Strip(m.queryBody())), " ")
		if !strings.Contains(body, "tuples changed") || h >= 20 && !strings.Contains(body, "asks again") {
			t.Errorf("%dx%d: note cut:\n%s", w, h, body)
		}
	}
}

func TestFailedTupleWriteKeepsAnswers(t *testing.T) {
	m := answeredModel(t, 140, 38)
	m = deliver(t, m, tupleReply(m, true, errors.New("boom")))
	if !m.hasResult || !m.showRes || !m.modeKept[1].has || len(m.assertResults) != 1 || m.history[0].stale {
		t.Fatalf("a failed write dropped answers: hasResult=%v showRes=%v parked=%v results=%d",
			m.hasResult, m.showRes, m.modeKept[1].has, len(m.assertResults))
	}
}

func TestAnswerInFlightDuringATupleWriteIsIgnored(t *testing.T) {
	t.Run("query", func(t *testing.T) {
		m := submitQuery(queryAt(t, 140, 38, false, "user:anne", "viewer", "document:roadmap"))
		gen := m.queryGen
		m = deliver(t, m, tupleReply(m, false, nil))
		loads := m.pendingLoads
		m = deliver(t, m, queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: gen, mode: "check", badge: true, ok: true, vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
		if m.hasResult || m.queryPendingGen != 0 || len(m.history) != 0 {
			t.Fatalf("late answer taken: hasResult=%v pending=%d", m.hasResult, m.queryPendingGen)
		}
		if m.pendingLoads != loads-1 {
			t.Fatalf("pendingLoads = %d, want %d", m.pendingLoads, loads-1)
		}
		checkFrame(t, m, 140, 38, droppedNote)
	})
	t.Run("assertions", func(t *testing.T) {
		m := answeredModel(t, 140, 38)
		gen := m.assertGen
		m = deliver(t, m, tupleReply(m, false, nil))
		res := assertResult{ran: true, pass: true, got: true}
		m = deliver(t, m, assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: gen, results: []assertResult{res}, passed: 1, total: 1})
		m = deliver(t, m, assertOneMsg{storeID: m.storeID, modelID: m.assertModelID, gen: gen, result: res})
		if m.assertResults != nil || m.assertSummary != "" || m.hasResult {
			t.Fatalf("late verdicts taken: %v %q", m.assertResults, m.assertSummary)
		}
	})
}

func TestRecentMarksGoGreyAfterATupleChange(t *testing.T) {
	m := answeredModel(t, 140, 38)
	var fresh []string
	for _, h := range m.history {
		fresh = append(fresh, h.mark())
	}
	m = deliver(t, m, tupleReply(m, false, nil))
	if len(m.history) != len(fresh) {
		t.Fatalf("recent questions lost: %d, want %d", len(m.history), len(fresh))
	}
	for i, h := range m.history {
		if !h.stale || h.mark() == fresh[i] {
			t.Fatalf("mark %d not greyed: %q", i, h.mark())
		}
	}
}

func TestNewAnswerClearsTheNote(t *testing.T) {
	dropped := func(t *testing.T) Model {
		m := answeredModel(t, 140, 38)
		m = deliver(t, m, tupleReply(m, false, nil))
		if !strings.Contains(plainView(m), droppedNote) {
			t.Fatalf("no note to clear:\n%s", plainView(m))
		}
		return m
	}
	gone := func(t *testing.T, m Model) {
		t.Helper()
		if m.answersDropped || strings.Contains(plainView(m), droppedNote) {
			t.Fatalf("note still there:\n%s", plainView(m))
		}
	}
	t.Run("answer", func(t *testing.T) {
		m := dropped(t)
		m = deliver(t, m, queryResultMsg{mode: "list-users", vals: [3]string{"user", "viewer", "document:roadmap"}})
		gone(t, m)
		if m.history[0].stale {
			t.Fatal("the new answer's mark is grey")
		}
	})
	t.Run("store switch", func(t *testing.T) {
		m := dropped(t)
		m.selectStore(openfga.Store{ID: "other", Name: "other"})
		gone(t, m)
	})
	t.Run("model switch", func(t *testing.T) {
		m := dropped(t)
		m.clearResourcePending()
		gone(t, m)
	})
}

// A write with no answer to lose says nothing about one.
func TestTupleWriteWithoutAnswersHasNoNote(t *testing.T) {
	m := queryAt(t, 140, 38, false, "user:anne", "viewer", "document:roadmap")
	m = deliver(t, m, tupleReply(m, false, nil))
	if m.answersDropped || strings.Contains(plainView(m), droppedNote) {
		t.Fatalf("note shown with nothing dropped:\n%s", plainView(m))
	}
}
