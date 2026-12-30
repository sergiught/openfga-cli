package playground

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// chainGraph is n types, each the parent of the next.
func chainGraph(n int, prefix string) fga.Graph {
	tds := []openfga.TypeDefinition{{Type: "user"}}
	prev := "user"
	for i := range n - 1 {
		name := fmt.Sprintf("%s%02d", prefix, i)
		tds = append(tds, openfga.TypeDefinition{Type: name,
			Relations: map[string]openfga.Userset{"parent": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"parent": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType(prev)}},
			}}})
		prev = name
	}
	return fga.ParseModel(&openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: tds})
}

func loadedModel(t *testing.T, g fga.Graph) Model {
	t.Helper()
	configtest.Isolate(t)
	return feed(t, newTestModel().(Model), modelLoadedMsg{modelID: "big", graph: g})
}

// press sends a key and returns what its command answers with, if it is a
// layout.
func pressForLayout(t *testing.T, m Model, k string) (Model, tea.Msg) {
	t.Helper()
	nm, cmd := m.Update(key(k))
	return nm.(Model), layoutIn(cmd)
}

func layoutIn(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case graphLaidMsg:
		return msg
	case tea.BatchMsg:
		for _, c := range msg {
			if found := layoutIn(c); found != nil {
				return found
			}
		}
	}
	return nil
}

func TestModelIsLaidOutOnlyWhenOpened(t *testing.T) {
	m := loadedModel(t, chainGraph(6, "t"))
	assert.Zero(t, m.graphCache.Rows(), "laid out while another section shows")
	m = feed(t, m, key("3"))
	assert.NotZero(t, m.graphCache.Rows())
	assert.Contains(t, seen(m), "t04")
}

func TestLargeModelIsLaidOutOffTheLoop(t *testing.T) {
	m := loadedModel(t, chainGraph(41, "t"))
	m, laid := pressForLayout(t, m, "3")
	require.NotNil(t, laid, "no command lays the model out")
	assert.Contains(t, seen(m), "laying out the graph…")
	m = feed(t, m, laid)
	assert.NotContains(t, seen(m), "laying out")
	assert.Contains(t, seen(m), "parent")
}

// Few types with very many relations take seconds in the cost view.
func TestCostViewOfManyRelationsIsLaidOutOffTheLoop(t *testing.T) {
	doc := openfga.TypeDefinition{Type: "doc", Relations: map[string]openfga.Userset{}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{}}}
	for i := range costOffLoop + 1 {
		name := fmt.Sprintf("rel%02d", i)
		doc.Relations[name] = openfga.This()
		doc.Metadata.Relations[name] = openfga.RelationMetadata{DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}}
	}
	m := loadedModel(t, fga.ParseModel(&openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: []openfga.TypeDefinition{{Type: "user"}, doc}}))
	_, laid := pressForLayout(t, press(t, m, "3"), "v")
	require.NotNil(t, laid, "the cost view is laid out while the screen waits")
}

func TestLayoutOfAReplacedModelIsDropped(t *testing.T) {
	m := loadedModel(t, chainGraph(graphOffLoop+5, "old"))
	m, late := pressForLayout(t, m, "3")
	require.NotNil(t, late)
	nm, cmd := m.Update(modelLoadedMsg{modelID: "new", graph: chainGraph(graphOffLoop+5, "new")})
	m, fresh := nm.(Model), layoutIn(cmd)
	require.NotNil(t, fresh)
	m = feed(t, m, late)
	assert.Contains(t, seen(m), "laying out the graph…")
	m = feed(t, m, fresh)
	assert.Contains(t, seen(m), "new")
	assert.NotContains(t, seen(m), "old0")
}

func TestCostViewOpensOnItsFirstCard(t *testing.T) {
	m := loadedModel(t, chainGraph(80, "t"))
	m, laid := pressForLayout(t, m, "3")
	m = feed(t, m, laid)
	m, laid = pressForLayout(t, m, "v")
	require.NotNil(t, laid)
	m = feed(t, m, laid)
	first := m.graphCache.CostFirst()
	require.NotEmpty(t, first.Type)
	top, x := m.graphVP.YOffset(), m.graphVP.XOffset()
	assert.True(t, first.Y >= top && first.Y+first.H <= top+m.graphVP.Height(), "card at %d, view from %d", first.Y, top)
	assert.True(t, first.X >= x && first.X < x+m.graphVP.Width())
	assert.Contains(t, ansi.Strip(m.graphVP.View()), strings.TrimSuffix(first.Type, "…"))
}

// Run with -race: the palette previews themes while a layout is being made.
func TestThemeMayChangeWhileALargeModelIsLaidOut(t *testing.T) {
	theme, moving := style.Active.Name, motion.Enabled()
	// applyTheme turns motion on for the theme it applies.
	t.Cleanup(func() {
		style.SetTheme(theme)
		motion.Enable(moving)
	})
	for view := range 2 {
		m := loadedModel(t, chainGraph(120, "t"))
		m.section, m.graphView = secModel, view
		lay := m.showGraph()
		require.NotNil(t, lay)
		done := make(chan tea.Msg)
		go func() { done <- lay() }()
		var laid tea.Msg
		for laid == nil {
			require.True(t, m.applyTheme("dracula"))
			require.True(t, m.applyTheme(theme))
			select {
			case laid = <-done:
			default:
			}
		}
		m = feed(t, m, laid)
		assert.NotContains(t, seen(m), "laying out")
	}
}

// Each view keeps its layout: only a model, or a pane, it was not made for lays
// the graph out again.
func TestGraphIsLaidOutNoMoreThanItMust(t *testing.T) {
	m := loadedModel(t, chainGraph(graphOffLoop+5, "t"))
	n := 0
	// did is how many layouts the last step made.
	did := func() int {
		d := m.graphCache.Layouts() - n
		n += d
		return d
	}
	press := func(k string) {
		var laid tea.Msg
		if m, laid = pressForLayout(t, m, k); laid != nil {
			m = feed(t, m, laid)
		}
	}
	assert.Equal(t, 0, did(), "load, off the Model section")
	press("3")
	assert.Equal(t, 1, did(), "open")
	nm, cmd := m.Update(tea.WindowSizeMsg{Width: 130, Height: 36})
	m = nm.(Model)
	assert.Equal(t, 0, did(), "resize, on the loop")
	m = feed(t, m, layoutIn(cmd))
	assert.Equal(t, 1, did(), "resize")
	press("1")
	press("3")
	assert.Equal(t, 0, did(), "leave and return")
	press("v")
	press("v")
	assert.Equal(t, 1, did(), "v there and back")
	assert.NotContains(t, seen(m), "laying out")
	press("v")
	press("v")
	assert.Equal(t, 0, did(), "v there and back again")
}

func TestCostViewShowsWhatIsAroundItsFirstCard(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 24).(Model)
	m = feed(t, m, key("v"))
	require.Equal(t, 1, m.graphView)
	b, h := m.graphCache.CostFirst(), m.graphVP.Height()
	require.Greater(t, m.graphMaxOffset(), 0, "the graph fits the pane")
	// In the middle, or as near to it as the graph's edges allow.
	want := min(max(0, b.Y+b.H/2-h/2), m.graphMaxOffset())
	require.Greater(t, want, 0, "the card stands at the top of the graph")
	assert.Equal(t, want, m.graphVP.YOffset(), "card at %d of %d rows", b.Y, h)
}

// A press on a card shows, and never puts away: it selects, then opens. The
// presses are the drawn view's, those of a double click with nothing between.
func TestAPressOnACardNeverShutsIt(t *testing.T) {
	for _, c := range []struct {
		open     bool
		presses  int
		wantOpen bool
	}{
		{false, 1, false},
		{false, 2, true},
		{true, 1, true},
		{true, 2, true},
		{true, 3, true},
	} {
		m := openSampleWithDSL(t, "github", 150, 42).(Model)
		m.graphExpanded["organization"] = c.open
		m.graphVP.SetContent(m.renderGraph())
		require.NotEqual(t, "organization", m.graphSel)
		x, y := regionAt(t, m, cardOf(t, m, "organization"))
		m.guard = hit.Repeat{}
		layouts := 0
		for i := range c.presses {
			m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			nm, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
			m = nm.(Model)
			assert.Nil(t, cmd, "open=%v: press %d left something to do", c.open, i+1)
			assert.Equal(t, "organization", m.graphSel)
			if c.open && i > 0 {
				assert.Equal(t, layouts, m.graphCache.Layouts(), "press %d laid the graph out", i+1)
			}
			layouts = m.graphCache.Layouts()
		}
		assert.Equal(t, c.wantOpen, m.graphExpanded["organization"], "open=%v after %d presses", c.open, c.presses)
	}
}

func TestTheFooterShutsAnOpenCard(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	x, y := regionAt(t, m, cardOf(t, m, "organization"))
	m.guard = hit.Repeat{}
	m = pressAt(t, pressAt(t, m, x, y), x, y)
	require.True(t, m.graphExpanded["organization"])
	m = clickID(t, m, "key:enter")
	assert.False(t, m.graphExpanded["organization"])
}
