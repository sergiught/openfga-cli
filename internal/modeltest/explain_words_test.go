package modeltest

import (
	"bytes"
	"strings"
	"testing"
)

// hostile is a name from a file that would set the window title, ring the bell
// and reverse the reading direction if it reached the terminal as it is.
const hostile = "evil\x1b]0;TITLE\a\u202ename"

func assertHarmless(t *testing.T, out string) {
	t.Helper()
	for _, bad := range []string{"\x1b]", "\a", "\u202e"} {
		if strings.Contains(out, bad) {
			t.Errorf("output carries %q:\n%q", bad, out)
		}
	}
	if !strings.Contains(out, "evil") {
		t.Errorf("the name should still be readable:\n%q", out)
	}
}

func TestRenderExplainMakesFileTextHarmless(t *testing.T) {
	for name, ar := range map[string]AssertionResult{
		"tree": {Kind: kindCheck, Expected: true, Got: false, Explain: &Explain{
			Tree: &ExplainNode{Label: "viewer", Children: []*ExplainNode{{Label: hostile}}},
		}},
		"nearest miss": {Kind: kindCheck, Expected: true, Got: false, Explain: &Explain{
			Tree: &ExplainNode{Label: "viewer"}, NearestMiss: hostile,
		}},
		"lists": {Kind: kindListObjects, Expected: []string{hostile}, Got: []string{}, Explain: &Explain{
			SetDiff: &SetDiff{Missing: []string{hostile}},
		}},
		"unexpected": {Kind: kindListUsers, Expected: []string{}, Got: []string{hostile}, Explain: &Explain{
			SetDiff: &SetDiff{Unexpected: []string{hostile}},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			RenderExplain(&b, ar)
			assertHarmless(t, b.String())
		})
	}
}
