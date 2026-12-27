package playground

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func sampleDSL(t *testing.T, name string) string {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/" + name + "/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	return string(dsl)
}

// openSampleWithDSL is openSample with the model's text, which the
// Definition tab is read from.
func openSampleWithDSL(t *testing.T, name string, w, h int) tea.Model {
	t.Helper()
	m := openSample(t, name, w, h)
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

func TestAResizeDropsAPressedCard(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	x, y := regionAt(t, m, cardOf(t, m, "organization"))
	m.guard = hit.Repeat{}
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	m = feed(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	assert.Nil(t, m.drag)
}

// definitionOpen is the relation panel of repo#admin on its Definition tab.
func definitionOpen(t *testing.T, w, h int) Model {
	t.Helper()
	m := openSampleWithDSL(t, "github", w, h).(Model)
	for m.graphSel != "repo" {
		m = press(t, m, "tab")
	}
	m = pressAll(t, m, "d", "down")
	require.Equal(t, "repo#admin", relationShown(m))
	return m
}

// panelRows is the panel's rows that scroll.
func panelRows(m Model) string { return ansi.Strip(hit.Strip(m.sidePanel().Body)) }

// markedRows is the rows of the definition with the mark of the open relation.
func markedRows(m Model) string {
	var rows []string
	for _, l := range strings.Split(panelRows(m), "\n") {
		if strings.Contains(l, icons.Bar()) {
			rows = append(rows, strings.ReplaceAll(l, icons.Bar(), ""))
		}
	}
	return words(strings.Join(rows, " "))
}

func TestTheRelationPanelHasTwoTabs(t *testing.T) {
	m := openSampleWithDSL(t, "github", 141, 38).(Model)
	for m.graphSel != "repo" {
		m = press(t, m, "tab")
	}
	assert.NotContains(t, seen(m), "Explanation")

	m = pressAll(t, m, "enter", "down")
	assert.Contains(t, seen(m), "Explanation")
	assert.Contains(t, seen(m), "Definition")
	assert.NotContains(t, panelRows(m), "define ", "it opens on the explanation")
	assert.Contains(t, statusRow(m), "d definition")
	explained := panelRows(m)

	ways := map[string][2]func(Model) Model{
		"key": {
			func(m Model) Model { return press(t, m, "d") },
			func(m Model) Model { return press(t, m, "d") },
		},
		"tab": {
			func(m Model) Model { return clickText(t, m, "Definition") },
			func(m Model) Model { return clickText(t, m, "Explanation") },
		},
		"palette": {
			func(m Model) Model { return runPalette(t, m, "Show the type's definition") },
			func(m Model) Model { return runPalette(t, m, "Explain the relation") },
		},
	}
	for name, way := range ways {
		def := way[0](m)
		assert.Equal(t, "repo#admin", relationShown(def), name)
		for _, d := range append([]string{"type repo relations"}, typeDefinition(def.modelDSL, "repo")...) {
			assert.Contains(t, strings.ReplaceAll(words(panelRows(def)), icons.Bar()+" ", ""), d, name)
		}
		assert.Equal(t, "define admin: [user, team#member] or repo_admin from owner", markedRows(def), name)
		assert.Contains(t, statusRow(def), "d explanation", name)
		assert.Equal(t, "open", def.cli.Config.Definition, name)
		assert.Contains(t, seen(def), "Write a tuple", name)

		back := way[1](def)
		assert.Equal(t, explained, panelRows(back), name)
		assert.Equal(t, "closed", back.cli.Config.Definition, name)
	}
}

func runPalette(t *testing.T, m Model, title string) Model {
	t.Helper()
	row, ok := paletteRow(m, title)
	require.True(t, ok, title)
	nm, _ := row.run(m)
	return nm.(Model)
}

// A define line fills its first row, and only the later ones hang in.
func TestAWrappedDefineLineFillsItsFirstRow(t *testing.T) {
	line := "define admin: [user, team#member] or repo_admin from owner"
	want := []string{"define admin: [user, team#member] or", "    repo_admin from owner"}
	assert.Equal(t, want, hangingWrap(line, 36))
	styled := hangingWrap(dsl.Highlight(line), 36)
	for i := range styled {
		styled[i] = ansi.Strip(styled[i])
	}
	assert.Equal(t, want, styled)
	assert.Equal(t, []string{"abcdefgh", "    ijkl", "    mn"}, hangingWrap("abcdefghijklmn", 8))
}

// The tab stays while the relations are walked, and is there again next time.
func TestTheDefinitionTabStays(t *testing.T) {
	m := definitionOpen(t, 141, 38)
	for _, f := range m.graph.Facts("repo")[2:] {
		m = press(t, m, "down")
		assert.Equal(t, "repo#"+f.Name, relationShown(m))
		assert.True(t, strings.HasPrefix(markedRows(m), "define "+f.Name+":"), "%s: %q", f.Name, markedRows(m))
	}
	m = press(t, m, "tab")
	assert.Contains(t, panelRows(m), "type "+m.graphSel)

	m = pressAll(t, m, "esc", "enter")
	assert.Contains(t, panelRows(m), "type "+m.graphSel, "it opens as it was left")
	m = pressAll(t, m, "esc", "d")
	assert.Contains(t, panelRows(m), "type "+m.graphSel, "d opens it on the definition")
	assert.Equal(t, "open", m.cli.Config.Definition)
}

// The define line of the open relation is always in view, whichever way the
// panel came to it, and the first brings the head of the type along.
func TestTheOpenDefineLineIsInView(t *testing.T) {
	inView := func(m Model, at string) {
		p := m.sidePanel()
		rows := strings.Split(panelRows(m), "\n")
		for i, l := range rows {
			if strings.Contains(l, icons.Bar()) {
				assert.GreaterOrEqual(t, i, p.Scroll, at)
				assert.Less(t, i, p.Scroll+m.sh.PanelRows(p), at)
			}
		}
		assert.NotEmpty(t, markedRows(m), at)
	}
	for _, size := range [][2]int{{141, 14}, {80, 14}, {60, 16}} {
		m := definitionOpen(t, size[0], size[1])
		require.Positive(t, m.sh.PanelMaxScroll(m.sidePanel()), "setup: nothing to scroll at %v", size)
		n := len(m.graph.Facts("repo"))
		for range n {
			inView(m, relationShown(m))
			m = press(t, m, "down")
		}
		again := pressAll(t, m, "d", "d")
		inView(again, "after the tabs")
		inView(sized(t, m, 60, 14), "after a resize")
		for range n {
			m = press(t, m, "up")
			inView(m, relationShown(m))
		}
		assert.Zero(t, m.sidePanel().Scroll)

		m = press(t, m, "pgdown")
		assert.Positive(t, m.sidePanel().Scroll, "the page keys scroll it")
	}
}

// The definition has nothing to choose, so the keys are never inside it.
func TestTheDefinitionIsNotSteppedInto(t *testing.T) {
	m := openSampleWithDSL(t, "github", 141, 38).(Model)
	m = pressAll(t, m, "enter", "right")
	require.True(t, m.rel.inside)
	m = press(t, m, "d")
	assert.False(t, m.rel.inside)
	assert.NotContains(t, statusRow(m), "look inside")
	was := relationShown(m)
	m = pressAll(t, m, "right", "enter")
	assert.False(t, m.rel.inside)
	assert.Equal(t, was, relationShown(m))
}

func TestTheDefinitionKeyWithNothingToShow(t *testing.T) {
	m := openSampleWithDSL(t, "github", 141, 38).(Model)
	for m.graphSel != "user" {
		m = press(t, m, "tab")
	}
	assert.NotContains(t, statusRow(m), "d definition")
	m = press(t, m, "d")
	assert.False(t, m.relationOpen())
	assert.Contains(t, seen(m), "user has no relations")
	assert.Empty(t, m.cli.Config.Definition, "nothing is saved")

	cost := press(t, openSampleWithDSL(t, "github", 141, 38).(Model), "v")
	assert.Contains(t, statusRow(cost), "d definition")
	cost = press(t, cost, "d")
	assert.Zero(t, cost.graphView, "the panel stands beside the diagram")
	assert.True(t, cost.relationOpen())
	assert.Contains(t, panelRows(cost), "type "+cost.graphSel)

	noText := openSample(t, "github", 141, 38).(Model)
	noText.modelDSL = ""
	noText = press(t, noText, "d")
	assert.Contains(t, words(panelRows(noText)), "This model has no text to show.")
}

func TestDefinitionIsSanitised(t *testing.T) {
	m := definitionOpen(t, 141, 38)
	m.modelDSL = "type repo\n  relations\n    define admin: [user] \x1b]0;pwned\x07 or " + strings.Repeat("世界", 80) + "\x1b[2J\n"
	for _, w := range []int{14, 30, 81} {
		_, rows := m.relationSheetAt(w)
		require.NotEmpty(t, rows)
		var all string
		for _, r := range rows {
			assert.LessOrEqual(t, ansi.StringWidth(r.text), w, "%q", r.text)
			all += r.text + "\n"
		}
		assert.NotContains(t, all, "\x1b]")
		assert.NotContains(t, all, "\x1b[2J")
		assert.NotContains(t, all, "\x07")
		assert.Contains(t, ansi.Strip(all), "世")
	}
}

func TestDefinitionFollowsTheModel(t *testing.T) {
	m := definitionOpen(t, 141, 38)
	text := strings.Replace(sampleDSL(t, "github"), "define admin: [user,", "define admin: [user, user:*,", 1)
	m = feed(t, m, modelLoadedMsg{modelID: "m2", graph: sampleModelGraph(t, "github"), dsl: text})
	assert.Contains(t, words(panelRows(m)), "define admin: [user, user:*,")
}
