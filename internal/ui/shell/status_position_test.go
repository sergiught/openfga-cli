package shell

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFitPositionDropsWholeSegmentsFromTheRight(t *testing.T) {
	const pos = "4 types · 12 relations"
	for _, c := range []struct {
		max  int
		want string
	}{{22, pos}, {21, "4 types"}, {7, "4 types"}, {6, ""}, {0, ""}} {
		if got := fitPosition(pos, c.max); got != c.want {
			t.Errorf("fitPosition(%q, %d) = %q, want %q", pos, c.max, got, c.want)
		}
	}
}

func TestAStatusTextWithNoRoomKeepsItsSpinner(t *testing.T) {
	text := strings.Repeat("loading ", 20)
	for _, actions := range [][]Action{{{"n", "new"}, {"d", "delete"}}, nil} {
		s := New()
		s.SetSize(60, 30)
		s.SetActions(actions)
		s.SetStatus(Status{Mode: "TUPLES", Spinner: "@", Left: text, Keys: []string{"a add", "? help"}})
		foot := lastLine(ansi.Strip(s.View()))
		if !strings.Contains(foot, "@") {
			t.Errorf("actions %v: no spinner in %q", actions, foot)
		}
	}
}
