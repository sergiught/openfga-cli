package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// whyModel is Tuple Queries at 80x24 holding a check result, form focused.
func whyModel(t *testing.T) Model {
	t.Helper()
	m := queryAt(t, 80, 24, false, "user:anne", "viewer", "document:roadmap")
	tm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, ms: 3})
	return tm.(Model)
}

// afterRun is m as running its query leaves it: in the panel, with no caret.
func afterRun(m Model) Model {
	m.focus = shell.FocusPanel
	m.leaveFields()
	return m
}

func treeReply(m Model) resolutionMsg {
	return resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: &fga.ResNode{Name: "TREEROOT#viewer", Granted: true}}
}

func TestWhyTreeWaitsWhileEditing(t *testing.T) {
	m := whyModel(t)
	tm, _ := afterRun(m).Update(key("w"))
	tm, _ = tm.Update(key("enter")) // edit again before the reply
	m = tm.(Model)
	if !m.editing {
		t.Fatal("enter did not resume editing")
	}
	tm, _ = m.Update(treeReply(m))
	m = tm.(Model)
	if m.showRes {
		t.Fatal("tree opened over a focused form")
	}
	if v := plainView(m); strings.Contains(v, "Resolution") {
		t.Fatalf("tree painted over the form:\n%s", v)
	}
	before := m.qform.Values()[0]
	tm, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = tm.(Model)
	if got := m.qform.Values()[0]; got == before || !strings.Contains(got, "x") {
		t.Fatalf("typing did not reach the visible field: %q -> %q", before, got)
	}
	tm, _ = m.Update(key("esc"))
	m = tm.(Model)
	if !m.showRes || !strings.Contains(plainView(m), "Resolution") {
		t.Fatalf("tree not shown after esc:\n%s", plainView(m))
	}
}

func TestWhyTreeKeptAcrossSectionSwitch(t *testing.T) {
	m := whyModel(t)
	tm, _ := m.Update(key("ctrl+w"))
	tm, _ = tm.Update(key("esc")) // leave to the sidebar
	tm, _ = tm.Update(key("1"))
	m = tm.(Model)
	tm, _ = m.Update(treeReply(m))
	m = tm.(Model)
	if m.showRes {
		t.Fatal("tree opened in another section")
	}
	tm, _ = m.Update(key("6"))
	m = tm.(Model)
	if m.editing {
		t.Fatal("a digit jump must not start editing")
	}
	if !m.showRes || !strings.Contains(plainView(m), "Resolution") {
		t.Fatalf("tree lost across the section switch:\n%s", plainView(m))
	}
}

func TestParkedTreeNotRestoredOverForm(t *testing.T) {
	m := whyModel(t)
	tm, _ := afterRun(m).Update(key("w"))
	m = tm.(Model)
	tm, _ = m.Update(key("enter"))
	m = tm.(Model)
	tm, _ = m.Update(treeReply(m))
	tm, _ = tm.Update(key("tab")) // another mode, form focused
	tm, _ = tm.Update(key("shift+tab"))
	m = tm.(Model)
	if !m.editing || m.showRes {
		t.Fatalf("editing=%v showRes=%v: tree restored over the form", m.editing, m.showRes)
	}
	if strings.Contains(plainView(m), "Resolution") {
		t.Fatal("tree painted over the form")
	}
	tm, _ = m.Update(key("esc"))
	if m = tm.(Model); !m.showRes {
		t.Fatal("tree not shown once the form lost focus")
	}
}

func TestWhyHintOnlyAfterACheckResult(t *testing.T) {
	m := queryAt(t, 85, 24, false, "user:anne", "viewer", "document:roadmap")
	hint := func(m Model) string { return strings.Join(offered(m), " | ") }
	if h := hint(m); strings.Contains(h, "why") {
		t.Fatalf("why offered before any check: %s", h)
	}
	tm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", ms: 3,
		vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
	m = tm.(Model)
	if h := hint(m); !strings.Contains(h, "ctrl+w why") {
		t.Fatalf("editing hint lacks ctrl+w why: %s", h)
	}
	m.editing = false
	m.qform.Blur()
	if h := hint(m); !strings.Contains(h, "w why") {
		t.Fatalf("panel hint lacks w why: %s", h)
	}
	m.cycleQueryMode(1) // list-objects
	m.editing = true
	tm, _ = m.Update(queryResultMsg{mode: "list-objects", ms: 3})
	m = tm.(Model)
	if h := hint(m); strings.Contains(h, "why") {
		t.Fatalf("why offered in a list mode: %s", h)
	}
}

func TestQueryTabsAndRunHintAt41x10(t *testing.T) {
	for _, off := range []bool{false, true} {
		if off {
			icons.Apply(icons.ModeOff)
			t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
		}
		m := queryAt(t, 41, 10, false)
		m.cycleQueryMode(1)
		values := m.qform.Values()
		copy(values, []string{"user:anne", "viewer", "document"})
		m.qform.SetValues(values)
		v := plainView(m)
		if !strings.Contains(v, queryModes[1]) {
			t.Fatalf("active mode name cut:\n%s", v)
		}
		cue := "‹"
		if off {
			cue = "<"
		}
		if !strings.Contains(v, cue) {
			t.Fatalf("no narrow-width cue %q:\n%s", cue, v)
		}
		lines := strings.Split(v, "\n")
		status := lines[len(lines)-1]
		run, esc := strings.Index(status, "run"), strings.Index(status, "esc")
		if run < 0 || esc < 0 || run > esc {
			t.Fatalf("status lacks run before esc: %q", status)
		}
		checkFrame(t, m, 41, 10)
	}
}

// Enter that only advances onto a field with a bad value is not a submit: the
// result panel must not turn into "query failed". (Focusing a field clears its
// own error, so this pins the gate rather than a reproducible stale error.)
func TestEnterAdvancingOntoErroredFieldKeepsResultPanel(t *testing.T) {
	m := queryAt(t, 80, 24, false, "nocolon", "viewer", "alsobad")
	m = submitQuery(m) // blocked: user and object are flagged, focus on user
	if m.qform.FocusedError() == "" || m.status != "query failed" {
		t.Fatalf("setup: error %q status %q", m.qform.FocusedError(), m.status)
	}
	m.hasResult, m.result, m.status = false, queryResultMsg{}, ""
	values := m.qform.Values()
	values[0] = "" // with a part missing, enter only moves on
	m.qform.SetValues(values)
	m.qform.FocusIndex(1)
	tm, _ := m.Update(key("enter")) // relation -> object, whose value is still invalid
	m = tm.(Model)
	if m.qform.FocusedIndex() != 2 {
		t.Fatalf("setup: focus %d, want the object field", m.qform.FocusedIndex())
	}
	if m.hasResult || m.status == "query failed" {
		t.Fatalf("an advancing enter set the panel error: hasResult=%v status=%q", m.hasResult, m.status)
	}
}
