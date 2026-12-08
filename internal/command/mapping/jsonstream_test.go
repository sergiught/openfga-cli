package mapping

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/output"
)

func streamTuples(n int) []language.Tuple {
	all := []language.Tuple{
		{User: "user:<anne>", Relation: "member", Object: "organization:a&b"},
		{User: "user:émile", Relation: "viewer", Object: "doc:日本", Condition: "in_window", Context: map[string]any{"from": "2026-01-01", "n": float64(3), "tags": []any{"x", "y"}, "empty": map[string]any{}}},
		{User: "group:g#member", Relation: "viewer", Object: "doc:>1", Condition: "c"},
	}
	return all[:n]
}

func setCompact(t *testing.T, v bool) {
	t.Helper()
	old := output.Compact
	t.Cleanup(func() { output.Compact = old })
	output.Compact = v
}

func TestStreamDocIndentsNestedLists(t *testing.T) {
	type entry struct {
		Name string          `json:"name"`
		L    json.RawMessage `json:"l"`
	}
	type plainEntry struct {
		Name string     `json:"name"`
		L    []tupleOut `json:"l"`
	}
	for _, compact := range []bool{false, true} {
		setCompact(t, compact)
		ts := streamTuples(3)
		doc := struct {
			Shapes []entry `json:"shapes"`
		}{[]entry{{"a", sentinel("a")}, {"b", sentinel("b")}}}
		plain := struct {
			Shapes []plainEntry `json:"shapes"`
		}{[]plainEntry{{"a", tuplesOut(ts)}, {"b", tuplesOut(nil)}}}
		var want, got bytes.Buffer
		if err := output.JSON(&want, plain); err != nil {
			t.Fatal(err)
		}
		if err := streamDoc(&got, doc, map[string]snapshot.Tuples{"a": snapshot.Slice(ts), "b": snapshot.Slice{}}); err != nil {
			t.Fatal(err)
		}
		if want.String() != got.String() {
			t.Fatalf("streamed:\n%s\nwant:\n%s", got.String(), want.String())
		}
	}
}
