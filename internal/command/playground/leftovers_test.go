package playground

import (
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func TestInvalidFieldShowsItsErrorOnce(t *testing.T) {
	// 80x24 is the single column; 120x40 has the answer panel beside the form.
	for _, size := range []struct{ w, h int }{{80, 24}, {120, 40}} {
		m := submitQuery(queryAt(t, size.w, size.h, false, "anne", "viewer", "document:roadmap"))
		msg := m.qform.FocusedError()
		if msg == "" {
			t.Fatalf("setup: the submit was not blocked\n%s", plainView(m))
		}
		if n := strings.Count(plainView(m), msg); n != 1 {
			t.Errorf("%dx%d: %q shown %d times while editing, want once\n%s", size.w, size.h, msg, n, plainView(m))
		}
		// Moving off the field and back clears its own copy: the panel's returns.
		tm, _ := m.Update(key("down"))
		tm, _ = tm.Update(key("up"))
		if v := plainView(tm.(Model)); !strings.Contains(v, "error: "+msg) {
			t.Errorf("%dx%d: message lost once the field stopped showing it\n%s", size.w, size.h, v)
		}
		tm, _ = m.Update(key("esc"))
		if v := plainView(tm.(Model)); !strings.Contains(v, "error: "+msg) {
			t.Errorf("%dx%d: panel lost the message after esc\n%s", size.w, size.h, v)
		}
		// Anything but the focused field's message stays in the panel.
		m.setQueryError("server said no")
		if v := plainView(m); !strings.Contains(v, "error: server said no") {
			t.Errorf("%dx%d: another error hidden while editing\n%s", size.w, size.h, v)
		}
	}
}

// A field cuts a message wider than its row, so the panel has to keep it whole.
func TestCutFieldErrorStaysInThePanel(t *testing.T) {
	m := queryAt(t, 120, 40, true, "user:anne", "viewer", "document:roadmap", "true", "", "nonsense")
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
	if v := ansi.Strip(got.confirmLead(got.confirm)); !strings.Contains(v, "user:zed auditor document:q3 [office_hours]?") {
		t.Errorf("delete tuple: the question lost part of the tuple\n%s", v)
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

func TestTestsFooterCountsFilesBeforeARun(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secTestResults
	m.wb.files = []*modeltest.TestFile{{Path: "a.test.yaml", Tests: []modeltest.Test{{Name: "t1"}}}}
	if got := m.positionText(); got != "file 1/1" {
		t.Errorf("before a run = %q, want file 1/1", got)
	}
	m.wb.results = []modeltest.TestResult{{Name: "a/t1", Passed: true}}
	if got := m.positionText(); got != "row 1/2" {
		t.Errorf("after a run = %q, want row 1/2", got)
	}
}
