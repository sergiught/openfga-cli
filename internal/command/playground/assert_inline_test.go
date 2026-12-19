package playground

import (
	"strings"
	"testing"
)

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
	if !strings.Contains(body, "expected deny, got allow") || !strings.Contains(body, "FAIL") {
		t.Fatalf("view must show the verdict against the expectation with a FAIL word; got:\n%s", body)
	}
	if mm.hasResult != before.hasResult || mm.result.ok != before.result.ok || mm.result.badge != before.result.badge {
		t.Fatal("an inline run must not touch the Tuple Queries result")
	}
}

// w opens the resolution tree and esc / w close it back to the same row.
func TestAssertWExplainsAndReturns(t *testing.T) {
	for _, closeKey := range []string{"esc", "w", "q"} {
		m := newTestModel()
		m, _ = m.Update(key("7"))
		m, _ = m.Update(key("enter"))
		m, _ = m.Update(key("w"))
		if got := m.(Model).section; got != secQuery {
			t.Fatalf("%s: w must open the tree in Tuple Queries, got %d", closeKey, got)
		}
		m, _ = m.Update(assertOneMsg{idx: 0, result: assertResult{ran: true, expected: true, got: true, pass: true}})
		m, _ = m.Update(resolutionMsg{})
		if !m.(Model).showRes {
			t.Fatalf("%s: tree must be showing", closeKey)
		}
		m, _ = m.Update(key(closeKey))
		mm := m.(Model)
		if mm.section != secAssertions || mm.showRes {
			t.Fatalf("%s: closing must return to Assertions, got section %d showRes %v", closeKey, mm.section, mm.showRes)
		}
		if it, ok := mm.assertionsList.Selected(); !ok || it.Index != 0 {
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
