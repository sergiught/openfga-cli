package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// colOf returns the display column (not byte offset) at which label starts in
// the visible text — the middot separator is multi-byte but one column wide.
func colOf(vis, label string) int {
	return lipgloss.Width(vis[:strings.Index(vis, label)])
}

// resHeader's reported zones must line up with where the labels actually
// render, so a change to the header format can't silently break the click
// hit-testing that maps a column to an action.
func TestResHeaderZonesMatchRenderedColumns(t *testing.T) {
	m := Model{}
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}

	head, z := m.resHeader(0)
	vis := ansi.Strip(head)

	for _, tc := range []struct {
		name  string
		label string
		zone  [2]int
	}{
		{"full tree", resToggleFull, z.full},
		{"ACL path", resTogglePath, z.path},
		{"p toggle", resHintToggle, z.toggle},
		{"close hint", resHintClose, z.close},
	} {
		if got := colOf(vis, tc.label); got != tc.zone[0] {
			t.Errorf("%s renders at col %d, resHeader reports start %d", tc.name, got, tc.zone[0])
		}
		if got := tc.zone[1] - tc.zone[0]; got != lipgloss.Width(tc.label) {
			t.Errorf("%s zone width = %d, want %d", tc.name, got, lipgloss.Width(tc.label))
		}
	}
}

// Clicking a resolution-header label acts on it, like the keys do — the
// enhancement in issue #41.
func TestResolutionHeaderClickActions(t *testing.T) {
	sh := shell.New()
	sh.SetSize(120, 30)
	newModel := func() Model {
		m := Model{sh: sh, section: secQuery, showRes: true, resPathOnly: true}
		m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}
		m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
		return m
	}
	bx, by := sh.MainBodyOrigin()
	_, z := newModel().resHeader(bx)

	click := func(m Model, x, y int) Model {
		nm, _ := m.handleClick(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		return nm.(Model)
	}

	// "full tree" -> full tree; "ACL path" -> collapsed path.
	if m := click(newModel(), z.full[0], by); m.resPathOnly {
		t.Error("clicking 'full tree' should set resPathOnly=false")
	}
	m := newModel()
	m.resPathOnly = false
	if m := click(m, z.path[0], by); !m.resPathOnly {
		t.Error("clicking 'ACL path' should set resPathOnly=true")
	}
	// "p toggle" flips the current view.
	if m := click(newModel(), z.toggle[0], by); m.resPathOnly {
		t.Error("clicking 'p toggle' should flip resPathOnly true->false")
	}
	// "w/esc close" closes the resolution view.
	if m := click(newModel(), z.close[0], by); m.showRes {
		t.Error("clicking 'w/esc close' should close the resolution view")
	}
	// The scroll hint and gaps between labels are inert; the view stays open and
	// unchanged.
	if m := click(newModel(), bx, by); !m.showRes || !m.resPathOnly {
		t.Error("a click left of the labels must not change anything")
	}
	// A click off the header row changes nothing.
	if m := click(newModel(), z.full[0], by+5); !m.showRes || !m.resPathOnly {
		t.Error("a click off the header row must not change anything")
	}
}

// A wide resolution tree opens left-aligned, so its left-most box is not
// clipped at column 0; the root centred over the branches may be scrolled to.
func TestResolutionTreeOpensLeftAlignedWhenWide(t *testing.T) {
	var kids []*fga.ResNode
	for i := 0; i < 8; i++ {
		kids = append(kids, &fga.ResNode{Name: "document:roadmap#branch" + string(rune('a'+i)), Users: []string{"team:engineering#member"}})
	}
	root := &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion, Children: kids}
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	mm := m.(Model)
	mm.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	mm.resTree = root
	mm.resVP.SetWidth(60)
	mm.refreshResVP()
	if mm.resVP.XOffset() != 0 {
		t.Fatalf("a wide tree must open unscrolled, got x offset %d", mm.resVP.XOffset())
	}
	vp := ansi.Strip(mm.resVP.View())
	boxAtEdge := false
	for _, l := range strings.Split(vp, "\n") {
		boxAtEdge = boxAtEdge || strings.HasPrefix(l, "╭")
	}
	if !boxAtEdge {
		t.Fatalf("the left-most box is clipped:\n%s", vp)
	}
}

// A tree narrower than the pane is centred in it.
func TestResolutionTreeIsCentredWhenItFits(t *testing.T) {
	root := &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"user:anne"}}
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	mm := m.(Model)
	mm.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	mm.resTree = root
	mm.resVP.SetWidth(80)
	mm.refreshResVP()
	first := strings.Split(ansi.Strip(mm.resVP.View()), "\n")[0]
	lead := lipgloss.Width(first) - lipgloss.Width(strings.TrimLeft(first, " "))
	trail := 80 - lead - lipgloss.Width(strings.TrimSpace(first))
	if lead < 5 || lead-trail > 3 || trail-lead > 3 {
		t.Fatalf("a narrow tree should be centred, got %d left / %d right: %q", lead, trail, first)
	}
}

// While the tree is open the counter is the tree's, never the query form's
// "field i/n", and every hint key carries a label.
func TestResolutionTreeCounterAndHints(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	mm := m.(Model)
	mm.section = secQuery
	mm.showRes = true
	mm.resTree = &fga.ResNode{Name: "a#b", Op: fga.ResUnion, Children: []*fga.ResNode{{Name: "c#d"}, {Name: "e#f"}}}
	if got := mm.positionText(); got != "3 nodes" {
		t.Fatalf("counter = %q, want 3 nodes", got)
	}
	for _, k := range mm.statusKeys() {
		if !strings.Contains(k, " ") {
			t.Fatalf("hint %q has no label", k)
		}
	}
	if !strings.Contains(strings.Join(mm.statusKeys(), "|"), "esc close") {
		t.Fatalf("tree hints must label esc: %v", mm.statusKeys())
	}
}

// The heading already reads "Tuple Queries ▸ Resolution", so the pane must not
// repeat the word in a header of its own or draw a rule under it.
func TestResolutionPaneHasNoDuplicateHeaderOrRule(t *testing.T) {
	m := newTestModel()
	mm := m.(Model)
	mm.section = secQuery
	mm.showRes = true
	mm.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"user:anne"}}
	mm.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	mm.resize()
	mm.refreshResVP()
	body := ansi.Strip(mm.queryBody())
	if n := strings.Count(body, "Resolution"); n != 0 {
		t.Errorf("the pane repeats the heading word %d times:\n%s", n, body)
	}
	for _, l := range strings.Split(body, "\n") {
		if rl := strings.TrimSpace(l); strings.HasPrefix(rl, "──") && strings.Trim(rl, "─") == "" {
			t.Errorf("the pane draws a rule:\n%s", body)
		}
	}
	if got := len(strings.Split(body, "\n")); got > func() int { _, h := mm.contentSize(); return h }() {
		t.Errorf("the pane is %d rows, taller than the main pane", got)
	}
}

// Every status/toolbar hint names what its key does, in every section and
// focus layer: a bare "esc" tells the user nothing.
func TestNoHintKeyIsUnlabeled(t *testing.T) {
	for sec := range sectionNames {
		for _, focus := range []shell.Focus{shell.FocusSidebar, shell.FocusPanel} {
			for _, width := range []int{80, 100, 120, 160} {
				m := Model{section: section(sec), focus: focus, width: width}
				for _, k := range m.statusKeys() {
					if k != "" && !strings.Contains(k, " ") {
						t.Errorf("section %d focus %v width %d: hint %q is unlabeled", sec, focus, width, k)
					}
				}
			}
		}
	}
}

// Every key the resolution header advertises as closing the tree must close
// it. The header once kept "r/esc close" after the key became w.
func TestResHeaderCloseHintKeysClose(t *testing.T) {
	keys, ok := strings.CutSuffix(resHintClose, " close")
	if !ok {
		t.Fatalf("resHintClose = %q, want \"<keys> close\"", resHintClose)
	}
	for _, k := range strings.Split(keys, "/") {
		m := newTestModel()
		m, _ = m.Update(key("6"))
		mm := m.(Model)
		mm.focus = shell.FocusPanel
		mm.showRes = true
		mm.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}
		m, _ = mm.Update(key(k))
		if m.(Model).showRes {
			t.Errorf("header says %q closes the tree, but it stayed open", k)
		}
	}
}
