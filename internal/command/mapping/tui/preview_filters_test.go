package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openfga/mapper/language"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/auth0"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

type emptyStore struct{}

func (emptyStore) ReadTuples(context.Context, language.TupleFilter) ([]language.Tuple, error) {
	return nil, nil
}

// What Apply writes into an empty store is what the Preview says a sample
// writes, the tuples of a rule with a tuple filter among them.
func TestThePreviewShowsEveryTupleApplyWrites(t *testing.T) {
	files, err := filepath.Glob("../../../../examples/mappings*/*.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	filtered, kept := 0, 0
	check := func(label string, d *mapping.Document, event map[string]any) {
		_, m, _, err := mapping.Compile(d)
		require.NoError(t, err, label)
		plan, err := mapping.PlanEvents(t.Context(), m, []map[string]any{event}, 1, emptyStore{}, nil)
		require.NoError(t, err, label)
		c := NewPreview(NewSession(t.Context(), d, nil), label)
		c.p = mapping.Evaluate(t.Context(), d, event)
		filtered += len(c.p.Filters)
		shown := plain(c.evaluationLines(400, 0))
		// Each drawn row holds one tuple whole, condition and all, at this width.
		row := func(tp language.Tuple) string {
			s, ok := listedTuple(tp, 400)
			require.True(t, ok, "%s: %+v", label, tp)
			return strings.TrimSpace(plain(s))
		}
		var applied, drawn []string
		for _, tp := range plan.Events[0].Changes {
			if tp.Action != language.ActionDelete {
				applied = append(applied, row(tp))
			}
		}
		write := Glyph(icons.I().Check, "write ")
		for line := range strings.Lines(shown) {
			if line = strings.TrimSpace(line); strings.HasPrefix(line, write) {
				drawn = append(drawn, line)
			}
		}
		assert.ElementsMatch(t, applied, drawn, "%s: %s", label, shown)
		for _, op := range c.p.Filters {
			kept += len(op.Tuples)
		}
	}
	for _, path := range files {
		f, err := mapping.Load(path)
		require.NoError(t, err, path)
		events := exampleEvents(t, path, f.Doc)
		require.NotEmpty(t, events, path)
		for _, event := range events {
			check(path, f.Doc, event)
		}
	}
	// The recipes a new mapping starts from are examples too.
	for _, e := range auth0.Catalog() {
		if e.Recipe.Maps() {
			check(e.Type, &mapping.Document{Rules: []mapping.Rule{e.Recipe.Rule}}, e.Sample)
		}
	}
	assert.Positive(t, filtered, "no example exercises a tuple filter")
	assert.Positive(t, kept, "no example keeps a tuple under a filter")
}

func exampleEvents(t *testing.T, path string, d *mapping.Document) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, tc := range d.Tests {
		out = append(out, tc.Input)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(path), "events.jsonl"))
	if err != nil {
		return out
	}
	for line := range strings.Lines(string(data)) {
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event))
		out = append(out, event)
	}
	return out
}

// The tuples of a filter stand under its line.
func TestTheTuplesOfAFilterStandUnderIt(t *testing.T) {
	d := sampleDoc(map[string]any{"type": "a"})
	d.Rules[0].Tuples = []mapping.Tuple{{User: "user:anne", Relation: "assignee", Object: "role:admin"}}
	d.Rules[0].Filters = []mapping.TupleFilter{{User: "user:anne", Relation: "assignee", Object: "role:", Action: "patch"}}
	for _, size := range [][2]int{{80, 40}, {80, 8}, {24, 40}} {
		got := plain(previewOn(d, Focus{}).evaluationLines(size[0], size[1]))
		patch, tuple := strings.Index(got, "patch"), strings.Index(got, "admin")
		assert.True(t, patch >= 0 && tuple > patch, "%v: %s", size, got)
		assert.Contains(t, got, "1 of the 40")
	}
}
