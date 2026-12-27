package playground

import (
	"errors"
	"image/color"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func TestInvalidFieldShowsItsErrorOnce(t *testing.T) {
	// 80x24 is the single column; 120x40 has the answer panel beside the form.
	for _, size := range []struct{ w, h int }{{80, 24}, {120, 40}} {
		blocked := func() (Model, string) {
			m := submitQuery(queryAt(t, size.w, size.h, false, "anne", "viewer", "document:roadmap"))
			msg := m.qform.FocusedError()
			if msg == "" {
				t.Fatalf("setup: the submit was not blocked\n%s", plainView(m))
			}
			return m, msg
		}
		once := func(when string, m tea.Model, msg string) {
			t.Helper()
			v := plainView(m.(Model))
			if n := strings.Count(v, msg); n != 1 {
				t.Errorf("%dx%d %s: %q shown %d times, want once\n%s", size.w, size.h, when, msg, n, v)
			}
		}
		press := func(m Model, keys ...string) tea.Model {
			var tm tea.Model = m
			for _, k := range keys {
				tm, _ = tm.Update(key(k))
			}
			return tm
		}

		m, msg := blocked()
		once("after the block", m, msg)
		for _, keys := range [][]string{{"tab"}, {"down"}, {"down", "down"}, {"down", "up"}, {"esc"}} {
			m, msg = blocked()
			once(strings.Join(keys, ","), press(m, keys...), msg)
		}

		// Editing the field ends the message everywhere.
		m, msg = blocked()
		tm := press(m, "x")
		got := tm.(Model)
		if v := plainView(got); strings.Contains(v, msg) || got.status == "query failed" {
			t.Errorf("%dx%d: stale error after typing, status %q\n%s", size.w, size.h, got.status, v)
		}
		if got.hasResult {
			t.Errorf("%dx%d: the panel still holds the edited field's error", size.w, size.h)
		}

		// A server's answer is shown whatever it says, and typing leaves it.
		m, msg = blocked()
		tm = press(m, "down", "up") // the field drops its own copy
		tm, _ = tm.Update(queryResultMsg{gen: tm.(Model).queryGen, mode: "check", vals: [3]string{"anne", "viewer", "document:roadmap"}, err: errors.New(msg)})
		once("server error", tm, "error: "+msg)
		got = tm.(Model)
		got.qform.FocusIndex(1)
		tm, _ = got.Update(key("x"))
		if !tm.(Model).hasResult {
			t.Errorf("%dx%d: typing cleared a server error", size.w, size.h)
		}

		// As is any other error that no field draws.
		m, _ = blocked()
		m.setQueryError("server said no")
		if v := plainView(m); !strings.Contains(v, "error: server said no") {
			t.Errorf("%dx%d: another error hidden\n%s", size.w, size.h, v)
		}
		if got := press(m, "x").(Model); !got.hasResult {
			t.Errorf("%dx%d: typing cleared an error that is not a field's", size.w, size.h)
		}
	}
}

// A rebuilt form has dropped its error, so the panel's copy is the only one.
func TestPanelKeepsTheErrorARebuiltFormDropped(t *testing.T) {
	m := submitQuery(queryAt(t, 120, 40, false, "anne", "viewer", "document:roadmap"))
	msg := m.qform.FocusedError()
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	got := tm.(Model)
	if n := strings.Count(plainView(got), msg); n != 1 {
		t.Errorf("%q shown %d times after a resize, want once\n%s", msg, n, plainView(got))
	}
}

// A field cuts a message wider than its row, so the panel has to keep it whole.
func TestCutFieldErrorStaysInThePanel(t *testing.T) {
	m := queryAt(t, 60, 40, true, "user:anne", "viewer", "document:roadmap", "true", "", "nonsense")
	m = submitQuery(m)
	msg := m.qform.FocusedError()
	if ansi.StringWidth(msg)+4 <= m.queryFormWidth() {
		t.Fatalf("setup: %q fits the field\n%s", msg, plainView(m))
	}
	if v := plainView(m); !strings.Contains(v, "error: ") {
		t.Errorf("a message the field cuts must stay whole in the panel\n%s", v)
	}
}

func TestTupleDialogsUsePartColours(t *testing.T) {
	parts := []struct {
		text string
		c    color.Color
	}{{"user:zed", style.TupleUser}, {"auditor", style.TupleRelation}, {"document:q3", style.TupleObject}}
	// raw is the dialog's own body: the list behind it colours tuples too.
	drawn := func(t *testing.T, name, raw string) {
		t.Helper()
		// A field stands on a surface of its own; only the text colour counts.
		raw = regexp.MustCompile(`\x1b\[48;2;[0-9;]+m`).ReplaceAllString(raw, "")
		raw = strings.ReplaceAll(raw, "\x1b[1;38;2;", "\x1b[38;2;") // nor does weight
		for _, p := range parts {
			// A text input draws its first character apart from the rest.
			on, _, _ := strings.Cut(viz.Fg(p.c, "|"), "|")
			split := on + p.text[:1] + "\x1b[m" + on + p.text[1:]
			if !strings.Contains(raw, on+p.text) && !strings.Contains(raw, split) {
				t.Errorf("%s: %q not drawn in its colour\n%q", name, p.text, raw)
			}
		}
	}

	m := newTestModel().(Model)
	tm, _ := m.Update(key("4"))
	tm, _ = tm.Update(tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: []openfga.Tuple{{Key: openfga.TupleKey{User: "user:zed", Relation: "auditor", Object: "document:q3",
		Condition: &openfga.RelationshipCondition{Name: "office_hours"}}}}})
	tm, _ = tm.Update(key("d"))
	got := tm.(Model)
	if got.confirm == nil {
		t.Fatal("setup: no delete-tuple dialog")
	}
	drawn(t, "delete tuple", got.confirmLead(got.confirm))
	if v := ansi.Strip(got.confirmLead(got.confirm)); !strings.Contains(v, "user:zed  auditor  document:q3 [office_hours]") {
		t.Errorf("delete tuple: the dialog lost part of the tuple\n%s", v)
	}

	m = newTestModel().(Model)
	tm, _ = m.Update(key("7"))
	tm, _ = tm.Update(assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:zed", Relation: "auditor", Object: "document:q3"}, Expectation: true},
	}})
	tm, _ = tm.Update(key("d"))
	got = tm.(Model)
	if got.confirm == nil {
		t.Fatal("setup: no delete-assertion dialog")
	}
	drawn(t, "delete assertion", got.confirmLead(got.confirm))

	for name, kind := range map[string]formKind{"write tuple": formWriteTuple, "tuple filter": formTupleFilter, "write assertion": formWriteAssertion} {
		nm, _ := newTestModel().(Model).enterForm(kind)
		got = nm.(Model)
		vals := got.form.Values()
		copy(vals, []string{"user:zed", "auditor", "document:q3"})
		got.form.SetValues(vals)
		// The focused field splits its text around the cursor.
		got.form.FocusIndex(len(vals) - 1)
		if kind == formTupleFilter {
			got.form.Blur()
		}
		drawn(t, name, got.form.View())
	}
}

func TestTestsHeadingCountsFilesBeforeARun(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secTestResults
	m.wb.workspace = &modeltest.Workspace{}
	m.wb.files = []*modeltest.TestFile{{Path: "a.test.yaml", Tests: []modeltest.Test{{Name: "t1"}}}}
	if got := m.headingCount(); got != "1 file · 1 test" {
		t.Errorf("before a run = %q, want 1 file · 1 test", got)
	}
	m.wb.results = []modeltest.TestResult{{Name: "a/t1", Passed: true}}
	if got := m.headingCount(); got != "1 file · 1 test" {
		t.Errorf("after a run = %q, want 1 file · 1 test", got)
	}
}
