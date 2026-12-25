package playground

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

func sampleDSL(t *testing.T, name string) string {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/" + name + "/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	return string(dsl)
}

// openSampleWithDSL is openSample with the model's text, which the definition
// under the diagram is read from.
func openSampleWithDSL(t *testing.T, name string, w, h int) tea.Model {
	t.Helper()
	m := openSample(t, name, w, h)
	m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: sampleModelGraph(t, name), dsl: sampleDSL(t, name)})
	return m
}

// openWithDefinition is openSampleWithDSL for someone who keeps the selected
// type's definition open.
func openWithDefinition(t *testing.T, name string, w, h int) tea.Model {
	t.Helper()
	m := openSample(t, name, w, h)
	m.(Model).cli.Config.Definition = "open"
	m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: sampleModelGraph(t, name), dsl: sampleDSL(t, name)})
	return m
}

// words drops the line breaks and indents wrapping adds.
func words(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), " ") }

func TestTypeDefinition(t *testing.T) {
	github := sampleDSL(t, "github")
	want := []string{
		"define admin: [user, team#member] or repo_admin from owner",
		"define maintainer: [user, team#member] or admin",
		"define owner: [organization]",
		"define reader: [user, team#member] or triager or repo_reader from owner",
		"define triager: [user, team#member] or writer",
		"define writer: [user, team#member] or maintainer or repo_writer from owner",
	}
	if got := typeDefinition(github, "repo"); !slices.Equal(got, want) {
		t.Errorf("repo = %q", got)
	}
	if got := typeDefinition(github, "user"); got != nil {
		t.Errorf("user = %q, want nil", got)
	}
	if got := typeDefinition(github, "nope"); got != nil {
		t.Errorf("absent type = %q, want nil", got)
	}

	dsl := `model
  schema 1.1
type organization # module: core, file: core.fga
  relations
    define owner: [user]
type org
  relations
    # define hidden: [user]
    define member: [user with in_hours, org#member] # trailing
condition in_hours(now: timestamp) {
  now < timestamp("2030-01-01T00:00:00Z")
}
`
	if got := typeDefinition(dsl, "org"); !slices.Equal(got, []string{"define member: [user with in_hours, org#member]"}) {
		t.Errorf("org = %q", got)
	}
	if got := typeDefinition(dsl, "organization"); !slices.Equal(got, []string{"define owner: [user]"}) {
		t.Errorf("organization = %q", got)
	}
}

// belowDiagram is the screen's body under the diagram's rows.
func belowDiagram(m Model) string {
	lines := strings.Split(ansi.Strip(hit.Strip(m.sectionBody())), "\n")
	return strings.Join(lines[min(len(lines), m.graphHeaderHeight()+m.graphVP.Height()):], "\n")
}

// checkDefinition reports whether the body shows the selected type and all of
// its definitions below the diagram.
func checkDefinition(t *testing.T, m Model, dsl string) {
	t.Helper()
	_, h := m.contentSize()
	// The blank row under the panel is left to the frame.
	if rows := strings.Count(m.sectionBody(), "\n") + 1; rows > h || rows < h-1 {
		t.Errorf("body is %d rows, pane %d", rows, h)
	}
	below := words(belowDiagram(m))
	want := append([]string{"type " + m.graphSel}, typeDefinition(dsl, m.graphSel)...)
	if len(want) == 1 {
		want = append(want, "no relations")
	}
	for _, d := range want {
		if !strings.Contains(below, d) {
			t.Errorf("%q missing below the diagram:\n%s", d, belowDiagram(m))
		}
	}
}

func TestSelectedTypeDefinitionSitsUnderTheDiagram(t *testing.T) {
	dsl := sampleDSL(t, "github")
	m := openWithDefinition(t, "github", 160, 45)
	seen := map[string]bool{m.(Model).graphSel: true}
	checkDefinition(t, m.(Model), dsl)
	for range m.(Model).graphBounds {
		m, _ = m.Update(key("tab"))
		seen[m.(Model).graphSel] = true
		checkDefinition(t, m.(Model), dsl)
	}
	if !seen["user"] || !seen["repo"] {
		t.Fatalf("tab did not reach every type: %v", seen)
	}
}

// One window goes through the sizes: the panel is there while the diagram keeps
// eight rows, and it never hides the selected card.
func TestDefinitionAtEverySize(t *testing.T) {
	m := openWithDefinition(t, "github", 150, 42)
	for m.(Model).graphSel != "repo" {
		m, _ = m.Update(key("tab"))
	}
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}, {40, 10}, {150, 42}} {
		m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		got := m.(Model)
		_, h := got.contentSize()
		if rows := strings.Count(got.sectionBody(), "\n") + 1; rows > h {
			t.Errorf("%v: body is %d rows, pane %d", size, rows, h)
		}
		b, ok := got.cardBounds("repo")
		require.True(t, ok)
		// Under the diagram's rows go a blank one and four of panel; a card
		// that could stay whole above them is not cut for it.
		body := got.graphBodyHeight()
		fits := body >= graphDetailMinGraph+1+4 && (b.H > body || body >= b.H+1+4)
		assert.Equal(t, fits, got.graphDetailRows > 0, "%v: body %d, card %d", size, body, b.H)
		if got.graphDetailRows == 0 {
			assert.Equal(t, got.graphBodyHeight(), got.graphVP.Height(), "%v", size)
			continue
		}
		assert.GreaterOrEqual(t, got.graphVP.Height(), graphDetailMinGraph, "%v", size)
		assert.Contains(t, belowDiagram(got), "type repo", "%v", size)
		top, rows := got.graphVP.YOffset(), got.graphVP.Height()
		assert.GreaterOrEqual(t, b.Y, top, "%v: title above the view", size)
		assert.LessOrEqual(t, b.Y+b.H, top+rows, "%v: card %v cut by the panel, view %d+%d", size, b, top, rows)
	}
}

// Every type of a model, one window resized: the selected card is whole after
// tab and after a resize whenever the body can hold it, and else starts in view.
func TestTheSelectedCardIsWholeWheneverItFits(t *testing.T) {
	for _, name := range []string{"github", "custom-roles"} {
		m := openWithDefinition(t, name, 150, 42)
		check := func(after string) {
			got := m.(Model)
			b, ok := got.cardBounds(got.graphSel)
			require.True(t, ok)
			top, rows := got.graphVP.YOffset(), got.graphVP.Height()
			at := fmt.Sprintf("%s %dx%d %s %s: card %+v, view %d+%d, body %d", name, got.width, got.height, after, got.graphSel, b, top, rows, got.graphBodyHeight())
			assert.GreaterOrEqual(t, b.Y, top, at)
			if b.H <= got.graphBodyHeight() {
				assert.LessOrEqual(t, b.Y+b.H, top+rows, at)
			} else {
				assert.Less(t, b.Y, top+rows, at)
			}
		}
		sizes := [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}}
		for range m.(Model).graphBounds {
			m, _ = m.Update(key("tab"))
			for _, size := range sizes {
				m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				check("resize")
			}
			for _, size := range sizes {
				m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				for range m.(Model).graphBounds {
					m, _ = m.Update(key("tab"))
					check("tab")
				}
			}
		}
	}
}

func TestKeysScrollALongDefinition(t *testing.T) {
	m := openWithDefinition(t, "github", 80, 24).(Model)
	for m.graphSel != "repo" {
		m = press(t, m, "tab")
	}
	require.Positive(t, m.graphDetailRows)
	at := m.graphTarget
	m = press(t, m, "J")
	assert.Equal(t, wheelRows, m.graphDetailTop)
	for range 10 {
		m = press(t, m, "J")
	}
	assert.Contains(t, words(belowDiagram(m)), "repo_writer from owner")
	end := m.graphDetailTop
	m = press(t, m, "K")
	assert.Equal(t, end-wheelRows, m.graphDetailTop)
	assert.Equal(t, at, m.graphTarget, "the diagram stays")
}

func TestDefineRowsHangUnderRelations(t *testing.T) {
	m := openWithDefinition(t, "github", 150, 42).(Model)
	for m.graphSel != "repo" {
		m = press(t, m, "tab")
	}
	for _, l := range m.graphDetail(120) {
		if s := ansi.Strip(l); strings.Contains(s, "define ") {
			assert.True(t, strings.HasPrefix(s, "    define "), "%q", s)
		}
	}
}

func TestAResizeDropsAPressedCard(t *testing.T) {
	m := openWithDefinition(t, "github", 150, 42).(Model)
	x, y := regionAt(t, m, cardOf(t, m, "organization"))
	m.guard = hit.Repeat{}
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	m = feed(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	assert.Nil(t, m.drag)
}

func TestDefinitionNeedsRoomForTheDiagram(t *testing.T) {
	for _, size := range [][2]int{{100, 16}, {60, 16}, {40, 10}} {
		m := openWithDefinition(t, "github", size[0], size[1]).(Model)
		if m.graphDetailRows != 0 {
			t.Errorf("%v: definition shown:\n%s", size, seen(m))
		}
		if m.graphVP.Height() != m.graphBodyHeight() {
			t.Errorf("%v: viewport %d rows, body %d", size, m.graphVP.Height(), m.graphBodyHeight())
		}
	}
}

// A diagram that scrolls anyway gives up one more row, so the panel does not
// touch the command bar.
func TestAScrollingDiagramLeavesARowUnderTheDefinition(t *testing.T) {
	m := openWithDefinition(t, "github", 100, 24).(Model)
	for m.graphSel != "team" {
		m = press(t, m, "tab")
	}
	require.Positive(t, m.graphDetailRows)
	require.Greater(t, m.graphCache.Rows(), m.graphVP.Height(), "setup: the diagram fits")
	assert.Equal(t, 2, m.graphBodyHeight()-m.graphVP.Height()-m.graphDetailRows, "one row above the panel, one under it")
}

func TestALongDefinitionScrolls(t *testing.T) {
	m := openWithDefinition(t, "github", 80, 24).(Model)
	for m.graphSel != "repo" {
		m = press(t, m, "tab")
	}
	require.Positive(t, m.graphDetailRows)
	require.Contains(t, belowDiagram(m), "type repo")
	require.NotContains(t, words(belowDiagram(m)), "repo_writer from owner")
	sel, at := m.graphSel, m.graphTarget
	m = wheelID(t, m, "scroll:definition", 1)
	assert.Equal(t, wheelRows, m.graphDetailTop)
	m = wheelID(t, m, "scroll:definition", 20)
	assert.Contains(t, words(belowDiagram(m)), "repo_writer from owner", "the last line")
	assert.Equal(t, sel, m.graphSel)
	assert.Equal(t, at, m.graphTarget, "the diagram stays")

	// The scrollbar drags, back to the top.
	x, y := regionAt(t, m, "scrollbar:definition")
	m.guard = hit.Repeat{}
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	m = feed(t, m, tea.MouseMotionMsg{X: x, Y: 0, Button: tea.MouseLeft})
	assert.Zero(t, m.graphDetailTop)

	// Another type starts at its top.
	m = wheelID(t, m, "scroll:definition", 1)
	m = press(t, press(t, m, "tab"), "shift+tab")
	assert.Zero(t, m.graphDetailTop)
}

// The card rise draws cards late and a row low; the definition stays put.
func TestDefinitionHoldsStillWhileCardsRise(t *testing.T) {
	settled := openWithDefinition(t, "github", 160, 45).(Model)
	prev := motion.Enable(true)
	t.Cleanup(func() { motion.Enable(prev) })
	rising := openWithDefinition(t, "github", 160, 45).(Model)
	if !rising.graphAnimating() {
		t.Fatal("setup: the cards are not rising")
	}
	if rising.graphVP.Height() != settled.graphVP.Height() || rising.graphDetailRows != settled.graphDetailRows {
		t.Errorf("mid-rise the viewport has %d rows, settled %d", rising.graphVP.Height(), settled.graphVP.Height())
	}
}

func TestClickOnTheDefinitionDoesNothing(t *testing.T) {
	m := openWithDefinition(t, "github", 160, 45)
	mm := m.(Model)
	if mm.graphDetailRows == 0 {
		t.Fatal("setup: no definition")
	}
	// A card reaching under the viewport's end, as one scrolled out of it would.
	mm.graphBounds = append(mm.graphBounds, fga.CardBounds{Type: "ghost", X: 0, Y: mm.graphVP.Height(), W: 40, H: 6})
	sel, expanded := mm.graphSel, expandedCount(mm)
	bx, by := mm.sh.MainBodyOrigin()
	for dy := 0; dy < 4; dy++ {
		m2, _ := tea.Model(mm).Update(tea.MouseClickMsg{X: bx + 1, Y: by + mm.graphHeaderHeight() + mm.graphVP.Height() + dy, Button: tea.MouseLeft})
		if got := m2.(Model); got.graphSel != sel || expandedCount(got) != expanded {
			t.Fatalf("row %d: selected %q, %d expanded", dy, got.graphSel, expandedCount(got))
		}
	}
}

func TestDefinitionIsSanitised(t *testing.T) {
	m := openWithDefinition(t, "github", 160, 45).(Model)
	m.modelDSL = "type repo\n  relations\n    define a: [user] \x1b]0;pwned\x07 or " + strings.Repeat("世界", 80) + "\x1b[2J\n"
	m.graphSel = "repo"
	for _, w := range []int{14, 30, 81} {
		m.graphDetailRows = 100
		got := hit.Strip(m.definitionPanel(w))
		if strings.Contains(got, "\x1b]") || strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\x07") {
			t.Errorf("w=%d: escapes reach the view: %q", w, got)
		}
		if !strings.Contains(ansi.Strip(got), "世") {
			t.Errorf("w=%d: definition missing: %q", w, got)
		}
		for _, l := range strings.Split(got, "\n") {
			if n := ansi.StringWidth(l); n > w {
				t.Errorf("w=%d: row is %d cells: %q", w, n, l)
			}
		}
	}
}

func TestDefinitionFollowsTheModel(t *testing.T) {
	m := openWithDefinition(t, "github", 160, 45)
	dsl := strings.Replace(sampleDSL(t, "github"), "define admin:", "define superadmin:", 1)
	m, _ = m.Update(modelLoadedMsg{modelID: "m2", graph: sampleModelGraph(t, "github"), dsl: dsl})
	for m.(Model).graphSel != "repo" {
		m, _ = m.Update(key("tab"))
	}
	if got := m.(Model).sectionBody(); !strings.Contains(words(got), "define superadmin:") {
		t.Errorf("old model's definition:\n%s", ansi.Strip(got))
	}
	// The cost view has none.
	m, _ = m.Update(key("v"))
	if got := m.(Model).graphDetailRows; got != 0 {
		t.Errorf("cost view shows a definition of %d rows", got)
	}
}

// Whatever changes while the cards rise, the screen is the one a diagram drawn
// without motion gets: nothing about the settled height is left over.
func TestDefinitionFollowsChangesDuringTheRise(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"resize": tea.WindowSizeMsg{Width: 120, Height: 40},
		"expand": key("E"),
		"model":  modelLoadedMsg{modelID: "n", graph: sampleModelGraph(t, "gdrive"), dsl: sampleDSL(t, "gdrive")},
	} {
		t.Run(name, func(t *testing.T) {
			settled := openWithDefinition(t, "github", 160, 45)
			settled, _ = settled.Update(msg)
			prev := motion.Enable(true)
			t.Cleanup(func() { motion.Enable(prev) })
			rising := openWithDefinition(t, "github", 160, 45)
			if r := rising.(Model); !r.graphAnimating() {
				t.Fatal("setup: the cards are not rising")
			}
			rising, _ = rising.Update(msg)
			want, got := settled.(Model), rising.(Model)
			if got.graphVP.Height() != want.graphVP.Height() || got.graphDetailRows != want.graphDetailRows {
				t.Errorf("viewport %d rows, without motion %d", got.graphVP.Height(), want.graphVP.Height())
			}
		})
	}
}

func TestModelScreenWithNothingToDefine(t *testing.T) {
	empty := fga.ParseModel(&openfga.AuthorizationModel{ID: "e", SchemaVersion: "1.1"})
	m := newTestModel()
	m = pump(t, m, key("3"))
	m, _ = m.Update(modelLoadedMsg{modelID: "e", graph: empty})
	none := m.(Model)
	assert.NotEmpty(t, none.viewString())
	assert.Zero(t, none.graphDetailRows, "no types")

	unpicked := openWithDefinition(t, "github", 160, 45).(Model)
	unpicked.graphSel = ""
	unpicked.resize()
	unpicked.renderGraph()
	assert.NotEmpty(t, unpicked.viewString())
	assert.Zero(t, unpicked.graphDetailRows, "no type selected")
}

// With room for the longest definition, moving the selection moves neither the
// panel nor the diagram above it.
func TestDefinitionPanelKeepsItsHeight(t *testing.T) {
	m := openWithDefinition(t, "github", 160, 45).(Model)
	rows, height := m.graphDetailRows, m.graphVP.Height()
	require.Positive(t, rows)
	top := m.graphBounds[0].Y
	for range m.graphBounds {
		m = press(t, m, "tab")
		assert.Equal(t, rows, m.graphDetailRows, m.graphSel)
		assert.Equal(t, height, m.graphVP.Height(), m.graphSel)
		assert.Equal(t, top, m.graphBounds[0].Y, m.graphSel)
	}
}

// The definition is hidden until it is asked for, and stays as it was left.
func TestTheDefinitionIsHiddenUntilAskedFor(t *testing.T) {
	m := openSampleWithDSL(t, "github", 174, 32).(Model)
	require.NotEmpty(t, m.graphSel)
	assert.Zero(t, m.graphDetailRows)
	assert.Equal(t, m.graphBodyHeight(), m.graphVP.Height(), "the diagram has all the rows")
	assert.Contains(t, statusRow(m), "d definition")

	ways := map[string]func(Model) Model{
		"key":  func(m Model) Model { return press(t, m, "d") },
		"hint": func(m Model) Model { return clickText(t, m, "definition") },
		"palette": func(m Model) Model {
			for _, name := range []string{"Show the type's definition", "Hide the type's definition"} {
				if row, ok := paletteRow(m, name); ok {
					nm, _ := row.run(m)
					return nm.(Model)
				}
			}
			t.Fatal("no palette row")
			return m
		},
	}
	for name, toggle := range ways {
		shown := toggle(m)
		assert.Contains(t, belowDiagram(shown), "type "+shown.graphSel, name)
		assert.Equal(t, "open", shown.cli.Config.Definition, name)
		assert.Contains(t, statusRow(shown), "d hide definition", name)

		hidden := toggle(shown)
		assert.Zero(t, hidden.graphDetailRows, name)
		assert.Equal(t, "closed", hidden.cli.Config.Definition, name)
	}

	shown := press(t, m, "d")
	assert.Zero(t, clickText(t, shown, "▾ hide").graphDetailRows, "its own button")
}

func TestTheDefinitionKeyWithNothingToShow(t *testing.T) {
	small := press(t, openSampleWithDSL(t, "github", 40, 10).(Model), "tab")
	assert.NotContains(t, strings.Join(small.actionHints(), "|"), "definition")
	small = press(t, small, "d")
	assert.Contains(t, seen(small), "No room for the definition")
	assert.Empty(t, small.cli.Config.Definition, "nothing is saved")

	cost := press(t, press(t, openSampleWithDSL(t, "github", 174, 32).(Model), "v"), "d")
	assert.Empty(t, cost.cli.Config.Definition, "the cost view has no definition")
}
