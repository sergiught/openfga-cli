package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cellOf is the screen cell where text first shows in view, top row first.
func cellOf(t *testing.T, view, text string) (x, y int) {
	t.Helper()
	for y, line := range strings.Split(view, "\n") {
		if i := strings.Index(line, text); i >= 0 {
			return ansi.StringWidth(line[:i]), y
		}
	}
	t.Fatalf("%q is not on screen:\n%s", text, view)
	return 0, 0
}

// click is one press of its own on the start screen.
func (h *startHarness) click(x, y int) {
	h.s.View()
	h.s.guard = hit.Repeat{}
	h.send(leftClick(x, y))
}

func leftClick(x, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
}

// click draws the screen, as the program does between messages, then clicks.
func (h *wsHarness) click(x, y int) {
	h.w.View()
	h.w.guard = hit.Repeat{} // each press here is its own, not a double click
	h.send(leftClick(x, y))
}

// clickID presses the region drawn under id.
func (h *wsHarness) clickID(id string) {
	h.t.Helper()
	h.w.View()
	r, ok := h.w.sh.Regions().Find(id)
	require.True(h.t, ok, "no region %q on screen:\n%s", id, h.view())
	h.click(r.X, r.Y)
}

func (h *wsHarness) clickText(text string) {
	h.t.Helper()
	h.click(cellOf(h.t, h.view(), text))
}

func (h *wsHarness) wheel(b tea.MouseButton, x, y int) {
	h.w.View()
	h.send(tea.MouseWheelMsg{X: x, Y: y, Button: b})
}

func (h *wsHarness) rulesCursor() int {
	return h.w.stacks[paneRules].items[0].(*rulesHub).list.Model.Index()
}

// narrowWs is twoRules at a width with no preview beside the list.
func narrowWs(t *testing.T) *wsHarness {
	t.Helper()
	h := loadedWs(t, twoRules)
	h.resize(100, 40)
	return h
}

func TestMouseModeIsSetOnBothScreens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mapping.yaml")
	if err := os.WriteFile(path, []byte(twoRules), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, opts := range map[string]Options{
		"start":     {Dir: t.TempDir()},
		"workspace": {Path: path},
	} {
		a, err := NewApp(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.View().MouseMode; got != tea.MouseModeAllMotion {
			t.Errorf("%s: mouse mode %v", name, got)
		}
	}
}

func TestClickOnTheSidebar(t *testing.T) {
	h := narrowWs(t)
	h.resize(130, 40) // wide enough for the sidebar
	h.clickText("Tests")
	if h.w.active != paneTests || h.w.focus != shell.FocusPanel {
		t.Fatalf("a click on Tests: pane %v focus %v", h.w.active, h.w.focus)
	}
	_, y := cellOf(t, h.view(), "Tests")
	h.click(2, y+12) // under the entries
	if h.w.active != paneTests || h.w.focus != shell.FocusSidebar {
		t.Fatalf("a click in the empty sidebar: pane %v focus %v", h.w.active, h.w.focus)
	}
	h.click(60, 30)
	if h.w.focus != shell.FocusPanel {
		t.Fatal("a click in the empty pane left the sidebar the keys")
	}
	h.click(2, y+12)
	for _, row := range []int{0, 1, 39} { // the top bar and the status line
		h.click(60, row)
		if h.w.focus != shell.FocusSidebar {
			t.Fatalf("a click on row %d moved the keys", row)
		}
	}
}

func TestClickOnAListRow(t *testing.T) {
	h := narrowWs(t)
	x, y := cellOf(t, h.view(), "member-removed")

	h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	if h.rulesCursor() != 0 {
		t.Fatal("the right button clicked")
	}
	h.click(x, y)
	if h.rulesCursor() != 1 || h.w.stacks[paneRules].Depth() != 1 {
		t.Fatalf("first click: cursor %d depth %d", h.rulesCursor(), h.w.stacks[paneRules].Depth())
	}
	h.click(x, y+10) // below the last row
	if h.rulesCursor() != 1 || h.w.stacks[paneRules].Depth() != 1 {
		t.Fatalf("a click below the rows: cursor %d depth %d", h.rulesCursor(), h.w.stacks[paneRules].Depth())
	}
	h.click(x, y)
	if h.w.stacks[paneRules].Depth() != 2 {
		t.Fatalf("a click on the selected row did not open it:\n%s", h.view())
	}
}

// Whatever stands above a list, a click hits the row under the pointer.
func TestClickCountsTheRowsAboveTheList(t *testing.T) {
	for name, set := range map[string]func(h *wsHarness){
		"nothing":   func(*wsHarness) {},
		"read-only": func(h *wsHarness) { h.w.sess.ReadOnly = true },
	} {
		for _, row := range []int{1, 0} {
			h := narrowWs(t)
			set(h)
			if row == 0 {
				h.press("down")
			}
			h.clickText([]string{"member-added", "member-removed"}[row])
			if h.rulesCursor() != row {
				t.Errorf("%s: a click on row %d selected %d:\n%s", name, row, h.rulesCursor(), h.view())
			}
		}
	}
}

// The Apply pane's subtitle names the store: too long to sit beside the title
// on a narrow screen, it moves into the body, over the unsaved note.
func TestClickCountsTheSubtitleAndTheUnsavedNote(t *testing.T) {
	for _, width := range []int{220, 60} {
		for _, dirty := range []bool{false, true} {
			h := teamWs(t, &fakeStore{}, added(3))
			h.resize(width, 30)
			h.w.dirty = dirty
			label := h.eventLabels()[2]
			h.clickText(label)
			if got := h.w.apply.list.Model.Index(); got != 2 {
				t.Errorf("width %d dirty %v: selected event %d:\n%s", width, dirty, got, h.view())
			}
			if _, below := h.w.subtitle(); (below != "") != (width == 60) {
				t.Errorf("width %d: subtitle in the body %q", width, below)
			}
		}
	}
}

// A check finding takes clicks, and the second one jumps to it.
func TestClickOnAFinding(t *testing.T) {
	h := loadedWs(t, strings.ReplaceAll(twoRules, `input.type == "organization.member.`, `input.type == (`))
	h.resize(100, 40)
	h.press("2")
	h.clickText("member-removed ▸")
	if got := h.w.check.list.Model.Index(); got != 1 || h.w.active != paneCheck {
		t.Fatalf("first click: finding %d pane %v:\n%s", got, h.w.active, h.view())
	}
	h.clickText("member-removed ▸")
	if h.w.active != paneRules {
		t.Fatalf("a click on the selected finding did not jump:\n%s", h.view())
	}
}

func TestClickOnAFooterKeyPressesIt(t *testing.T) {
	h := narrowWs(t)
	h.clickText("? help")
	if !h.w.help {
		t.Fatalf("a click on ? more:\n%s", h.view())
	}
	h.press("esc")
	h.clickText("/ filter")
	if !h.w.stacks[paneRules].Filtering() {
		t.Fatalf("a click on / filter:\n%s", h.view())
	}
}

func TestRegionKeyReadsWhatTheShellMarks(t *testing.T) {
	for hint, want := range map[string]string{
		"a add":             "a",
		"↵ open":            "enter",
		"esc back to list":  "esc",
		"ctrl+s save":       "ctrl+s",
		"ctrl+c/q stop":     "ctrl+c",
		"ctrl+t file/event": "ctrl+t",
		"alt+↵ new line":    "alt+enter",
		"tab next pane":     "tab",
		"space select":      "space",
		"/ filter":          "/",
		"? help":            "?",
		"n / esc cancel":    "n",
		"1-4 panes":         "",
		"↑↓ move":           "",
		"pgup / pgdown":     "",
		"":                  "",
	} {
		token := shell.KeyToken(hint)
		k, ok := regionKey("key:" + token)
		assert.Equal(t, want != "", ok, "%q (token %q)", hint, token)
		if ok {
			assert.Equal(t, want, k.String(), "%q", hint)
		}
	}
}

func TestClickAroundADialog(t *testing.T) {
	quitting := func() *wsHarness {
		h := narrowWs(t)
		h.w.doc.Rules[0].Name, h.w.dirty = "renamed", true
		h.resize(130, 40) // wide enough for the sidebar
		h.press("ctrl+c")
		if h.w.overlay == nil {
			t.Fatal("no quit question")
		}
		return h
	}

	h := quitting()
	h.click(50, 20) // inside the box
	h.run()
	if h.w.overlay == nil || h.w.active != paneRules || h.quit {
		t.Fatalf("a click inside the dialog: overlay %v pane %v", h.w.overlay != nil, h.w.active)
	}
	h.clickText("Tests") // the sidebar, behind the dialog
	if h.w.overlay != nil || h.w.active != paneRules || h.quit {
		t.Fatalf("a click outside: overlay %v pane %v quit %v", h.w.overlay != nil, h.w.active, h.quit)
	}

	h = quitting()
	// The hints in the status row are pressable, so a blank part of it.
	if _, ok := h.w.sh.Regions().Press(60, 39); ok {
		t.Fatalf("(60,39) is not a blank part of the status row:\n%s", h.view())
	}
	h.click(60, 39)
	if h.w.overlay == nil || h.quit {
		t.Fatalf("a click on the status row under a dialog: overlay %v quit %v", h.w.overlay != nil, h.quit)
	}
}

// A list drawn in a dialog takes clicks too, under the dialog's subtitle when
// it has one.
func TestClickOnAListInADialog(t *testing.T) {
	h := narrowWs(t)
	dir := t.TempDir()
	for _, n := range []string{"a.fga", "b.fga"} {
		writeFile(t, filepath.Join(dir, n), "model\n  schema 1.1\ntype user\n")
	}
	st := newStack(h.w.sess, newFileBrowse(h.w.sess, "Choose a model file", dir, []string{".fga"}))
	h.w.openOverlay(st, nil)
	h.clickText("b.fga")
	it, _ := st.top().(*fileBrowse).list.Selected()
	if !strings.Contains(it.TitleText, "b.fga") {
		t.Fatalf("a click on b.fga selected %q:\n%s", it.TitleText, h.view())
	}

	h = narrowWs(t)
	h.resize(130, 34)
	st = OpenRules(h.w.sess)
	h.w.openOverlay(st, nil)
	if _, sub := st.Heading(); sub == "" {
		t.Fatal("the rules list has no subtitle to count")
	}
	// The pane behind lists the same rules: the dialog's row is found by its
	// own left edge.
	h.w.View()
	dx, dy := h.w.sh.DialogBodyOrigin()
	for y, line := range strings.Split(h.view(), "\n")[dy:] {
		if strings.Contains(ansi.Cut(line, dx, h.w.width), "member-removed") {
			// Rows left uncounted above the list would put this past it.
			h.click(dx+2, dy+y)
			break
		}
	}
	if i := st.top().(*rulesHub).list.Model.Index(); i != 1 {
		t.Fatalf("a click on the second rule selected %d :\n%s", i, h.view())
	}
}

func TestClickWithTheHelpOpen(t *testing.T) {
	h := narrowWs(t)
	h.press("?")
	h.click(50, 20)
	if !h.w.help {
		t.Fatal("a click inside the help closed it")
	}
	h.click(2, 20) // the rail, under the dialog
	if h.w.help || h.w.active != paneRules {
		t.Fatalf("a click outside the help: help %v pane %v", h.w.help, h.w.active)
	}
}

func TestClickOnATooSmallScreen(t *testing.T) {
	h := narrowWs(t)
	h.resize(40, 10)
	for y := range 10 {
		h.click(3, y)
		h.wheel(tea.MouseWheelDown, 20, y)
	}
	if h.w.active != paneRules || h.rulesCursor() != 0 || h.w.help || h.w.stacks[paneRules].Depth() != 1 {
		t.Fatal("a screen too small to show anything took a click")
	}
}

// Another section can be reached while typing, and what was typed stays.
func TestClickWhileTyping(t *testing.T) {
	h := teamWs(t, &fakeStore{}, added(3))
	h.press("v")
	h.typeText("{")
	typed := h.view()
	h.click(60, 0) // the header
	if h.w.active != paneApply || h.view() != typed {
		t.Fatalf("a click on the header did something:\n%s", h.view())
	}
	h.clickID("nav:0")
	if h.w.active != paneRules {
		t.Fatalf("a click on Rules while typing: pane %v", h.w.active)
	}
	h.clickID("nav:3")
	if h.w.active != paneApply || h.view() != typed {
		t.Fatalf("what was typed is gone:\n%s", h.view())
	}
}

// With a filter being typed, a click selects and keeps what was typed as the
// filter; a second click opens.
func TestClickWhileFiltering(t *testing.T) {
	h := narrowWs(t)
	h.press("/")
	h.typeText("member")
	h.run()
	h.clickText("member-removed")
	st := h.w.stacks[paneRules]
	if h.rulesCursor() != 1 || st.Filtering() || !st.FilterApplied() || st.Depth() != 1 {
		t.Fatalf("cursor %d filtering %v depth %d:\n%s", h.rulesCursor(), st.Filtering(), st.Depth(), h.view())
	}
	h.clickText("member-removed")
	if st.Depth() != 2 {
		t.Fatalf("the second click did not open:\n%s", h.view())
	}
}

func TestClickDuringAnApply(t *testing.T) {
	store := &fakeStore{}
	h := teamWs(t, store, added(3))
	h.planned()
	h.run()
	store.block = make(chan struct{})
	h.confirmApply()
	wait := h.runAside()
	<-store.block
	label := h.eventLabels()[1]
	h.clickText(label)
	h.clickText(label)
	if !h.w.applying || h.w.overlay != nil || h.quit || h.w.apply.selected() != 3 {
		t.Fatalf("applying %v overlay %v selected %d", h.w.applying, h.w.overlay != nil, h.w.apply.selected())
	}
	h.press("ctrl+c")         // stop after the request in flight
	store.block <- struct{}{} // which finishes
	wait()
}

// While events are being planned a click selects, and neither cancels nor
// starts anything but what the key it names would.
func TestClickDuringPlanning(t *testing.T) {
	h := teamWs(t, &fakeStore{}, added(3))
	h.press("p")
	if h.w.pending == nil {
		t.Fatal("nothing is planning")
	}
	label := h.eventLabels()[1]
	h.clickText(label)
	h.clickText(label)
	if h.w.pending == nil || h.w.overlay != nil || h.quit || h.w.apply.selected() != 3 {
		t.Fatalf("pending %v overlay %v quit %v selected %d",
			h.w.pending != nil, h.w.overlay != nil, h.quit, h.w.apply.selected())
	}
	h.clickText("esc cancel")
	if h.w.pending != nil {
		t.Fatalf("a click on esc cancel left it planning:\n%s", h.view())
	}
}

func TestClickOnAnEmptyList(t *testing.T) {
	noTests, _, _ := strings.Cut(twoRules, "tests:")
	h := loadedWs(t, noTests)
	h.resize(100, 40)
	h.press("3")
	h.clickText("No tests yet")
	h.clickText("No tests yet")
	if h.w.active != paneTests || h.w.stacks[paneTests].Depth() != 1 || h.w.overlay != nil {
		t.Fatalf("a click on an empty list did something:\n%s", h.view())
	}
}

func TestWheel(t *testing.T) {
	h := narrowWs(t)
	for i := range 12 {
		r := h.w.doc.Rules[0]
		r.Name = fmt.Sprintf("extra-%d", i)
		h.w.doc.Rules = append(h.w.doc.Rules, r)
	}
	h.w.stacks[paneRules].top().(*rulesHub).sync()
	h.resize(100, 16) // too low for all the rules
	top := h.view()
	h.wheel(tea.MouseWheelDown, 50, 8)
	if h.view() == top || h.rulesCursor() != 0 {
		t.Fatalf("wheel down: cursor %d, same view %v:\n%s", h.rulesCursor(), h.view() == top, h.view())
	}
	h.wheel(tea.MouseWheelUp, 50, 8)
	if h.view() != top {
		t.Fatalf("wheel up did not come back:\n%s", h.view())
	}
	h.wheel(tea.MouseWheelDown, 2, 8)
	h.wheel(tea.MouseWheelLeft, 50, 8)
	if h.view() != top || h.w.active != paneRules {
		t.Fatalf("wheel over the rail, or sideways: pane %v:\n%s", h.w.active, h.view())
	}

	h.press("?")
	h.resize(100, 20)
	h.wheel(tea.MouseWheelDown, 50, 10)
	if h.w.helpOff == 0 || h.rulesCursor() != 0 {
		t.Fatalf("wheel in the help: off %d cursor %d", h.w.helpOff, h.rulesCursor())
	}
}

func TestWheelOverThePreview(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(160, 16)
	before := h.view()
	h.wheel(tea.MouseWheelDown, 140, 8)
	if h.rulesCursor() != 0 || h.view() == before {
		t.Fatalf("wheel over the preview: cursor %d, unchanged %v:\n%s", h.rulesCursor(), h.view() == before, before)
	}
	h.wheel(tea.MouseWheelUp, 140, 8)
	if h.view() != before {
		t.Fatalf("wheel up did not come back:\n%s", h.view())
	}
	h.click(140, 8)
	if h.rulesCursor() != 0 || h.w.stacks[paneRules].Depth() != 1 {
		t.Fatal("a click on the preview reached the list")
	}
}

// What the sample evaluates to may be taller than the panel by itself. The page
// keys reach the end of it, as the wheel does.
func TestThePageKeysMoveAPanelThatIsOverFull(t *testing.T) {
	at := strings.Index(twoRules, "  - name: member-removed")
	var many strings.Builder
	for i := range 20 {
		fmt.Fprintf(&many, "      - {user: \"user:u%d\", relation: member, object: \"organization:last%d\"}\n", i, i)
	}
	h := loadedWs(t, twoRules[:at]+many.String()+twoRules[at:])
	h.resize(160, 24)
	top := h.view()
	if h.w.preview.maxOff != 0 || strings.Contains(top, "organization:last19") {
		t.Fatalf("the panel is not over full:\n%s", top)
	}
	for range 5 {
		h.press("pgdown")
		h.view()
	}
	if !strings.Contains(h.view(), "organization:last19") || h.rulesCursor() != 0 {
		t.Fatalf("pgdown did not reach the last tuple:\n%s", h.view())
	}
	for range 5 {
		h.press("pgup")
		h.view()
	}
	if h.view() != top {
		t.Fatalf("pgup did not come back:\n%s", h.view())
	}
}

func TestClickOnTheStartScreen(t *testing.T) {
	h := newStartHarness(t, map[string]string{"found.yaml": miniMapping})
	list := h.s.st.items[0].(*start).list
	click := func(text string) {
		t.Helper()
		x, y := cellOf(t, h.view(), text)
		h.click(x, y)
	}

	on := h.selected()
	click("FOUND HERE")
	if h.selected() != on {
		t.Fatalf("a click on a heading moved to %q", h.selected())
	}
	h.send(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
	if h.selected() != on {
		t.Fatalf("the wheel moved the selection to %q", h.selected())
	}
	click("New blank mapping")
	if !strings.Contains(h.selected(), "New blank mapping") || h.s.st.Depth() != 1 {
		t.Fatalf("first click: %q depth %d index %d", h.selected(), h.s.st.Depth(), list.Model.Index())
	}
	click("New blank mapping")
	if h.s.st.Depth() != 2 {
		t.Fatalf("a click on the selected row did not open it:\n%s", h.view())
	}
}

func TestClickOnAStartScreenFooterKey(t *testing.T) {
	h := newStartHarness(t, map[string]string{"found.yaml": miniMapping})
	h.choose("New blank mapping")
	x, y := cellOf(t, h.view(), "↵ open")
	h.click(x, y)
	if h.s.st.Depth() != 2 {
		t.Fatalf("a click on ↵ open:\n%s", h.view())
	}
}

// openPart opens the first rule's hub, then the part down rows under its
// first one.
func openPart(h *wsHarness, down int) {
	h.press("enter")
	for range down {
		h.press("down")
	}
	h.press("enter")
}

// topCursor is the row the picker on top of pane p is on.
func (h *wsHarness) topCursor(p pane) int {
	switch c := h.topOf(p).(type) {
	case *ruleSpoke:
		return c.hub.Cursor()
	case *actionPick:
		return c.pick.Cursor()
	case *iterHub:
		return c.hub.Cursor()
	case *testEditor:
		return c.hub.Cursor()
	}
	h.t.Fatalf("top is %T, not a picker", h.topOf(p))
	return 0
}

func TestClickOnAHubRow(t *testing.T) {
	for name, tc := range map[string]struct {
		pane  pane
		open  func(*wsHarness)
		text  string // on the row to click, title or description
		want  int
		after string // the type on top after the second click
	}{
		"rule":        {paneRules, func(h *wsHarness) { h.press("enter") }, "Variables", 2, "*tui.varList"},
		"description": {paneRules, func(h *wsHarness) { h.press("enter") }, "0 filters", 4, "*tui.filterList"},
		"iterator":    {paneRules, func(h *wsHarness) { openPart(h, 3) }, "set a source first", 2, "*tui.iterHub"},
		"test":        {paneTests, func(h *wsHarness) { h.press("3", "enter") }, "Filter coverage", 3, "*tui.testEditor"},
	} {
		h := narrowWs(t)
		tc.open(h)
		depth := h.w.stacks[tc.pane].Depth()
		h.clickText(tc.text)
		if got := h.topCursor(tc.pane); got != tc.want || h.w.stacks[tc.pane].Depth() != depth {
			t.Errorf("%s: first click: cursor %d depth %d:\n%s", name, got, h.w.stacks[tc.pane].Depth(), h.view())
			continue
		}
		before := h.view()
		h.clickText(tc.text)
		if got := fmt.Sprintf("%T", h.topOf(tc.pane)); got != tc.after || h.view() == before {
			t.Errorf("%s: second click: top %s:\n%s", name, got, h.view())
		}
	}
}

// A hub taller than its pane takes clicks on the rows it shows, not on the
// marks that count the hidden ones.
func TestClickOnAScrolledHub(t *testing.T) {
	h := narrowWs(t)
	h.resize(60, 16)
	h.press("enter", "down", "down", "down", "down")
	h.clickText("↓ ")
	if got := h.topCursor(paneRules); got != 4 || h.w.stacks[paneRules].Depth() != 2 {
		t.Fatalf("a click on a more mark: cursor %d:\n%s", got, h.view())
	}
	h.clickText("Iterator")
	if got := h.topCursor(paneRules); got != 3 {
		t.Fatalf("first click: cursor %d:\n%s", got, h.view())
	}
	h.clickText("Iterator")
	if _, ok := h.topOf(paneRules).(*iterHub); !ok {
		t.Fatalf("second click: top %T:\n%s", h.topOf(paneRules), h.view())
	}

	h = narrowWs(t)
	h.press("enter")
	x, y := cellOf(t, h.view(), "Tuples")
	h.click(x, y+5) // under the last row
	if h.topCursor(paneRules) != 0 || h.w.stacks[paneRules].Depth() != 2 {
		t.Fatalf("a click under the rows did something:\n%s", h.view())
	}
}

// A menu that closes on a choice takes it with one click.
func TestClickOnAMenuRow(t *testing.T) {
	h := narrowWs(t)
	openPart(h, 1)
	h.clickText("every tuple in this rule is deleted")
	if _, ok := h.topOf(paneRules).(*ruleSpoke); !ok || h.w.doc.Rules[0].Action != "delete" {
		t.Fatalf("action %q, top %T:\n%s", h.w.doc.Rules[0].Action, h.topOf(paneRules), h.view())
	}
}

func TestClickOnTheModelDialog(t *testing.T) {
	h := modelWs(t, twoTypeModel, Options{})
	picks := h.w.overlay.top().(*modelDialog).picks
	h.clickText("Check against a model") // the card itself
	if picks.Cursor() != 0 || h.w.overlay == nil || h.w.overlay.Depth() != 1 {
		t.Fatalf("a click on the card did something:\n%s", h.view())
	}
	h.clickText("Another model file")
	if _, ok := h.w.overlay.top().(*fileBrowse); !ok {
		t.Fatalf("a click on a choice: top %T", h.w.overlay.top())
	}
}

func TestClickOnTheModelPicker(t *testing.T) {
	h := narrowWs(t)
	h.w.sess.Index = mapping.IndexModel(testModel())
	openSelectedTuples(h)
	h.press("enter", "tab", "ctrl+o")
	c := h.topOf(paneRules).(*tupleForm)
	if c.pick == nil {
		t.Fatalf("no picker:\n%s", h.view())
	}
	h.clickText("Other…")
	if c.pick != nil || h.topOf(paneRules) != c {
		t.Fatalf("a click on a choice left the picker open:\n%s", h.view())
	}
}

// formCases opens each of the forms with more than one field.
var formCases = map[string]struct {
	pane  pane
	open  func(*wsHarness)
	label string // of the field to click
	want  int
}{
	"trigger":  {paneRules, func(h *wsHarness) { openPart(h, 0); h.press("shift+tab") }, "When (expression)", 1},
	"variable": {paneRules, func(h *wsHarness) { openPart(h, 2); h.press("a") }, "Expression", 1},
	"iterator": {paneRules, func(h *wsHarness) { openPart(h, 3); h.press("down", "enter") }, "Source (expression)", 0},
	"filter":   {paneRules, func(h *wsHarness) { openPart(h, 4); h.press("a") }, "Object", 2},
	"tuple":    {paneRules, func(h *wsHarness) { openSelectedTuples(h); h.press("enter") }, "Object", 2},
	"expect":   {paneTests, func(h *wsHarness) { h.press("3", "enter", "a") }, "Relation", 1},
}

// formOnTop is the form of pane p's top component.
func (h *wsHarness) formOnTop(p pane) *field.Form {
	switch c := h.topOf(p).(type) {
	case *triggerForm:
		return c.form
	case *varForm:
		return c.form
	case *iterForm:
		return c.form
	case *filterForm:
		return c.form
	case *tupleForm:
		return c.form
	case *expectForm:
		return c.form
	}
	h.t.Fatalf("top is %T, not a form:\n%s", h.topOf(p), h.view())
	return nil
}

// A click moves the keyboard to a field and nothing else: what was typed
// stays, and the form neither submits nor closes.
func TestClickOnAFormField(t *testing.T) {
	for name, tc := range formCases {
		h := narrowWs(t)
		tc.open(h)
		h.typeText("x")
		f, depth := h.formOnTop(tc.pane), h.w.stacks[tc.pane].Depth()
		values, from := f.Values(), f.FocusedIndex()
		for range 2 { // the second click is on the focused field
			h.clickText(tc.label)
			if f.FocusedIndex() != tc.want || !slices.Equal(f.Values(), values) || f.Completed() ||
				h.w.stacks[tc.pane].Depth() != depth || h.formOnTop(tc.pane) != f {
				t.Errorf("%s: field %d of %q, depth %d:\n%s", name, f.FocusedIndex(), f.Values(),
					h.w.stacks[tc.pane].Depth(), h.view())
			}
		}
		h.typeText("y")
		if got := f.Values(); got[from] != values[from] || got[tc.want] == values[tc.want] {
			t.Errorf("%s: typing after the click gave %q, from %q", name, got, values)
		}
	}
}

func TestClickOnASelectFieldFlipsIt(t *testing.T) {
	h := narrowWs(t)
	openSelectedTuples(h)
	h.press("enter")
	f := h.formOnTop(paneRules)
	values := f.Values()
	x, y := cellOf(t, h.view(), "Action")
	h.click(x, y+1) // on the choice
	got := f.Values()
	if f.FocusedIndex() != int(fieldAction) || got[fieldAction] == values[fieldAction] {
		t.Fatalf("field %d of %q:\n%s", f.FocusedIndex(), got, h.view())
	}
	h.click(x, y+20) // under the form
	if !slices.Equal(f.Values(), got) {
		t.Fatalf("a click under the form changed %q", f.Values())
	}
}

// A form cut to its height is hit on the rows it shows.
func TestClickOnAScrolledForm(t *testing.T) {
	h := narrowWs(t)
	h.resize(60, 16)
	openSelectedTuples(h)
	h.press("enter", "tab", "tab", "tab")
	f := h.formOnTop(paneRules)
	h.view()
	if f.FieldAt(0) == 0 {
		t.Fatalf("the form is not scrolled:\n%s", h.view())
	}
	h.clickText("Object")
	if f.FocusedIndex() != int(fieldObject) {
		t.Fatalf("field %d:\n%s", f.FocusedIndex(), h.view())
	}
}

// With something being typed the wheel would move the caret, the field or
// leave the filter, so it does nothing.
func TestWheelWhileTyping(t *testing.T) {
	still := func(t *testing.T, name string, h *wsHarness) {
		t.Helper()
		before := h.view()
		for _, b := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp} {
			h.wheel(b, 60, 15)
			if h.view() != before {
				t.Errorf("%s: the wheel changed the screen:\n%s", name, h.view())
				return
			}
		}
	}
	h := narrowWs(t)
	openPart(h, 0)
	still(t, "form", h)

	h = narrowWs(t)
	h.press("/")
	h.typeText("member")
	h.run()
	still(t, "filter", h)

	h = narrowWs(t)
	h.w.openOverlay(OpenRules(h.w.sess), nil)
	h.press("/")
	h.typeText("member")
	h.run()
	still(t, "filter in a dialog", h)

	s := newStartHarness(t, map[string]string{"found.yaml": miniMapping})
	s.choose("New from Auth0")
	s.press("enter", "/")
	s.typeText("org")
	before := s.view()
	s.send(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
	if !s.s.st.Typing() || s.view() != before {
		t.Errorf("start screen filter: the wheel changed the screen:\n%s", s.view())
	}
}

func TestWheelOverTheBars(t *testing.T) {
	h := narrowWs(t)
	for _, y := range []int{0, 1, 39} {
		h.wheel(tea.MouseWheelDown, 50, y)
		if h.rulesCursor() != 0 {
			t.Fatalf("the wheel on row %d moved the list", y)
		}
	}
	s := newStartHarness(t, map[string]string{"found.yaml": miniMapping})
	on := s.selected()
	for _, y := range []int{0, 1, s.s.height - 1} {
		s.send(tea.MouseWheelMsg{X: 50, Y: y, Button: tea.MouseWheelDown})
		if s.selected() != on {
			t.Fatalf("start screen: the wheel on row %d moved the list", y)
		}
	}
}

// Focusing a field again clears its error: a click on it must not.
func TestClickOnTheFocusedFieldKeepsItsError(t *testing.T) {
	h := narrowWs(t)
	formCases["expect"].open(h)
	p := h.w.active
	h.press("backspace")                         // nothing typed: the user is empty
	h.press("tab", "tab", "tab", "tab", "enter") // submit from the last field
	f := h.formOnTop(p)
	before := h.view()
	x, y := cellOf(t, before, "User")
	h.click(x, y+1)
	if f.FocusedIndex() != 0 || !strings.Contains(before, "required") || h.view() != before {
		t.Errorf("the click changed the form:\n%s\nfrom:\n%s", h.view(), before)
	}
}

// The cell right of a dialog's body is its padding, not the row beside it.
func TestClickRightOfADialogsBodyDoesNothing(t *testing.T) {
	h := narrowWs(t)
	dir := t.TempDir()
	for _, n := range []string{"a.fga", "b.fga"} {
		writeFile(t, filepath.Join(dir, n), "model\n  schema 1.1\ntype user\n")
	}
	st := newStack(h.w.sess, newFileBrowse(h.w.sess, "Choose a model file", dir, []string{".fga"}))
	h.w.openOverlay(st, nil)
	_, y := cellOf(t, h.view(), "b.fga")
	list := st.top().(*fileBrowse).list
	before := list.Model.Index()
	dx, _ := h.w.sh.DialogBodyOrigin()
	dw, _ := h.w.sh.DialogSize()
	h.click(dx+dw, y)
	if got := list.Model.Index(); got != before {
		t.Fatalf("a click right of the dialog's body moved the cursor to %d:\n%s", got, h.view())
	}
	h.click(dx+dw-1, y)
	if list.Model.Index() == before {
		t.Fatalf("a click on the body's last column did nothing:\n%s", h.view())
	}
}

func TestClickRightOfThePaneDoesNothing(t *testing.T) {
	h := narrowWs(t)
	_, y := cellOf(t, h.view(), "member-removed")
	bx, _ := h.w.sh.MainBodyOrigin()
	width, _ := h.w.mainSize()
	h.click(bx+width, y)
	if h.rulesCursor() != 0 {
		t.Fatalf("a click right of the pane moved the cursor:\n%s", h.view())
	}
	h.click(bx+width-1, y)
	if h.rulesCursor() != 1 {
		t.Fatalf("a click on the pane's last column did nothing:\n%s", h.view())
	}
}

// hintKey is the key a "key:" region names, read without the code under test.
func hintKey(name string) tea.KeyPressMsg {
	if rest, ok := strings.CutPrefix(name, "alt+"); ok {
		k := key(rest)
		k.Mod, k.Text = tea.ModAlt, ""
		return k
	}
	return wsKey(name)
}

// A pressed hint leaves the screen as its key would.
func TestEveryHintOnScreenPressesAKey(t *testing.T) {
	racetest.SkipSweep(t)
	t.Parallel()
	for name, open := range map[string]func(*wsHarness){
		"rules":        func(*wsHarness) {},
		"check":        func(h *wsHarness) { h.press("2") },
		"tests":        func(h *wsHarness) { h.press("3") },
		"apply":        func(h *wsHarness) { h.press("4") },
		"rule":         func(h *wsHarness) { h.press("enter") },
		"tuples":       openSelectedTuples,
		"tuple":        func(h *wsHarness) { openSelectedTuples(h); h.press("enter") },
		"trigger":      func(h *wsHarness) { openPart(h, 0) },
		"filtering":    func(h *wsHarness) { h.press("/") },
		"help":         func(h *wsHarness) { h.press("?") },
		"model dialog": func(h *wsHarness) { h.press("m") },
		"delete":       func(h *wsHarness) { h.press("d") },
		"sidebar":      func(h *wsHarness) { h.press("esc") },
	} {
		for _, size := range [][2]int{{150, 42}, {100, 30}, {60, 16}} {
			opened := func() *wsHarness {
				h := loadedWs(t, twoRules)
				h.resize(size[0], size[1])
				open(h)
				h.w.View()
				return h
			}
			hints := 0
			for _, id := range opened().w.sh.Regions().IDs() {
				k, ok := strings.CutPrefix(id, "key:")
				// The filter field is no hint: see TestPressingAroundAFilterKeepsIt.
				if !ok || k == "/" {
					continue
				}
				hints++
				pressed, typed := opened(), opened()
				pressed.clickID(id)
				// Typed into a field, ? would be a letter of it.
				if k == "?" && !typed.w.help {
					typed.w.openHelp()
				} else {
					// A press elsewhere closes a filter with nothing typed.
					if name == "filtering" && k != "esc" {
						typed.press("enter")
					}
					typed.send(hintKey(k))
				}
				got, want := screen(pressed), screen(typed)
				assert.Equal(t, want, got, "%s at %v: %q", name, size, id)
				assert.Equal(t, typed.quit, pressed.quit, "%s at %v: %q", name, size, id)
			}
			assert.NotZero(t, hints, "%s at %v: no hint to press", name, size)
		}
	}
}

var tempName = regexp.MustCompile(`/\d{3}/`)

func TestTheRailAndItsButton(t *testing.T) {
	var saved []string
	h := applyWs(t, twoRules, &fakeStore{})
	h.resize(100, 40)
	h.w.opts.SaveSidebar = func(mode string) error { saved = append(saved, mode); return nil }

	h.clickID("nav:2")
	assert.Equal(t, paneTests, h.w.active)
	h.applyBadgeIs("0") // the rail has no badge, so the status row says it

	// Too narrow to stand beside the content: it opens over it, for this once.
	for name, leave := range map[string]func(){
		"a section": func() { h.clickID("nav:0") },
		"esc":       func() { h.press("esc") },
		"outside":   func() { h.click(80, 10) },
		"ctrl+b":    func() { h.press("ctrl+b") },
		"button":    func() { h.clickID("sidebar") },
	} {
		h.clickID("sidebar")
		require.Equal(t, shell.SidebarOver, h.w.sh.SidebarShown(), name)
		leave()
		assert.NotEqual(t, shell.SidebarOver, h.w.sh.SidebarShown(), name)
	}
	assert.Empty(t, saved, "a narrow screen saves no choice")

	h.resize(130, 40)
	require.Equal(t, shell.SidebarOpen, h.w.sh.SidebarShown())
	assert.NotContains(t, h.view(), "apply 0", "the sidebar says it already")
	h.clickID("sidebar")
	assert.NotEqual(t, shell.SidebarOpen, h.w.sh.SidebarShown())
	h.press("ctrl+b")
	assert.Equal(t, shell.SidebarOpen, h.w.sh.SidebarShown())
	assert.Equal(t, []string{"closed", "open"}, saved)

	// In a text field ctrl+b moves the cursor.
	h.clickID("nav:0")
	openPart(h, 0)
	require.True(t, h.w.typing(), "no field has the keys:\n%s", h.view())
	h.press("ctrl+b")
	assert.Equal(t, shell.SidebarOpen, h.w.sh.SidebarShown())
}

// The rest of a double click must not act on what the first press brought up.
func TestADoubleClickActsOnce(t *testing.T) {
	h := narrowWs(t)
	openPart(h, 1)
	x, y := cellOf(t, h.view(), "every tuple in this rule is deleted")
	h.send(leftClick(x, y))
	hub, after := h.topOf(paneRules), h.view()
	h.send(leftClick(x, y))
	assert.Same(t, hub, h.topOf(paneRules))
	assert.Equal(t, after, h.view())
}

// What is asked before a write is asked of a pressed hint too.
func TestPressingApplyAsksBeforeItWrites(t *testing.T) {
	store := &fakeStore{}
	h := teamWs(t, store, added(3))
	h.planned()
	h.run()
	h.clickID(titleRegion + "a") // the heading has it, so the row does not
	require.NotNil(t, h.w.overlay, "no question:\n%s", h.view())
	assert.Zero(t, store.written())
	h.clickID("key:y")
	h.run()
	assert.NotZero(t, store.written(), "y did not apply:\n%s", h.view())
}

func TestADialogWithTypedTextSurvivesAClickOutside(t *testing.T) {
	h := modelWs(t, twoTypeModel, Options{})
	h.clickText("Another model file")
	h.press("ctrl+p")
	h.typeText("zz")
	require.True(t, h.w.overlay.Typed(), "nothing was typed:\n%s", h.view())
	h.click(1, 1)
	require.NotNil(t, h.w.overlay, "the text was thrown away")
	assert.Contains(t, h.view(), "esc discards what you typed")
	h.clickText("zz")
	assert.NotContains(t, h.view(), "esc discards what you typed", "a press in the form ends the note")
}

func TestHoverOnlyTints(t *testing.T) {
	h := narrowWs(t)
	x, y := cellOf(t, h.view(), "member-removed")
	before := h.w.View()
	h.send(tea.MouseMotionMsg{X: x, Y: y})
	assert.NotEmpty(t, h.w.hover)
	assert.NotEqual(t, before, h.w.View(), "nothing lit up")
	assert.Equal(t, 0, h.rulesCursor())
	h.press("down")
	assert.Empty(t, h.w.hover, "a key ends the hover")
}

func TestTheStartScreenHasHelp(t *testing.T) {
	h := newStartHarness(t, map[string]string{"found.yaml": miniMapping})
	h.press("?")
	assert.Contains(t, h.view(), "Help")
	on := h.selected()
	h.click(1, 1) // outside the box
	assert.NotContains(t, h.view(), "Help")
	assert.Equal(t, on, h.selected())
}

// The filter field stands over a list and nowhere else, and a press on it
// keeps what was already typed.
func TestTheFilterFieldIsOnlyOverAList(t *testing.T) {
	h := freshWs(t, recipeDoc(t, "organization.member.added"))
	h.resize(150, 42)
	field := func() bool {
		t.Helper()
		h.view()
		_, ok := h.w.sh.Regions().Find("key:/")
		return ok
	}
	if !field() {
		t.Fatalf("no filter field over the rules:\n%s", h.view())
	}
	h.press("/")
	h.typeText("member")
	h.clickID("key:/")
	if !strings.Contains(h.view(), "/ member") || h.w.stacks[h.w.active].Filter() == nil {
		t.Errorf("a press on the field lost the term:\n%s", h.view())
	}
	h.press("esc", "esc", "enter", "enter")
	if h.w.stacks[h.w.active].Filter() != nil {
		t.Fatalf("enter twice did not open something without a list:\n%s", h.view())
	}
	if field() {
		t.Errorf("a filter field over what cannot be filtered:\n%s", h.view())
	}
}

// Putting the sidebar away without choosing a section leaves the keys where
// they were, so what is typed goes on into the open form.
func TestClosingTheSidebarGivesTheFocusBack(t *testing.T) {
	for name, leave := range map[string]func(*wsHarness){
		"outside": func(h *wsHarness) { h.click(80, 10) },
		"esc":     func(h *wsHarness) { h.press("esc") },
		"button":  func(h *wsHarness) { h.clickID("sidebar") },
		"ctrl+b":  func(h *wsHarness) { h.press("ctrl+b") },
	} {
		h := narrowWs(t)
		h.clickID("sidebar")
		leave(h)
		require.NotEqual(t, shell.SidebarOver, h.w.sh.SidebarShown(), name)
		assert.Equal(t, shell.FocusPanel, h.w.focus, "%s, on a list", name)

		openPart(h, 0)
		require.True(t, h.w.typing(), name)
		h.clickID("sidebar")
		leave(h)
		assert.Equal(t, shell.FocusPanel, h.w.focus, "%s, on a form", name)
		h.typeText("qzz")
		assert.False(t, h.quit, name)
		assert.Contains(t, h.view(), "qzz", "%s: the form did not get the keys", name)
	}
}

// A press on the filter field starts typing wherever the keys are, and one
// elsewhere keeps what was typed as the filter.
func TestPressingAroundAFilterKeepsIt(t *testing.T) {
	h := narrowWs(t)
	term := func() string {
		t.Helper()
		return h.w.stacks[paneRules].top().(*rulesHub).list.Model.FilterValue()
	}
	h.press("/")
	h.typeText("removed")
	h.clickID("key:/")
	assert.Equal(t, "removed", term())
	assert.Contains(t, h.view(), "member-removed")
	assert.True(t, h.w.stacks[paneRules].FilterTyping())

	for name, press := range map[string]func(){
		"a section": func() { h.clickID("nav:2"); h.clickID("nav:0") },
		"a row":     func() { h.clickText("member-removed") },
		"a button":  func() { h.clickID("sidebar"); h.clickID("nav:0") },
	} {
		h.clickID("key:/")
		require.True(t, h.w.stacks[paneRules].FilterTyping(), name)
		press()
		assert.False(t, h.w.stacks[paneRules].FilterTyping(), "%s: still typing", name)
		assert.Equal(t, "removed", term(), name)
		assert.NotContains(t, h.view(), "member-added", "%s: the filter is gone", name)
	}

	h.press("esc", "esc") // clears the filter, then hands the keys to the sidebar
	require.Equal(t, shell.FocusSidebar, h.w.focus)
	h.clickID("key:/")
	assert.True(t, h.w.stacks[paneRules].FilterTyping(), "the field did nothing from the sidebar")
	h.typeText("added")
	assert.Equal(t, "added", term())
}

// Beside the rail the status row says what the badges would: findings first,
// each part whole or not at all, and never in the place of the hints.
func TestTheStatusRowKeepsWhatMattersBesideTheRail(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {80, 24}, {60, 16}} {
		h := loadedWs(t, twoRules)
		h.resize(size[0], size[1])
		h.w.View()
		h.w.findings = make([]mapping.Finding, 3)
		h.w.dirty = true
		h.w.tests = TestResults{Compiled: true, Outcomes: map[string]mapping.TestOutcome{}}
		for i := range 12 {
			h.w.tests.Outcomes[fmt.Sprint(i)] = mapping.TestOutcome{Passed: true}
		}
		rows := strings.Split(h.view(), "\n")
		foot := rows[len(rows)-1]
		t.Logf("%v %q", size, foot)
		assert.Contains(t, foot, "3 problems", "%v", size)
		assert.True(t, strings.Contains(foot, "a add") != strings.Contains(strings.Join(rows[:4], "\n"), "Add"),
			"add is said once: %v", size)
		assert.Regexp(t, `\? (more|help)`, foot, "%v", size)
		assert.NotContains(t, foot, "…", "%v", size)
		assert.NotContains(t, foot, "apply –", "%v", size)
		if size[0] == 100 {
			assert.Contains(t, foot, "tests 12/12", "%v", size)
		}
	}
}

// A short heading gives up a list's explanation instead of pushing the list
// down. A form's help line and Apply's store stay.
func TestAShortHeadingDropsAListsExplanation(t *testing.T) {
	d := testsDoc()
	d.Tests = []mapping.TestCase{ownTest(t, d, "added", memberAddedEvent())}
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		h := freshWs(t, d)
		h.resize(size[0], size[1])
		assert.NotContains(t, h.view(), "Each rule turns", "%v", size)
		h.press("3")
		assert.NotContains(t, h.view(), "pass against", "%v", size)

		a := applyWs(t, twoRules, &fakeStore{})
		a.resize(size[0], size[1])
		a.press("4")
		assert.Contains(t, a.view(), "store ", "%v", size)

		f := loadedWs(t, twoRules)
		f.resize(size[0], size[1])
		openPart(f, 0)
		_, help := f.w.stacks[paneRules].Heading()
		require.NotEmpty(t, help)
		assert.Contains(t, flat(f.view()), flat(strings.Fields(help)[0]), "%v", size)
	}
}

// A filter with nothing typed draws no selection: a press on a row closes it
// and selects the row, or chooses it where one click chooses.
func TestPressingARowUnderABlankFilter(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("/")
	assert.NotContains(t, footerKeys(h), "↵ accept filter")
	h.clickID("row:rules:1")
	assert.False(t, h.w.typing())
	assert.Equal(t, 1, h.w.stacks[paneRules].Depth(), "the first press only selects")
	h.clickID("row:rules:1")
	assert.Equal(t, 2, h.w.stacks[paneRules].Depth(), "the second opens")
}

// As in the workspace, the first press under a filter being typed keeps it and
// the second opens.
func TestAClickOpensAFileUnderAFilter(t *testing.T) {
	for name, open := range map[string]func(*startHarness){
		"the start list":   func(*startHarness) {},
		"the file browser": func(h *startHarness) { h.press("o") },
	} {
		t.Run(name, func(t *testing.T) {
			h := newStartHarness(t, map[string]string{"a.yaml": miniMapping, "b.yaml": miniMapping})
			open(h)
			h.press("/")
			h.typeText("b.")
			x, y := cellOf(t, h.view(), "b.yaml")
			h.click(x, y)
			assert.False(t, h.s.st.FilterTyping())
			require.Nil(t, h.s.chosen, "the first press only selects")
			h.click(cellOf(t, h.view(), "b.yaml"))
			require.NotNil(t, h.s.chosen, "not opened:\n%s", h.view())
			assert.Equal(t, "b.yaml", filepath.Base(h.s.chosen.path))
		})
	}
}

// A click puts the caret on the letter in a paste box, as in a form.
func TestAClickPutsTheCaretInAPasteBox(t *testing.T) {
	for name, open := range map[string]func(*Session) component{
		"event": func(s *Session) component { return newEventPaste(s) },
		"apply": func(s *Session) component { return newApplyPaste(s) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, &mapping.Document{}, nil, open)
			h.send(tea.PasteMsg{Content: "first\nabcdef\nlast"})
			out, m := hit.Scan(h.st.View(60, 10), "", nil)
			x, y := cellOf(t, plain(out), "def")
			at, ok := m.Press(x, y)
			require.True(t, ok, "nothing to press:\n%s", plain(out))
			h.st.Press(at)
			h.typeText("X")
			assert.Contains(t, plain(h.st.View(60, 10)), "abcXdef")
		})
	}
}
