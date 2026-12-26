package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
)

func TestHistoryRerunRestoresContext(t *testing.T) {
	m := queryModel(t).(Model)
	qc := queryCtx{
		context:    map[string]any{"region": "eu"},
		contextual: []openfga.TupleKey{{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}},
	}
	tm, _ := m.rerunHistory(histEntry{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, qctx: qc})
	mm := tm.(Model)
	if !mm.qShowContext {
		t.Fatal("rerun of an entry with context should switch the context toggle on")
	}
	vals := mm.qform.Values()
	if len(vals) != 6 {
		t.Fatalf("values = %v, want 3 inputs, the toggle and 2 context fields", vals)
	}
	if want := formatContextJSON(qc.context); vals[4] != want {
		t.Fatalf("context = %q, want %q", vals[4], want)
	}
	if want := formatContextualTuples(qc.contextual); vals[5] != want {
		t.Fatalf("contextual tuples = %q, want %q", vals[5], want)
	}
}

func TestContextToggleKeepsTypedContext(t *testing.T) {
	m := queryAt(t, 110, 32, true, "user:anne", "viewer", "document:roadmap", "true", `{"a":1}`, "user:bob viewer document:x")
	m.qform.FocusIndex(3)
	tm, _ := m.Update(key("left")) // off
	mm := tm.(Model)
	if mm.qShowContext {
		t.Fatal("toggle should be off")
	}
	tm, _ = mm.Update(key("right")) // on again
	mm = tm.(Model)
	if !mm.qShowContext {
		t.Fatal("toggle should be on")
	}
	vals := mm.qform.Values()
	if len(vals) != 6 || vals[4] != `{"a":1}` || vals[5] != "user:bob viewer document:x" {
		t.Fatalf("values after off and on = %q", vals)
	}
}

func TestContextToggleKeepsFieldErrors(t *testing.T) {
	m := queryAt(t, 110, 32, false, "user:anne", "viewer", "bad")
	m.qform.FocusIndex(2)
	tm, _ := m.Update(key("down")) // leaves Object: its error shows
	mm := tm.(Model)
	const msg = "type:id, e.g."
	if !strings.Contains(plainView(mm), msg) {
		t.Fatalf("precondition: Object error not shown:\n%s", plainView(mm))
	}
	tm, _ = mm.Update(key("left")) // Context on
	mm = tm.(Model)
	if !mm.qShowContext {
		t.Fatal("toggle should be on")
	}
	if !strings.Contains(plainView(mm), msg) {
		t.Fatalf("Object error lost when the toggle flipped:\n%s", plainView(mm))
	}
}

func TestContextualTuplesValidatedInline(t *testing.T) {
	// Stacked, where the whole message fits under the field.
	m := queryAt(t, 89, 32, true)
	m.qform.FocusIndex(5)
	var tm tea.Model = m
	tm, _ = tm.Update(key("x"))
	tm, _ = tm.Update(key("down"))
	v := plainView(tm.(Model))
	if !strings.Contains(v, "Write it as: user relation object") {
		t.Fatalf("no parse message under Contextual Tuples:\n%s", v)
	}
}

func TestRequiredMessageNamesTheModeFields(t *testing.T) {
	for _, c := range []struct {
		mode string
		want []string
		not  []string
	}{
		{"check", []string{"user", "relation", "object"}, nil},
		{"list-objects", []string{"user", "relation", "object type"}, nil},
		{"list-users", []string{"user type", "relation", "object"}, nil},
		{"list-relations", []string{"user", "object"}, []string{"relation"}},
	} {
		m := queryAt(t, 110, 32, false)
		m.setQueryMode(queryModeIndex(c.mode))
		m.editing = true
		m = submitQuery(m)
		if m.result.err == nil {
			t.Fatalf("%s: empty submit gave no error", c.mode)
		}
		got := m.result.err.Error()
		if !strings.HasSuffix(got, " required") && !strings.HasSuffix(got, " are required") {
			t.Fatalf("%s: message %q", c.mode, got)
		}
		for _, w := range c.want {
			if !strings.Contains(strings.ToLower(got), w) {
				t.Fatalf("%s: %q does not name %q", c.mode, got, w)
			}
		}
		for _, w := range c.not {
			if strings.Contains(got, w) {
				t.Fatalf("%s: %q names %q, which the mode lacks", c.mode, got, w)
			}
		}
	}
}

func TestThemeRebuildKeepsToggledContext(t *testing.T) {
	m := queryAt(t, 110, 32, true, "user:anne", "viewer", "document:roadmap", "true", `{"a":1}`, "")
	m.rebuildQueryFormKeeping()
	if v := m.qform.Values(); v[4] != `{"a":1}` {
		t.Fatalf("values = %q", v)
	}
}

func TestQueryViewIsStableAcrossCalls(t *testing.T) {
	m := queryAt(t, 110, 32, true, "user:anne", "viewer", "document:roadmap")
	a, b := plainView(m), plainView(m)
	if a != b {
		t.Fatalf("two consecutive views differ:\n%s\n---\n%s", a, b)
	}
}

func TestQueryFinishedToastNamesTheVerdict(t *testing.T) {
	for _, ok := range []bool{true, false} {
		m := queryAt(t, 110, 32, false)
		m.section = secTuples // in Tuple Queries the answer itself is on screen
		want := "Query complete: DENIED"
		if ok {
			want = "Query complete: ALLOWED"
		}
		tm, _ := m.Update(queryResultMsg{mode: "check", badge: true, ok: ok, vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
		if got := ansi.Strip(tm.(Model).toasts.View()); !strings.Contains(got, want) {
			t.Fatalf("toast = %q, want %q", got, want)
		}
	}
}

// A field's own error is about what the form showed: it does not come back
// after the field was corrected under another mode.
func TestQueryFieldErrorIsNotParkedByAModeSwitch(t *testing.T) {
	m := submitQuery(queryAt(t, 120, 40, false, "anne", "viewer", "document:roadmap"))
	if !m.result.ofField {
		t.Fatalf("setup: the submit was not blocked\n%s", plainView(m))
	}
	msg := m.result.err.Error()
	m.setQueryMode(queryModeIndex("list-objects"))
	if m.status == "query failed" {
		t.Errorf("status %q followed to another mode", m.status)
	}
	vals := m.qform.Values()
	vals[0] = "user:anne"
	m.qform.SetValues(vals)
	m.setQueryMode(queryModeIndex("check"))
	if v := plainView(m); m.hasResult || strings.Contains(v, "error: "+msg) {
		t.Errorf("the fixed field's error came back\n%s", v)
	}
}
