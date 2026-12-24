package playground

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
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
	m := Model{sh: shell.New()}
	m.sh.SetSize(120, 30)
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
	// The tuple and gaps between labels are inert; the view stays open and
	// unchanged.
	if m := click(newModel(), bx, by); !m.showRes || !m.resPathOnly {
		t.Error("a click left of the labels must not change anything")
	}
	// A click off the header row changes nothing.
	if m := click(newModel(), z.full[0], by+5); !m.showRes || !m.resPathOnly {
		t.Error("a click off the header row must not change anything")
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
	mm.refreshResVP()
	if got := mm.positionText(); got != "4 nodes" {
		t.Fatalf("counter = %q, want 4 nodes", got)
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

// Every key the footer advertises as closing the tree must close it. A hint
// once kept "r" after the key became w.
func TestResolutionFooterCloseKeysClose(t *testing.T) {
	open := func() Model {
		m := newTestModel()
		m, _ = m.Update(key("6"))
		mm := m.(Model)
		mm.focus = shell.FocusPanel
		mm.showRes = true
		mm.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}
		return mm
	}
	var keys []string
	for _, hint := range open().statusKeys() {
		if k, ok := strings.CutSuffix(hint, " close"); ok {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		t.Fatal("the footer names no key that closes the tree")
	}
	for _, k := range keys {
		m, _ := open().Update(key(k))
		if m.(Model).showRes {
			t.Errorf("the footer says %q closes the tree, but it stayed open", k)
		}
	}
}

// The header is the question in its part colours and the view switch; the keys
// are the footer's to name. In a narrow pane the question gives way, so the
// switch is always whole and clickable.
func TestResHeaderHasNoKeyHints(t *testing.T) {
	user := "user:anne-from-the-platform-team"
	object := "document:2026-roadmap"
	for _, width := range []int{40, 60, 88, 160} {
		for _, cut := range []bool{false, true} {
			name := fmt.Sprintf("%d columns, note=%v", width, cut)
			m := Model{sh: shell.New(), section: secQuery, showRes: true, resCut: cut}
			m.sh.SetSize(width, 30)
			m.resTree = &fga.ResNode{Name: object + "#viewer"}
			m.result.vals = [3]string{user, "viewer", object}
			bx, by := m.sh.MainBodyOrigin()
			w, _ := m.contentSize()
			head, z := m.resHeader(bx)
			vis := ansi.Strip(head)

			for _, hint := range []string{"p toggle", "scroll", "close"} {
				if strings.Contains(vis, hint) {
					t.Errorf("%s: the header still says %q: %q", name, hint, vis)
				}
			}
			if got := lipgloss.Width(vis); got > w {
				t.Errorf("%s: header is %d cells in a pane of %d: %q", name, got, w, vis)
			}
			whole := tupleParts(user, "viewer", object)
			question := ansi.Strip(whole)
			if cut {
				whole += style.Faint.Render(" · " + whyNote)
				question += " · " + whyNote
			}
			if lipgloss.Width(question+"   "+resToggleFull+resHeaderSep+resTogglePath) <= w {
				if !strings.HasPrefix(head, whole+"   ") {
					t.Errorf("%s: everything fits, so nothing should be cut: %q", name, vis)
				}
			} else if !strings.Contains(vis, "…") {
				t.Errorf("%s: a cut header should say so: %q", name, vis)
			}
			// The note outlives the tuple.
			if cut && width >= 88 && !strings.Contains(vis, " · "+whyNote) {
				t.Errorf("%s: the note should be whole: %q", name, vis)
			}

			for _, sw := range []struct {
				label    string
				zone     [2]int
				pathOnly bool
			}{{resToggleFull, z.full, false}, {resTogglePath, z.path, true}} {
				if !strings.Contains(vis, sw.label) {
					t.Errorf("%s: %q is not whole in %q", name, sw.label, vis)
					continue
				}
				from := bx + colOf(vis, sw.label)
				if want := [2]int{from, from + lipgloss.Width(sw.label)}; sw.zone != want {
					t.Errorf("%s: %q zone = %v, want %v", name, sw.label, sw.zone, want)
				}
				for x := from; x < from+lipgloss.Width(sw.label); x++ {
					m.resPathOnly = !sw.pathOnly
					nm, _ := m.handleClick(tea.MouseClickMsg{X: x, Y: by, Button: tea.MouseLeft})
					if nm.(Model).resPathOnly != sw.pathOnly {
						t.Errorf("%s: clicking column %d of %q did not switch to it", name, x, sw.label)
					}
				}
			}
		}
	}
}

// One blank row separates the header from the first box, unless the pane is so
// short that the tree would be left with under three rows.
func TestResolutionHasOneBlankRowAbove(t *testing.T) {
	blank, dropped := false, false
	for height := 6; height <= 32; height++ {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: height})
		mm := m.(Model)
		mm.section = secQuery
		mm.showRes = true
		mm.resTree = &fga.ResNode{Name: "doc:1#viewer", Users: []string{"user:anne"}}
		mm.result.vals = [3]string{"user:anne", "viewer", "doc:1"}
		mm.resize()
		mm.refreshResVP()
		_, h := mm.contentSize()
		rows := strings.Split(ansi.Strip(mm.queryBody()), "\n")
		if len(rows) > max(h, 2) {
			t.Errorf("height %d: %d rows in a pane of %d", height, len(rows), h)
		}
		if len(rows) < 2 {
			continue
		}
		box := 1
		if h-2 >= 3 {
			blank, box = true, 2
			if strings.TrimSpace(rows[1]) != "" {
				t.Errorf("height %d: row under the header = %q, want blank", height, rows[1])
			}
		} else {
			dropped = true
		}
		if box < len(rows) && !strings.Contains(rows[box], "╭") {
			t.Errorf("height %d: row %d = %q, want the first box", height, box, rows[box])
		}
	}
	if !blank || !dropped {
		t.Fatalf("the heights tried must cover both cases: blank=%v dropped=%v", blank, dropped)
	}
}

// p names the view it switches to.
func TestWhyFooterNamesTheOtherView(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.focus, m.showRes = secQuery, shell.FocusPanel, true
	for pathOnly, want := range map[bool]string{true: "p full tree", false: "p ACL path"} {
		m.resPathOnly = pathOnly
		if keys := m.statusKeys(); !slices.Contains(keys, want) {
			t.Errorf("pathOnly=%v: footer %q, want %q", pathOnly, keys, want)
		}
	}
}

// The footer counts the boxes on screen, in the full tree and on the ACL path.
func TestResolutionTreeCounterMatchesTheBoxesDrawn(t *testing.T) {
	const object, user = "document:roadmap", "user:anne"
	editors := &fga.ResNode{Name: object + "#editor", Users: []string{user, "user:bob"}, Granted: true, Via: user}
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 60})
	mm := m.(Model)
	mm.section, mm.showRes = secQuery, true
	mm.result.vals = [3]string{user, "viewer", object}
	mm.resTree = &fga.ResNode{Name: object + "#viewer", Op: fga.ResUnion, Granted: true, Children: []*fga.ResNode{
		{Name: object + "#viewer", Users: []string{"user:carl"}},
		{Name: object + "#viewer", Computed: object + "#editor", Granted: true, Children: []*fga.ResNode{editors}},
		{Name: object + "#viewer", TTUFrom: object + "#parent", TTUTo: []string{"folder:a#viewer"}, Children: []*fga.ResNode{
			{Name: "folder:a#viewer", Users: []string{"user:dan"}},
		}},
	}}
	for _, c := range []struct {
		pathOnly bool
		want     int
	}{{false, 12}, {true, 5}} {
		mm.setResPathOnly(c.pathOnly)
		if boxes := strings.Count(ansi.Strip(mm.resVP.GetContent()), "╰"); boxes != c.want {
			t.Fatalf("path only %v draws %d boxes, want %d", c.pathOnly, boxes, c.want)
		}
		if got, want := mm.positionText(), fmt.Sprintf("%d nodes", c.want); got != want {
			t.Errorf("path only %v: counter = %q, want %q", c.pathOnly, got, want)
		}
	}

	// No path to draw: a sentence stands there, and there is nothing to count.
	mm.resTree = &fga.ResNode{Name: object + "#viewer", Users: []string{"user:carl"}}
	mm.setResPathOnly(true)
	if got := mm.positionText(); got != "" {
		t.Errorf("counter without a path = %q, want none", got)
	}
}

// resolutionAt opens the resolution of a granted check at the given width.
func resolutionAt(t *testing.T, width int, root *fga.ResNode, pathOnly bool) Model {
	t.Helper()
	next, _ := newTestModel().Update(tea.WindowSizeMsg{Width: width, Height: 40})
	m := next.(Model)
	m.section, m.showRes = secQuery, true
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m.resTree = root
	m.setResPathOnly(pathOnly)
	return m
}

func resizeTo(m Model, width int) Model {
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
	return next.(Model)
}

// wideResolution is a tree of n arms, wider than any pane.
func wideResolution(n int) *fga.ResNode {
	root := &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion}
	for i := range n {
		root.Children = append(root.Children, &fga.ResNode{Name: root.Name, Users: []string{fmt.Sprintf("user:someone-with-a-long-name-%d", i)}})
	}
	return root
}

// The tree is laid out for its pane's width, so a resize lays it out again:
// it ends up where opening it at that size would have put it.
func TestResolutionTreeIsCentredAgainOnResize(t *testing.T) {
	small := &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"user:anne"}, Granted: true, Via: "user:anne"}
	for name, root := range map[string]*fga.ResNode{"small": small, "wide": wideResolution(5)} {
		for _, width := range []int{200, 90, 60, 40} {
			got, want := resizeTo(resolutionAt(t, 120, root, false), width), resolutionAt(t, width, root, false)
			if g, w := ansi.Strip(got.resVP.View()), ansi.Strip(want.resVP.View()); g != w {
				t.Errorf("%s tree resized from 120 to %d columns:\n%s\nopened at %d:\n%s", name, width, g, width, w)
			}
		}
	}
}

// A window made taller shows more of a tree scrolled to its end, not blank
// rows under it.
func TestTallerWindowKeepsTheResolutionTreeInThePane(t *testing.T) {
	m := resolutionAt(t, 120, wideResolution(5), false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 14})
	m = next.(Model)
	m.resVP.GotoBottom()
	if m.resVP.YOffset() == 0 {
		t.Fatal("the tree fits the short window, so there is nothing to scroll")
	}
	if m = resizeTo(m, 120); m.resVP.YOffset() != 0 {
		t.Errorf("the whole tree fits, yet it is scrolled down %d rows:\n%s", m.resVP.YOffset(), ansi.Strip(m.resVP.View()))
	}
}

// A tree wider than its pane keeps the place of a reader who panned it while
// the window is dragged: its layout is the same at both sizes.
func TestResizeKeepsAWideResolutionTreesPlace(t *testing.T) {
	m := resolutionAt(t, 120, wideResolution(12), false)
	before := m.resVP.Width()
	m.resVP.SetXOffset(7)
	m = resizeTo(m, 126)
	if m.resVP.Width() == before {
		t.Fatalf("the pane is still %d columns wide, so the resize proves nothing", before)
	}
	if m.resVP.XOffset() != 7 {
		t.Errorf("x offset after a resize = %d, want the reader's 7", m.resVP.XOffset())
	}
}

// The sentence that stands in for a missing path wraps in a narrow pane: cut
// off, it doesn't say what it means.
func TestNoGrantingPathSentenceFitsTheWindow(t *testing.T) {
	denied := &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"user:carl"}}
	for _, width := range []int{120, 60, 40} {
		m := resizeTo(resolutionAt(t, 130, denied, true), width)
		shown := strings.Join(strings.Fields(ansi.Strip(m.resVP.View())), " ")
		if want := "no granting path — this relation doesn't resolve to the user"; shown != want {
			t.Errorf("at %d columns the pane says %q, want %q", width, shown, want)
		}
	}
}
