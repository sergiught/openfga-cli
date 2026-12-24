package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
)

func twoAssertionModel() Model {
	m := newTestModel()
	m, _ = m.Update(assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}, Expectation: true},
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:bob", Relation: "viewer", Object: "document:roadmap"}, Expectation: false},
	}})
	return m.(Model)
}

// Assertions enter runs the check in place and never leaves the section.
func TestAssertEnterRunsInline(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter")) // descend into the panel
	before := m.(Model)

	m, _ = m.Update(key("enter")) // run
	if got := m.(Model).section; got != secAssertions {
		t.Fatalf("enter must stay on Assertions, got section %d", got)
	}

	m, _ = m.Update(assertOneMsg{idx: 0, result: assertResult{ran: true, expected: false, got: true, pass: false}})
	mm := m.(Model)
	if mm.section != secAssertions {
		t.Fatalf("section changed to %d", mm.section)
	}
	body := stripANSIView(mm.viewString())
	if !strings.Contains(body, "FAIL: expected deny, got allow") || !strings.Contains(body, "FAIL") {
		t.Fatalf("view must show the verdict against the expectation with a FAIL word; got:\n%s", body)
	}
	if mm.hasResult != before.hasResult || mm.result.ok != before.result.ok || mm.result.badge != before.result.badge {
		t.Fatal("an inline run must not touch the Tuple Queries result")
	}
}

// w opens the resolution tree and esc / w close it back to the same row.
func TestAssertWExplainsAndReturns(t *testing.T) {
	for _, closeKey := range []string{"esc", "w", "q"} {
		var m tea.Model = twoAssertionModel()
		m, _ = m.Update(key("7"))
		m, _ = m.Update(key("enter"))
		m, _ = m.Update(key("down")) // select row 1
		m, _ = m.Update(key("w"))
		if got := m.(Model).section; got != secQuery {
			t.Fatalf("%s: w must open the tree in Tuple Queries, got %d", closeKey, got)
		}
		m, _ = m.Update(assertOneMsg{idx: 1, result: assertResult{ran: true, expected: true, got: true, pass: true}})
		m, _ = m.Update(resolutionMsg{})
		if !m.(Model).showRes {
			t.Fatalf("%s: tree must be showing", closeKey)
		}
		m, _ = m.Update(key(closeKey))
		mm := m.(Model)
		if mm.section != secAssertions || mm.showRes {
			t.Fatalf("%s: closing must return to Assertions, got section %d showRes %v", closeKey, mm.section, mm.showRes)
		}
		if it, ok := mm.assertionsList.Selected(); !ok || it.Index != 1 {
			t.Fatalf("%s: same row must stay selected", closeKey)
		}
	}
}

// A tree opened from Tuple Queries still closes into Tuple Queries, even
// after an earlier w from Assertions.
func TestQueryTreeStillClosesInQuery(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("w"))
	m, _ = m.Update(resolutionMsg{})
	m, _ = m.Update(key("esc")) // back on Assertions
	mm := m.(Model)
	mm.section = secQuery
	mm.hasResult = true
	mm.result.badge = true
	m = mm
	m, _ = m.Update(key("w"))
	m, _ = m.Update(resolutionMsg{})
	m, _ = m.Update(key("esc"))
	if got := m.(Model).section; got != secQuery {
		t.Fatalf("tree opened from Tuple Queries must close in Tuple Queries, got %d", got)
	}
}

// Regression: a tree opened by Assertions w must not drag the user back to
// Assertions when a later tree opened from Tuple Queries (w) is closed.
func TestAssertTreeFlagClearedOnLeave(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("w"))
	m, _ = m.Update(resolutionMsg{}) // tree open from Assertions
	m, _ = m.Update(key("6"))        // leave via digit without closing
	mm := m.(Model)
	mm.hasResult = true
	mm.result.badge = true
	mm.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m = mm
	m, _ = m.Update(queryResultMsg{badge: true, ok: true, vals: [3]string{"user:anne", "viewer", "document:roadmap"}, mode: "check"})
	m, _ = m.Update(key("w"))
	m, _ = m.Update(resolutionMsg{})
	m, _ = m.Update(key("esc"))
	if got := m.(Model).section; got != secQuery {
		t.Fatalf("must end in Tuple Queries, got section %d", got)
	}
}

// An inline run's late assertOneMsg must not overwrite the w run's result.
func TestAssertInlineThenWResultOnlyFromW(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("enter")) // inline run (gen N)
	inlineGen := m.(Model).assertGen
	m, _ = m.Update(key("w")) // explain run (gen N+1)
	m, _ = m.Update(assertOneMsg{gen: m.(Model).assertGen, idx: 0, result: assertResult{ran: true, expected: true, got: true, pass: true}})
	m, _ = m.Update(assertOneMsg{gen: inlineGen, idx: 0, result: assertResult{ran: true, expected: true, got: false, pass: false}})
	mm := m.(Model)
	if !mm.hasResult || !mm.result.ok {
		t.Fatalf("result must reflect the w run only (allowed); hasResult=%v ok=%v", mm.hasResult, mm.result.ok)
	}
}

// A query still in flight when the user presses w in Assertions is superseded:
// its result must not close the tree or overwrite the seeded result.
func TestAssertWDropsInFlightQueryResult(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter"))
	inFlight := m.(Model).queryGen
	m, _ = m.Update(key("w"))
	m, _ = m.Update(queryResultMsg{gen: inFlight, mode: "check", badge: true, ok: true, vals: [3]string{"user:x", "r", "o:y"}})
	mm := m.(Model)
	if mm.result.vals[0] == "user:x" || mm.status == "query complete" {
		t.Fatalf("a stale query result overwrote the assertion's result: %+v status %q", mm.result, mm.status)
	}
	if !mm.resFromAssert {
		t.Fatal("the stale query result cleared the way back to Assertions")
	}
}
