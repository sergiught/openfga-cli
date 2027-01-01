package tui

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// A sample comes from outside, and the reason quotes its values.
func TestTheSentenceCarriesNoControlCharactersFromTheSample(t *testing.T) {
	d := brokenDoc(`int(input.n) > 1`)
	d.Rules[0].Sample.Event = map[string]any{"n": "\x1b]0;owned\a"}
	s := newHarness(t, d, nil, openTrigger)
	fs := mapping.FindingsFrom(mapping.Evaluate(t.Context(), d, d.Rules[0].Sample.Event).Diagnostics)
	if len(fs) == 0 {
		t.Fatal("no finding")
	}
	say, _, _, ok := expressionFault(fs[0].Message)
	if !ok || strings.ContainsAny(say, "\x1b\a") {
		t.Fatalf("ok = %v, sentence %q", ok, say)
	}
	if v := s.view(80, 20); strings.Contains(v, "\x1b]") || strings.Contains(v, "\a") {
		t.Fatalf("the form sends the sample's bytes: %q", v)
	}
}

// Another event of the same type has the same label.
func TestTheSentenceFollowsANewSampleWithTheSameLabel(t *testing.T) {
	d := brokenDoc(`input.data.x.y == 1`)
	h := newHarness(t, d, nil, openTrigger)
	const said = `There is nothing to read "y" from`
	if v := plain(h.view(80, 20)); !strings.Contains(v, said) {
		t.Fatalf("no sentence:\n%s", v)
	}
	event := memberAddedEvent()
	event["data"] = map[string]any{"x": map[string]any{"y": 1}}
	SetSample(&d.Rules[0], d.Rules[0].Sample.Label, event)
	if v := plain(h.view(80, 20)); strings.Contains(v, said) {
		t.Fatalf("the sentence of the old sample stays:\n%s", v)
	}
}
