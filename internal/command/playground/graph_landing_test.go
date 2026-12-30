package playground

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// columnGraph is n types that all take a user, so their cards stand in one
// column far taller than the pane.
func columnGraph(n int) fga.Graph {
	tds := []openfga.TypeDefinition{{Type: "user"}}
	for i := range n - 1 {
		tds = append(tds, openfga.TypeDefinition{Type: fmt.Sprintf("t%02d", i),
			Relations: map[string]openfga.Userset{"viewer": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
			}}})
	}
	return fga.ParseModel(&openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: tds})
}

// running is the program with its commands answered when the test says so.
type running struct {
	m      Model
	frame  tea.Msg
	layout []tea.Msg
}

// take keeps what cmd answers with: the clock's next frame and any layout.
func (r *running) take(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case motion.FrameMsg:
		r.frame = msg
	case graphLaidMsg:
		r.layout = append(r.layout, msg)
	case tea.BatchMsg:
		for _, c := range msg {
			r.take(c)
		}
	}
}

func (r *running) send(msg tea.Msg) {
	nm, cmd := r.m.Update(msg)
	r.m = nm.(Model)
	r.m.View() // the wheel goes to what is drawn under the pointer
	r.take(cmd)
}

// land delivers the layouts, and those their landing starts.
func (r *running) land() {
	for len(r.layout) > 0 {
		msg := r.layout[0]
		r.layout = r.layout[1:]
		r.send(msg)
	}
}

// settle delivers frames until nothing moves.
func (r *running) settle() {
	for i := 0; i < 600 && r.frame != nil && r.m.clock.Animating(); i++ {
		msg := r.frame
		r.frame = nil
		r.send(msg)
	}
}

// inFakeTime runs test on a clock that jumps to the next frame as soon as
// nothing else is left to do.
func inFakeTime(test func(*testing.T)) func(*testing.T) {
	return func(t *testing.T) { synctest.Test(t, test) }
}

// onShow is a large graph, laid out and at rest, with motion on.
func onShow(t *testing.T, g fga.Graph) *running {
	t.Helper()
	prev := motion.Enable(true)
	t.Cleanup(func() { motion.Enable(prev) })
	r := &running{m: loadedModel(t, g)}
	r.m.clock.Jump("entrance", 0) // Init never ran: the panes are in place
	r.send(key("3"))
	r.land()
	r.settle()
	require.False(t, r.m.graphStale)
	require.True(t, r.m.graphFocusEdges)
	return r
}

// A layout that lands changes what is drawn, not where the person is, nor
// where they were on their way to.
func TestALandingLayoutLeavesTheScrollAlone(t *testing.T) {
	// The wheel goes to what is under the pointer, found once a graph is drawn.
	wheel := tea.MouseWheelMsg{Button: tea.MouseWheelDown}
	for name, steps := range map[string][]tea.Msg{
		"tab":            {key("tab")},
		"tab five times": {key("tab"), key("tab"), key("tab"), key("tab"), key("tab")},
		"shift+tab":      {key("shift+tab")},
		"down in flight": {key("tab"), key("down"), key("down")},
		"a pan":          append([]tea.Msg{key("tab")}, slices.Repeat([]tea.Msg{key("right")}, 25)...),
		"the wheel":      {key("tab"), wheel, wheel},
	} {
		// The chain is wider than the pane, the column taller than it.
		g := columnGraph(41)
		if name == "a pan" {
			g = chainGraph(41, "t")
		}
		t.Run(name, inFakeTime(func(t *testing.T) {
			// Where the steps lead when no layout ever lands.
			want := onShow(t, g)
			if name == "the wheel" {
				x, y := regionAt(t, want.m, "do:card:1")
				for i, s := range steps {
					if _, ok := s.(tea.MouseWheelMsg); ok {
						steps[i] = tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}
					}
				}
			}
			for _, s := range steps {
				want.send(s)
			}
			want.settle()
			if name == "down in flight" || name == "the wheel" {
				require.Positive(t, want.m.graphVP.YOffset())
			}
			if name == "a pan" {
				require.Positive(t, want.m.graphVP.XOffset())
			}

			r := onShow(t, g)
			for _, s := range steps {
				r.send(s)
			}
			require.NotEmpty(t, r.layout, "no layout was started")
			r.land()
			r.settle()
			assert.Equal(t, want.m.graphVP.YOffset(), r.m.graphVP.YOffset(), "rows")
			assert.Equal(t, want.m.graphVP.XOffset(), r.m.graphVP.XOffset(), "columns")
			if name == "tab" || name == "tab five times" || name == "shift+tab" {
				b, ok := r.m.cardBounds(r.m.graphSel)
				require.True(t, ok)
				top := r.m.graphVP.YOffset()
				assert.True(t, b.Y >= top && b.Y < top+r.m.graphVP.Height(), "%s at %d, view from %d", b.Type, b.Y, top)
			}
		}))
	}
}

// E shows the selected card once every card has its new size: the view moves
// when the layout lands, not on the old picture and then again.
func TestOpeningEveryCardMovesTheViewOnce(t *testing.T) {
	pressed := func(t *testing.T) (Model, tea.Msg, [2]int) {
		t.Helper()
		m := loadedModel(t, columnGraph(41))
		m, laid := pressForLayout(t, m, "3")
		m = feed(t, m, laid)
		for range 4 { // the selected card is now part way off the view
			m = feed(t, m, key("down"))
		}
		at := [2]int{m.graphVP.YOffset(), m.graphVP.XOffset()}
		m, laid = pressForLayout(t, m, "E")
		require.NotNil(t, laid)
		return m, laid, at
	}

	m, laid, at := pressed(t)
	assert.Equal(t, at, [2]int{m.graphVP.YOffset(), m.graphVP.XOffset()}, "the old picture moved")
	m = feed(t, m, laid)
	b, ok := m.cardBounds(m.graphSel)
	require.True(t, ok)
	assert.Equal(t, min(b.Y, m.graphMaxOffset()), m.graphVP.YOffset())

	// Scrolled after E, the person stays where they went.
	m, laid, _ = pressed(t)
	m = feed(t, m, key("down"))
	old, _ := m.cardBounds(m.graphSel)
	screen := m.graphHeaderHeight() + old.Y - m.graphVP.YOffset() // under the legend
	m = feed(t, m, laid)
	b, _ = m.cardBounds(m.graphSel)
	assert.Equal(t, screen, m.graphHeaderHeight()+b.Y-m.graphVP.YOffset())
}

// ownedGraph is n types that all take a user, each with an owner and a viewer.
func ownedGraph(n int) fga.Graph {
	tds := []openfga.TypeDefinition{{Type: "user"}}
	direct := openfga.RelationMetadata{DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}}
	for i := range n - 1 {
		tds = append(tds, openfga.TypeDefinition{Type: fmt.Sprintf("t%02d", i),
			Relations: map[string]openfga.Userset{"owner": openfga.This(), "viewer": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"owner": direct, "viewer": direct,
			}}})
	}
	return fga.ParseModel(&openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: tds})
}

// The pinned legend can grow as a layout lands. A title that was in view must
// not end up under it.
func TestALandingLayoutKeepsTheSelectedTitleInView(t *testing.T) {
	for _, n := range []int{45, 60} {
		for _, moving := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d motion %v", n, moving), inFakeTime(func(t *testing.T) {
				r := onShow(t, ownedGraph(n))
				motion.Enable(moving)
				inView := func(when string) {
					t.Helper()
					b, ok := r.m.cardBounds(r.m.graphSel)
					require.True(t, ok)
					top := r.m.graphVP.YOffset()
					assert.True(t, b.Y >= top && b.Y < top+r.m.graphVP.Height(), "%s: %s at %d, view from %d", when, b.Type, b.Y, top)
				}
				for _, step := range []struct {
					key   string
					times int
				}{{"tab", 12}, {"enter", 1}, {"shift+tab", 8}} {
					for range step.times {
						r.send(key(step.key))
					}
					r.settle()
					inView(step.key)
					r.land()
					r.settle()
					inView(step.key + ", landed")
				}
			}))
		}
	}
}

// What E still owes belongs to the diagram it was pressed on.
func TestAReloadedModelForgetsWhatEOwed(t *testing.T) {
	m := loadedModel(t, columnGraph(41))
	m, laid := pressForLayout(t, m, "3")
	m = feed(t, m, laid)
	m, laid = pressForLayout(t, m, "E")
	require.NotNil(t, laid)
	require.NotZero(t, m.graphReveal)
	m = feed(t, m, modelLoadedMsg{modelID: "next", graph: columnGraph(41)})
	assert.Zero(t, m.graphReveal)
}
