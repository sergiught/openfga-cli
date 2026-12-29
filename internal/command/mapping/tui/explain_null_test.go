package tui

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// saveContext opens the expected tuple of a file whose context is ctx, presses
// enter through it with the context line passed through change, saves, and
// gives back the harness and the file.
func saveContext(t *testing.T, ctx string, change func(line string) string) (*wsHarness, string, string) {
	t.Helper()
	src := strings.Replace(contextSrc, "{limit: 5, ok: true, region: eu, tags: {a: 1}}", ctx, 1)
	h := loadedWs(t, src)
	h.press("3", "enter", "down", "down", "enter")
	c, ok := h.w.stacks[paneTests].top().(*expectForm)
	if !ok {
		t.Fatalf("%s: not in the form:\n%s", ctx, h.view())
	}
	vals := c.form.Values()
	line := vals[expectContext]
	if change != nil {
		vals[expectContext] = change(line)
		c.form.SetValues(vals)
	}
	h.press("enter", "enter", "enter", "enter", "enter", "enter")
	h.press("ctrl+s")
	h.run()
	disk, err := os.ReadFile(h.w.path)
	if err != nil {
		t.Fatal(err)
	}
	return h, line, string(disk)
}

func savedContext(t *testing.T, disk string) map[string]any {
	t.Helper()
	f, err := mapping.LoadBytes("m.yaml", []byte(disk))
	if err != nil {
		t.Fatalf("the saved file does not load: %v\n%s", err, disk)
	}
	return f.Doc.Tests[0].ExpectTuples[0].Context
}

func TestANullInAnExpectedContextStaysNull(t *testing.T) {
	replace := func(from, to string) func(string) string {
		return func(line string) string { return strings.Replace(line, from, to, 1) }
	}
	for name, tc := range map[string]struct {
		change func(string) string
		want   map[string]any
	}{
		"another key edited": {replace("region=eu", "region=us"), map[string]any{"nul": nil, "region": "us"}},
		"null to a value":    {replace("nul=null", "nul=x"), map[string]any{"nul": "x", "region": "eu"}},
		// The line makes no types out of what is typed, null among them.
		"a value to null": {replace("region=eu", "region=null"), map[string]any{"nul": nil, "region": "null"}},
		"a new key":       {replace("region=eu", "region=eu, also=null"), map[string]any{"nul": nil, "region": "eu", "also": "null"}},
	} {
		_, line, disk := saveContext(t, "{nul: null, region: eu}", tc.change)
		if line != "nul=null, region=eu" {
			t.Errorf("%s: the line reads %q", name, line)
		}
		if got := savedContext(t, disk); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: saved %#v, want %#v\n%s", name, got, tc.want, disk)
		}
	}
}

func TestEnterThroughAnExpectedTupleLeavesTheFileAlone(t *testing.T) {
	for _, ctx := range []string{
		"{nul: null}",
		`{limit: 5, neg: -5, ratio: 1.5, whole: 5.0, ok: true, region: eu, word: "null", five: "5", none: "", list: [1, null], tags: {a: null}, csv: "a, b"}`,
		"{}",
	} {
		h, _, disk := saveContext(t, ctx, nil)
		if want := strings.Replace(contextSrc, "{limit: 5, ok: true, region: eu, tags: {a: 1}}", ctx, 1); disk != want {
			t.Errorf("%s: the file changed:\n%s", ctx, disk)
		}
		if v := h.view(); h.w.dirty || strings.Contains(v, "unsaved") || strings.Contains(v, "u undo") {
			t.Errorf("%s: marked as changed:\n%s", ctx, v)
		}
	}
}
