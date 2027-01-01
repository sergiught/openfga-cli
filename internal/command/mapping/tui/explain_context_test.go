package tui

import (
	"reflect"
	"strings"
	"testing"
)

const contextSrc = `version: "1"
rules:
  - name: joined
    when: input.type == "x"
    tuples:
      - {user: "user:a", relation: "member", object: "organization:acme"}
tests:
  - name: joins
    input: {type: x}
    expect_tuples:
      - {user: "user:a", relation: member, object: "organization:other", condition: in_region, context: {limit: 5, ok: true, region: eu, tags: {a: 1}}}
`

// editExpected opens the expected tuple of contextSrc, types the context line
// anew after change and saves.
func editExpected(t *testing.T, change func(line string) string) *wsHarness {
	t.Helper()
	h := loadedWs(t, contextSrc)
	h.press("3", "enter", "down", "down", "enter")
	c, ok := h.w.stacks[paneTests].top().(*expectForm)
	if !ok {
		t.Fatalf("not in the form:\n%s", h.view())
	}
	vals := c.form.Values()
	vals[expectContext] = change(vals[expectContext])
	c.form.SetValues(vals)
	h.press("enter", "enter", "enter", "enter", "enter", "enter")
	return h
}

func TestEditingAnExpectedTupleKeepsWhatWasNotTouched(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to string
		limit    any
		region   string
	}{
		"nothing":      {"", "", uint64(5), "eu"},
		"one string":   {"region=eu", "region=eus", uint64(5), "eus"},
		"a number":     {"limit=5", "limit=7", uint64(7), "eu"},
		"not a number": {"limit=5", "limit=many", "many", "eu"},
	} {
		h := editExpected(t, func(line string) string { return strings.Replace(line, tc.from, tc.to, 1) })
		got := h.w.doc.Tests[0].ExpectTuples[0]
		want := map[string]any{"limit": tc.limit, "ok": true, "region": tc.region, "tags": map[string]any{"a": uint64(1)}}
		if got.Condition != "in_region" || !reflect.DeepEqual(got.Context, want) {
			t.Errorf("%s: condition %q, context %#v, want %#v", name, got.Condition, got.Context, want)
		}
	}
}

func TestUndoPutsBackAnEditedExpectedTuple(t *testing.T) {
	h := editExpected(t, func(line string) string { return strings.Replace(line, "region=eu", "region=us", 1) })
	if v := h.view(); !strings.Contains(v, "u undo") {
		t.Fatalf("the edit offers no undo:\n%s", v)
	}
	h.press("u")
	if got := h.w.doc.Tests[0].ExpectTuples[0].Context["region"]; got != "eu" {
		t.Errorf("after u the region is %v:\n%s", got, h.view())
	}
}

// The form holds the values from before the undo: saving it would put back
// what the undo took away.
func TestUndoWaitsForAFormLeftOpenOnTheTestsPane(t *testing.T) {
	h := editExpected(t, func(line string) string { return strings.Replace(line, "region=eu", "region=us", 1) })
	h.resize(140, 40)
	region := func() any { return h.w.doc.Tests[0].ExpectTuples[0].Context["region"] }
	h.press("enter")
	h.typeText("x")
	h.clickText("Rules")
	if h.w.active != paneRules {
		t.Fatalf("fixture: the press did not go to Rules:\n%s", h.view())
	}
	h.press("u")
	if got := region(); got != "us" {
		t.Errorf("u changed the tuple under its open form: region %v", got)
	}
	h.clickText("Tests")
	h.press("enter", "enter", "enter", "enter", "enter", "enter")
	if got := h.w.doc.Tests[0].ExpectTuples[0].User; got != "user:ax" {
		t.Fatalf("the form did not keep what was typed: user %q\n%s", got, h.view())
	}
	h.press("u")
	if got := h.w.doc.Tests[0].ExpectTuples[0].User; got != "user:a" || region() != "us" {
		t.Errorf("after u the user is %q and the region %v", got, region())
	}
}
