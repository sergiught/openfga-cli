package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
)

// Long ids often differ only at the end, and the details panel is where they
// are read.
func TestTuplePanelShowsBothEndsOfALongName(t *testing.T) {
	long := func(typ, end string) string { return typ + ":start-" + strings.Repeat("x", 120) + "-" + end }
	object := long("document", "OBJEND")
	m := tuplesPanelModel()
	m.tuples = []openfga.Tuple{{Key: openfga.TupleKey{User: long("user", "USEREND"), Relation: "viewer", Object: object}}}
	m.objects = map[string]*objectTuples{object: {tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: long("user", "OTHEREND"), Relation: "owner", Object: object}},
	}}}
	m.populateTuples()
	drawing, facts := m.tupleSections(m.tuples[0])
	panel := ansi.Strip(strings.Join(append(drawing, facts...), "\n"))
	for _, end := range []string{"-USEREND", "-OBJEND", "-OTHEREND", "owner"} {
		if !strings.Contains(panel, end) {
			t.Errorf("%q is cut off:\n%s", end, panel)
		}
	}
	// The object is named twice: in its box and after "Also on".
	if got := strings.Count(panel, "-OBJEND"); got != 2 {
		t.Errorf("the object's end shows %d times, want 2:\n%s", got, panel)
	}
	if lipgloss.Width(panel) > m.kvWidth() {
		t.Errorf("wider than %d:\n%s", m.kvWidth(), panel)
	}
}

func TestSixTuplesShowInASmallWindow(t *testing.T) {
	m := tuplesPanelModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 16})
	m = nm.(Model)
	for _, who := range []string{"amy", "bob", "cat", "dan", "eve", "fay"} {
		m.tuples = append(m.tuples, openfga.Tuple{Key: openfga.TupleKey{User: "user:" + who, Relation: "viewer", Object: "doc:1"}})
	}
	m.populateTuples()
	view := ansi.Strip(m.View().Content)
	if got := strings.Count(view, "→"); got != 6 {
		t.Errorf("%d tuples on screen, want 6:\n%s", got, view)
	}
}
