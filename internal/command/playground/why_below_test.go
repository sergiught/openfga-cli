package playground

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// A tree taller than its pane says how much is under the last row shown.
func TestTallResolutionTreeSaysHowMuchIsBelow(t *testing.T) {
	configtest.Isolate(t)
	name := func(i int) string { return "document:roadmap#rel" + strconv.Itoa(i) }
	root := &fga.ResNode{Name: name(0), Users: []string{"user:anne"}}
	for i := range 6 {
		root = &fga.ResNode{Name: name(i + 1), Computed: name(i), Children: []*fga.ResNode{root}}
	}
	m := resolutionAt(t, 100, root, false)
	m.storeID = "s"
	m = func() Model {
		next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
		return next.(Model)
	}()
	last := func() string {
		rows := strings.Split(strings.TrimRight(ansi.Strip(m.queryBody()), "\n "), "\n")
		return strings.TrimSpace(rows[len(rows)-1])
	}
	hidden := m.resVP.TotalLineCount() - m.resVP.Height() + 1
	if want := strconv.Itoa(hidden) + " more below"; last() != want {
		t.Errorf("last row = %q, want %q\n%s", last(), want, ansi.Strip(m.queryBody()))
	}
	m.resVP.GotoBottom()
	if strings.Contains(ansi.Strip(m.queryBody()), "more below") {
		t.Errorf("at the end nothing is below:\n%s", ansi.Strip(m.queryBody()))
	}
}
