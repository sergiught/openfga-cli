package tui

import (
	"testing"

	"github.com/openfga/mapper/language"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// contextValues are values a file may hold that the form's one line has to
// carry without changing them.
var contextValues = []string{
	"eu", "eu, west", `say "hi"`, `"eu"`, `"eu", "west"`, "{a}", `{"a": 1, "b": [2, 3]}`, "[[1, 2], [3]]",
	"a=b", "a, c=d", "5", "1.5", "true", "null", "", " padded ", "two\nlines", "tab\there", `back\slash`,
	"}}", "{{ half", "x, y={{", "é,é{{", `{{ join(x, ",") }}`, `{{ x }}, {{ join(y, ",") }}`, "trailing,",
}

func contextDoc(value string) *mapping.Document {
	return tuplesDoc(mapping.Tuple{
		User: "user:1", Relation: "member", Object: "organization:1", Condition: "in_region",
		Context: []mapping.ContextEntry{{Key: "allowed", Template: value}, {Key: "z", Template: "1"}},
	})
}

func saved(t *testing.T, d *mapping.Document) string {
	t.Helper()
	out, err := mapping.Marshal(d)
	require.NoError(t, err)
	return string(out)
}

func TestLookingAtATupleKeepsItsContext(t *testing.T) {
	for _, v := range contextValues {
		h, _ := formOn(t, contextDoc(v), nil)
		h.press("tab", "esc")
		assert.Equal(t, saved(t, contextDoc(v)), saved(t, h.s.Doc), "value %q", v)
		assert.Zero(t, h.changes, "value %q", v)
	}
}

func TestEditingAnotherFieldKeepsTheContext(t *testing.T) {
	for _, v := range contextValues {
		h, f := formOn(t, contextDoc(v), nil)
		f.form.FocusIndex(int(fieldObject))
		h.press("end")
		h.typeText("2")
		h.press("esc")
		want := contextDoc(v)
		want.Rules[0].Tuples[0].Object = "organization:12"
		assert.Equal(t, saved(t, want), saved(t, h.s.Doc), "value %q", v)
	}
}

// A changed context is read back by rules that can express every value.
func TestEveryContextValueReadsBack(t *testing.T) {
	for _, v := range contextValues {
		want := contextDoc(v).Rules[0].Tuples[0].Context
		got, err := splitContext(joinContext(want))
		require.NoError(t, err, "value %q as %q", v, joinContext(want))
		assert.Equal(t, want, got, "shown as %q", joinContext(want))
		if vTemplate(v) == nil {
			require.NoError(t, vContextPairs(joinContext(want)), "value %q", v)
		}

		h, f := formOn(t, contextDoc(v), nil)
		f.form.FocusIndex(int(fieldContext))
		h.press("end")
		h.typeText(", n=2")
		h.press("esc")
		assert.Equal(t, append(want, mapping.ContextEntry{Key: "n", Template: "2"}),
			h.s.Doc.Rules[0].Tuples[0].Context, "value %q", v)
	}
}

// A part that can't be read is said, never dropped.
func TestAnUnreadableContextLeavesTheOldOne(t *testing.T) {
	for _, typed := range []string{", region", `, r="eu`, `, r="eu" west`} {
		h, f := formOn(t, contextDoc("eu"), nil)
		f.form.FocusIndex(int(fieldContext))
		h.press("end")
		h.typeText(typed)
		h.press("esc")
		assert.Equal(t, contextDoc("eu").Rules[0].Tuples[0].Context, h.s.Doc.Rules[0].Tuples[0].Context, typed)
		assert.True(t, h.lastToast().Err, typed)
		assert.Contains(t, h.lastToast().Text, "The context was not changed", typed)
	}
}

// What the form hides or trims is the user's file too.
func TestLookingAtATupleKeepsWhatTheFormHidesOrTrims(t *testing.T) {
	doc := func() *mapping.Document {
		return tuplesDoc(mapping.Tuple{
			User: " user:1 ", Relation: "member", Object: "organization:1", Action: "delete", Condition: "in_region",
		})
	}
	h, _ := formOn(t, doc(), nil)
	h.press("tab", "esc")
	assert.Equal(t, saved(t, doc()), saved(t, h.s.Doc))
}

func typedTestDoc() *mapping.Document {
	d := tuplesDoc(mapping.Tuple{User: "user:1", Relation: "member", Object: "organization:1"})
	d.Tests = []mapping.TestCase{{Name: "t", Input: memberAddedEvent(), ExpectTuples: []language.Tuple{{
		User: "user:1", Relation: "member", Object: "organization:1", Condition: "in_region",
		Context: map[string]any{
			"s": "eu, west", "n": 5, "f": 1.5, "b": true, "t": "true", "z": nil,
			"l": []any{[]any{"a, b"}, map[string]any{"k": "v=w"}},
		},
	}}}}
	return d
}

func TestLookingAtATestKeepsItsExpectations(t *testing.T) {
	h := newHarness(t, typedTestDoc(), nil, func(s *Session) component { return newTestEditor(s, Focus{}, 0) })
	h.press("a", "tab", "esc", "esc")
	assert.Equal(t, saved(t, typedTestDoc()), saved(t, h.s.Doc))
}

func TestAnExpectedContextValueMayHoldAComma(t *testing.T) {
	d := typedTestDoc()
	h := newHarness(t, d, nil, func(s *Session) component { return newExpectForm(s, Focus{}, 0) })
	f := topAs[*expectForm](t, h)
	f.form.SetValues([]string{"organization:1", "member", "user:2", "write", "in_region", `region="eu, west", a=b=c`})
	f.syncVisibility()
	f.commit()
	assert.Equal(t, map[string]any{"region": "eu, west", "a": "b=c"}, d.Tests[0].ExpectTuples[1].Context)
}

// A key may hold what parts the line's pairs, so it is quoted there.
func TestAContextKeyWithAnEqualsOrACommaReadsBack(t *testing.T) {
	for _, k := range []string{"a=b", "a, b", `"a"`, "a,b=c", " padded ", "two\nlines"} {
		want := []mapping.ContextEntry{{Key: k, Template: "1"}, {Key: "z", Template: "2"}}
		line := joinContext(want)
		got, err := splitContext(line)
		require.NoError(t, err, "key %q as %q", k, line)
		assert.Equal(t, want, got, "shown as %q", line)
	}
	d := typedTestDoc()
	d.Tests[0].ExpectTuples[0].Context = map[string]any{"a=b": "x", "c, d": 5}
	h := newHarness(t, d, nil, func(s *Session) component { return newTestEditor(s, Focus{}, 0) })
	h.press("a", "tab", "esc", "esc")
	assert.Equal(t, map[string]any{"a=b": "x", "c, d": 5}, h.s.Doc.Tests[0].ExpectTuples[0].Context)
}
