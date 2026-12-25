package playground

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// TestGraphViewFitsPane renders every bundled sample model in the model
// section at main-pane widths 44-160 and requires every visible graph line
// (pinned legend and viewport rows) to fit the pane, and the frame to too.
func TestGraphViewFitsPane(t *testing.T) {
	graphs := map[string]fga.Graph{"sample": sampleGraph(), "large": largeGraph()}
	files, err := filepath.Glob("../../fga/testdata/*.fga")
	if err != nil {
		t.Fatal(err)
	}
	samples, err := filepath.Glob("../../sandbox/samples/*/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, samples...)
	if len(files) == 0 {
		t.Fatal("no sample models found")
	}
	for _, f := range files {
		dsl, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := transformer.TransformDSLToJSON(string(dsl))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var model openfga.AuthorizationModel
		if err := json.Unmarshal([]byte(raw), &model); err != nil {
			t.Fatal(err)
		}
		graphs[filepath.Base(filepath.Dir(f))+"/"+filepath.Base(f)] = fga.ParseModel(&model)
	}
	for name, g := range graphs {
		for _, variant := range []string{"base", "pan", "weighted", "panall"} {
			t.Run(name+"/"+variant, func(t *testing.T) {
				t.Parallel()
				m := newTestModel()
				// One window goes through the widths: a resize keeps the layout,
				// which costs far more than drawing it.
				for i, w := range []int{44, 60, 80, 120, 160} {
					m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 45})
					if i == 0 {
						m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: g})
						m, _ = m.Update(key("3"))
						switch variant {
						case "pan":
							m, _ = m.Update(key("enter"))
						case "weighted":
							m, _ = m.Update(key("enter"))
							m, _ = m.Update(key("v"))
						case "panall":
							m, _ = m.Update(key("enter"))
							m, _ = m.Update(key("E"))
						}
					}
					for range map[string]int{"pan": 80, "panall": 20}[variant] {
						m, _ = m.Update(key("right"))
					}
					mm := m.(Model)
					pw, _ := mm.contentSize()
					check := func(what, s string) {
						for i, l := range strings.Split(s, "\n") {
							if got := ansi.StringWidth(l); got > pw {
								t.Errorf("w=%d %s line %d is %d cells, pane %d: %q", w, what, i, got, pw, ansi.Strip(l))
								return
							}
						}
					}
					check("header", mm.graphHeader)
					check("viewport", mm.graphVP.View())
					for i, l := range strings.Split(mm.viewString(), "\n") {
						if got := ansi.StringWidth(l); got != w {
							t.Errorf("w=%d frame row %d is %d cells", w, i, got)
							break
						}
					}
				}
			})
		}
	}
}

func TestGraphAnimFitsPane(t *testing.T) {
	prev := motion.Enable(true)
	defer motion.Enable(prev)
	for _, w := range []int{80, 120, 150, 160} {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 45})
		m, _ = m.Update(key("3"))
		m, _ = m.Update(modelLoadedMsg{modelID: "m2", graph: stressGraph(t)})
		mm := m.(Model)
		pw, _ := mm.contentSize()
		for _, l := range strings.Split(mm.graphVP.View(), "\n") {
			if got := ansi.StringWidth(l); got > pw {
				t.Errorf("w=%d viewport line %d > pane %d: %q", w, got, pw, ansi.Strip(l))
				break
			}
		}
		for i, l := range strings.Split(mm.viewString(), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("w=%d frame row %d is %d", w, i, got)
				break
			}
		}
	}
}

// openSample is one bundled sample, loaded into a playground
// of the given size showing the model pane.
func openSample(t *testing.T, name string, w, h int) tea.Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: sampleModelGraph(t, name)})
	m, _ = m.Update(key("3"))
	return m
}

func sampleModelGraph(t *testing.T, name string) fga.Graph {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/" + name + "/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := transformer.TransformDSLToJSON(string(dsl))
	if err != nil {
		t.Fatal(err)
	}
	var model openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(raw), &model); err != nil {
		t.Fatal(err)
	}
	return fga.ParseModel(&model)
}

// diagramWidth is the widest drawn line of the model viewport's content.
func diagramWidth(m Model) int {
	w := 0
	for _, l := range strings.Split(m.graphVP.GetContent(), "\n") {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

// expandedCount is how many cards show their relation detail.
func expandedCount(m Model) int {
	n := 0
	for _, on := range m.graphExpanded {
		if on {
			n++
		}
	}
	return n
}

func TestSmallModelsOpenFitted(t *testing.T) {
	expanded := map[string]bool{
		"expenses": true, "github": true, "slack": true, "temporal-access": true,
		"custom-roles": false, "gdrive": false, "multitenant-rbac": false,
	}
	for name, all := range expanded {
		t.Run(name, func(t *testing.T) {
			m := openSample(t, name, 160, 45).(Model)
			pw, _ := m.contentSize()
			if got := diagramWidth(m); got > pw {
				t.Errorf("diagram is %d cells, pane %d", got, pw)
			}
			want := 0
			if all {
				want = len(m.graph.Types)
			}
			if got := expandedCount(m); got != want {
				t.Errorf("%d cards expanded, want %d", got, want)
			}
		})
	}
}

func TestResizeRefitsUntilTheUserChooses(t *testing.T) {
	m := openSample(t, "github", 160, 45)
	all := len(m.(Model).graph.Types)
	resize := func(w int) Model {
		t.Helper()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 45})
		return m.(Model)
	}
	if got := expandedCount(m.(Model)); got != all {
		t.Fatalf("at 160: %d cards expanded, want %d", got, all)
	}
	if got := expandedCount(resize(100)); got != 0 {
		t.Fatalf("at 100: %d cards expanded, want none", got)
	}
	if got := expandedCount(resize(160)); got != all {
		t.Fatalf("back at 160: %d cards expanded, want %d", got, all)
	}
	// Selecting a card is not a choice about expansion.
	resize(100)
	m, _ = m.Update(key("tab"))
	if got := expandedCount(resize(160)); got != all {
		t.Fatalf("after tab: %d cards expanded, want %d", got, all)
	}
	resize(100)
	m, _ = m.Update(key("enter"))
	chosen := maps.Clone(m.(Model).graphExpanded)
	if expandedCount(m.(Model)) != 1 {
		t.Fatalf("setup: enter left %v", chosen)
	}
	if got := resize(160).graphExpanded; !maps.Equal(got, chosen) {
		t.Errorf("growing changed the user's expansion: %v, want %v", got, chosen)
	}
}

// selectedCardInView fails unless the whole width of the selected card and its
// title row are on screen.
func selectedCardInView(t *testing.T, m Model) {
	t.Helper()
	b, ok := m.cardBounds(m.graphSel)
	if !ok {
		t.Fatalf("no bounds for %q", m.graphSel)
	}
	x, y := m.graphVP.XOffset(), m.graphVP.YOffset()
	if b.X < x || b.X+b.W > x+m.graphVP.Width() {
		t.Errorf("%s at columns %d..%d, viewport shows %d..%d", m.graphSel, b.X, b.X+b.W, x, x+m.graphVP.Width())
	}
	if b.Y < y || b.Y >= y+m.graphVP.Height() {
		t.Errorf("%s title row %d, viewport shows %d..%d", m.graphSel, b.Y, y, y+m.graphVP.Height())
	}
}

func TestResizeKeepsTheSelectedCardInView(t *testing.T) {
	for _, name := range []string{"github", "multitenant-rbac"} {
		t.Run("grow/"+name, func(t *testing.T) {
			m := openSample(t, name, 56, 30)
			m, _ = m.Update(key("tab"))
			m, _ = m.Update(key("tab"))
			for range 20 {
				m, _ = m.Update(key("right"))
			}
			if mm := m.(Model); mm.graphVP.XOffset() == 0 {
				t.Fatal("setup: nothing was panned")
			}
			m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
			mm := m.(Model)
			if pw, _ := mm.contentSize(); diagramWidth(mm) <= pw && mm.graphVP.XOffset() != 0 {
				t.Errorf("a diagram that fits is cut off on the left by %d", mm.graphVP.XOffset())
			}
			selectedCardInView(t, mm)
		})
	}
	for _, name := range []string{"slack", "gdrive", "custom-roles", "multitenant-rbac"} {
		t.Run("shrink/"+name, func(t *testing.T) {
			m := openSample(t, name, 200, 30)
			for range len(m.(Model).graph.Types) {
				if m.(Model).graphSel == "user" {
					break
				}
				m, _ = m.Update(key("tab"))
			}
			if got := m.(Model).graphSel; got != "user" {
				t.Fatalf("setup: selected %q", got)
			}
			m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
			selectedCardInView(t, m.(Model))
		})
	}
}

// A resize that changes neither the pane's width nor the expansion leaves the
// user where they scrolled to.
func TestHeightOnlyResizeKeepsTheScroll(t *testing.T) {
	m := openSample(t, "multitenant-rbac", 80, 30)
	for range 20 {
		m, _ = m.Update(key("right"))
	}
	before := m.(Model)
	x := before.graphVP.XOffset()
	if b, _ := before.cardBounds(before.graphSel); x <= b.X {
		t.Fatalf("setup: offset %d has not panned past the selected card at %d", x, b.X)
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 34})
	after := m.(Model)
	if got := after.graphVP.XOffset(); got != x {
		t.Errorf("x offset %d -> %d", x, got)
	}
}

// Expanding or collapsing everything is a choice too.
func TestResizeKeepsExpandAllAndCollapseAll(t *testing.T) {
	m := openSample(t, "github", 160, 45)
	all := len(m.(Model).graph.Types)
	step := func(msg tea.Msg) int {
		m, _ = m.Update(msg)
		return expandedCount(m.(Model))
	}
	if got := step(key("E")); got != 0 {
		t.Fatalf("collapse all left %d expanded", got)
	}
	step(tea.WindowSizeMsg{Width: 100, Height: 45})
	if got := step(tea.WindowSizeMsg{Width: 200, Height: 45}); got != 0 {
		t.Errorf("growing undid collapse all: %d expanded", got)
	}
	if got := step(key("E")); got != all {
		t.Fatalf("expand all left %d expanded", got)
	}
	if got := step(tea.WindowSizeMsg{Width: 100, Height: 45}); got != all {
		t.Errorf("shrinking undid expand all: %d expanded", got)
	}
}

func TestFreshSampleCountsFromOne(t *testing.T) {
	m := openSample(t, "github", 160, 45)
	n := len(m.(Model).graph.Types)
	for i := 1; i <= 2; i++ {
		want := fmt.Sprintf("type %d/%d", i, n)
		if got := ansi.Strip(m.(Model).viewString()); !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
		m, _ = m.Update(key("tab"))
	}
}

func TestSmallModelOpensWithACardSelected(t *testing.T) {
	for _, name := range []string{"github", "gdrive"} {
		m := openSample(t, name, 160, 45).(Model)
		want := ""
		for _, b := range m.graphBounds {
			if m.hasRelations(b.Type) {
				want = b.Type
				break
			}
		}
		if want == "" || m.graphSel != want {
			t.Fatalf("%s: selected %q, want %q", name, m.graphSel, want)
		}
		if m.graphFocusEdges {
			t.Errorf("%s: a small model must draw every edge", name)
		}
		got := footerKeys(m)
		for _, hint := range []string{"↵ ", "a edges", "v cost view"} {
			if !strings.Contains(got, hint) {
				t.Errorf("%s: footer lacks %q: %s", name, hint, got)
			}
		}
	}
}

func TestCollapsingKeepsTheDiagramInPlace(t *testing.T) {
	m := openSample(t, "github", 160, 45)
	at := func(mm Model) (row, legend int) {
		t.Helper()
		b, ok := mm.cardBounds(mm.graphSel)
		if !ok {
			t.Fatalf("no bounds for %q", mm.graphSel)
		}
		return mm.graphHeaderHeight() + b.Y - mm.graphVP.YOffset(), mm.graphHeaderHeight()
	}
	before := m.(Model)
	row, legend := at(before)
	m, _ = m.Update(key("enter"))
	after := m.(Model)
	if after.graphExpanded[after.graphSel] {
		t.Fatal("setup: enter did not collapse the card")
	}
	if r, l := at(after); r != row || l != legend {
		t.Errorf("title row %d -> %d, legend height %d -> %d", row, r, legend, l)
	}
}
