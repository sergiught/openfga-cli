package playground

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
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

// checkDefinition reports whether the body shows the selected type's rule and
// all of its definitions below the diagram.
func checkDefinition(t *testing.T, m Model, dsl string) {
	t.Helper()
	_, h := m.contentSize()
	body := m.sectionBody()
	if rows := strings.Count(body, "\n") + 1; rows > h {
		t.Errorf("body is %d rows, pane %d", rows, h)
	}
	lines := strings.Split(ansi.Strip(body), "\n")
	below := strings.Join(lines[min(len(lines), m.graphHeaderHeight()+m.graphVP.Height()):], "\n")
	rule := strings.SplitN(strings.TrimLeft(below, "\n"), "\n", 2)[0]
	if !strings.Contains(rule, m.graphSel) || !strings.Contains(rule, "─") {
		t.Errorf("no rule naming %q below the diagram:\n%s", m.graphSel, body)
	}
	defs := typeDefinition(dsl, m.graphSel)
	if len(defs) == 0 {
		defs = []string{"no relations"}
	}
	for _, d := range defs {
		if !strings.Contains(words(below), d) {
			t.Errorf("%q missing below the diagram:\n%s", d, body)
		}
	}
}

func TestSelectedTypeDefinitionFillsTheEmptyRows(t *testing.T) {
	dsl := sampleDSL(t, "github")
	m := openSampleWithDSL(t, "github", 160, 45)
	first := m.(Model).graphSel
	checkDefinition(t, m.(Model), dsl)
	seen := map[string]bool{first: true}
	for range m.(Model).graphBounds {
		m, _ = m.Update(key("tab"))
		seen[m.(Model).graphSel] = true
		checkDefinition(t, m.(Model), dsl)
	}
	if !seen["user"] || !seen["repo"] {
		t.Fatalf("tab did not reach every type: %v", seen)
	}
}

func TestDefinitionNeedsEmptyRows(t *testing.T) {
	for _, size := range [][2]int{{100, 16}, {40, 10}} {
		m := openSampleWithDSL(t, "github", size[0], size[1]).(Model)
		if m.graphDetailView != "" {
			t.Errorf("%v: definition shown:\n%s", size, m.graphDetailView)
		}
		if m.graphVP.Height() != m.graphBodyHeight() {
			t.Errorf("%v: viewport %d rows, body %d", size, m.graphVP.Height(), m.graphBodyHeight())
		}
	}
}

func TestDefinitionFollowsAResize(t *testing.T) {
	m := openSampleWithDSL(t, "github", 160, 45)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 16})
	if got := m.(Model); got.graphDetailView != "" || got.graphVP.Height() != got.graphBodyHeight() {
		t.Fatalf("small pane: %d-row viewport, definition %q", got.graphVP.Height(), got.graphDetailView)
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	checkDefinition(t, m.(Model), sampleDSL(t, "github"))
}

// The card rise draws cards late and a row low; the definition stays put.
func TestDefinitionHoldsStillWhileCardsRise(t *testing.T) {
	settled := openSampleWithDSL(t, "github", 160, 45).(Model)
	prev := motion.Enable(true)
	t.Cleanup(func() { motion.Enable(prev) })
	rising := openSampleWithDSL(t, "github", 160, 45).(Model)
	if !rising.graphAnimating() {
		t.Fatal("setup: the cards are not rising")
	}
	if rising.graphVP.Height() != settled.graphVP.Height() || rising.graphDetailView != settled.graphDetailView {
		t.Errorf("mid-rise the viewport has %d rows, settled %d", rising.graphVP.Height(), settled.graphVP.Height())
	}
}

func TestDefinitionSaysWhatIsLeftOut(t *testing.T) {
	m := openSampleWithDSL(t, "github", 160, 45).(Model)
	m.graphSel = "repo"
	defs := typeDefinition(m.modelDSL, "repo")
	w, _ := m.contentSize()
	got := strings.Split(ansi.Strip(m.graphDetail(w, 5)), "\n")
	if len(got) != 5 || got[4] != "… 3 more · e shows the model" {
		t.Fatalf("got %q", got)
	}
	for i, d := range defs[:3] {
		if strings.TrimRight(got[i+1], " ") != d {
			t.Errorf("row %d = %q, want %q whole", i+1, got[i+1], d)
		}
	}
	// A definition that wraps is left out whole, and with nothing whole to
	// show there is no rule either.
	if narrow := m.graphDetail(30, 3); narrow != "" {
		t.Errorf("cut definition:\n%s", ansi.Strip(narrow))
	}
	for _, rows := range []int{0, 1, 2} {
		if s := m.graphDetail(w, rows); s != "" {
			t.Errorf("rows=%d: %q", rows, ansi.Strip(s))
		}
	}
	// Continuations hang four cells in.
	wrapped := strings.Split(ansi.Strip(m.graphDetail(30, 40)), "\n")
	if !strings.HasPrefix(wrapped[2], "    ") || strings.HasPrefix(wrapped[1], " ") {
		t.Errorf("no hanging indent: %q", wrapped)
	}
}

func TestClickOnTheDefinitionDoesNothing(t *testing.T) {
	m := openSampleWithDSL(t, "github", 160, 45)
	mm := m.(Model)
	if mm.graphDetailView == "" {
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
	m := openSampleWithDSL(t, "github", 160, 45).(Model)
	m.modelDSL = "type repo\n  relations\n    define a: [user] \x1b]0;pwned\x07 or " + strings.Repeat("世界", 80) + "\x1b[2J\n"
	m.graphSel = "repo"
	for _, w := range []int{9, 30, 81} {
		got := m.graphDetail(w, 100)
		if strings.Contains(got, "\x1b]") || strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\x07") {
			t.Errorf("w=%d: escapes reach the view: %q", w, got)
		}
		if !strings.Contains(ansi.Strip(got), "世界") {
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
	m := openSampleWithDSL(t, "github", 160, 45)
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
	if got := m.(Model).graphDetailView; got != "" {
		t.Errorf("cost view shows a definition:\n%s", got)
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
			settled := openSampleWithDSL(t, "github", 160, 45)
			settled, _ = settled.Update(msg)
			prev := motion.Enable(true)
			t.Cleanup(func() { motion.Enable(prev) })
			rising := openSampleWithDSL(t, "github", 160, 45)
			if r := rising.(Model); !r.graphAnimating() {
				t.Fatal("setup: the cards are not rising")
			}
			rising, _ = rising.Update(msg)
			want, got := settled.(Model), rising.(Model)
			if got.graphVP.Height() != want.graphVP.Height() || got.graphDetailView != want.graphDetailView {
				t.Errorf("viewport %d rows, without motion %d", got.graphVP.Height(), want.graphVP.Height())
			}
		})
	}
}
