package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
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

func leftClick(x, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
}

// click draws the screen, as the program does between messages, then clicks.
func (h *wsHarness) click(x, y int) {
	h.w.View()
	h.send(leftClick(x, y))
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
		if got := a.View().MouseMode; got != tea.MouseModeCellMotion {
			t.Errorf("%s: mouse mode %v", name, got)
		}
	}
}

func TestClickOnTheSidebar(t *testing.T) {
	h := narrowWs(t)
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
	for _, width := range []int{130, 80} {
		for _, dirty := range []bool{false, true} {
			h := teamWs(t, &fakeStore{}, added(3))
			h.resize(width, 30)
			h.w.dirty = dirty
			label := h.eventLabels()[2]
			h.clickText(label)
			if got := h.w.apply.list.Model.Index(); got != 2 {
				t.Errorf("width %d dirty %v: selected event %d:\n%s", width, dirty, got, h.view())
			}
			if _, below := h.w.subtitle(); (below != "") != (width == 80) {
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
	h.clickText("member-removed ›")
	if got := h.w.check.list.Model.Index(); got != 1 || h.w.active != paneCheck {
		t.Fatalf("first click: finding %d pane %v:\n%s", got, h.w.active, h.view())
	}
	h.clickText("member-removed ›")
	if h.w.active != paneRules {
		t.Fatalf("a click on the selected finding did not jump:\n%s", h.view())
	}
}

func TestClickOnAFooterKeyPressesIt(t *testing.T) {
	h := narrowWs(t)
	h.clickText("? more") // the help key, once hints are dropped
	if !h.w.help {
		t.Fatalf("a click on ? more:\n%s", h.view())
	}
	h.press("esc")
	h.clickText("/ filter")
	if !h.w.stacks[paneRules].Filtering() {
		t.Fatalf("a click on / filter:\n%s", h.view())
	}
}

func TestHintKey(t *testing.T) {
	for hint, want := range map[string]string{
		"a add":                  "a",
		"↵ open":                 "enter",
		"esc back to list":       "esc",
		"ctrl+s save":            "ctrl+s",
		"ctrl+c/q stop":          "ctrl+c",
		"ctrl+t file/event":      "ctrl+t",
		"alt+↵ new line":         "alt+enter",
		"tab next pane":          "tab",
		"space select":           "space",
		"/ filter":               "/",
		"? help":                 "?",
		"n / esc / enter cancel": "n",
		"1-4 panes":              "",
		"↑↓ move":                "",
		"pgup / pgdown":          "",
		"":                       "",
	} {
		k, ok := hintKey(hint)
		got := ""
		if ok {
			got = k.String()
		}
		if got != want {
			t.Errorf("hintKey(%q) = %q, want %q", hint, got, want)
		}
	}
}

func TestClickAroundADialog(t *testing.T) {
	quitting := func() *wsHarness {
		h := narrowWs(t)
		h.w.doc.Rules[0].Name, h.w.dirty = "renamed", true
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
	h.click(3, 39) // the footer row, whatever it shows
	if h.w.overlay != nil || h.quit {
		t.Fatalf("a click on the footer under a dialog: overlay %v quit %v", h.w.overlay != nil, h.quit)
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
			// Its second line: rows left uncounted would put it past the list.
			h.click(dx+2, dy+y+1)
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
	h.clickText("Tests")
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

func TestClickWhileTyping(t *testing.T) {
	h := teamWs(t, &fakeStore{}, added(3))
	h.press("v")
	h.typeText("{")
	typed := h.view()
	for _, text := range []string{"Rules", "Tests"} {
		h.clickText(text)
	}
	h.click(2, 30) // the empty sidebar
	if h.w.active != paneApply || h.w.focus != shell.FocusPanel {
		t.Fatalf("a click while typing: pane %v focus %v", h.w.active, h.w.focus)
	}
	if h.view() != typed {
		t.Fatalf("a click while typing changed the text:\n%s", h.view())
	}
}

// With a filter being typed, a click selects and keeps what was typed; a second
// click does not open, which would accept the filter.
func TestClickWhileFiltering(t *testing.T) {
	h := narrowWs(t)
	h.press("/")
	h.typeText("member")
	h.run()
	h.clickText("member-removed")
	h.clickText("member-removed")
	st := h.w.stacks[paneRules]
	if h.rulesCursor() != 1 || !st.Filtering() || st.Depth() != 1 {
		t.Fatalf("cursor %d filtering %v depth %d:\n%s", h.rulesCursor(), st.Filtering(), st.Depth(), h.view())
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
	h.wheel(tea.MouseWheelDown, 50, 10)
	if h.rulesCursor() != 1 {
		t.Fatalf("wheel down: cursor %d", h.rulesCursor())
	}
	h.wheel(tea.MouseWheelUp, 50, 10)
	if h.rulesCursor() != 0 {
		t.Fatalf("wheel up: cursor %d", h.rulesCursor())
	}
	h.wheel(tea.MouseWheelDown, 2, 10)
	h.wheel(tea.MouseWheelLeft, 50, 10)
	if h.rulesCursor() != 0 || h.w.active != paneRules {
		t.Fatalf("wheel over the sidebar, or sideways: cursor %d pane %v", h.rulesCursor(), h.w.active)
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

func TestClickOnTheStartScreen(t *testing.T) {
	h := newStartHarness(t, map[string]string{"found.yaml": miniMapping})
	list := h.s.st.items[0].(*start).list
	click := func(text string) {
		t.Helper()
		x, y := cellOf(t, h.view(), text)
		h.send(leftClick(x, y))
	}

	on := h.selected()
	click("FOUND HERE")
	if h.selected() != on {
		t.Fatalf("a click on a heading moved to %q", h.selected())
	}
	h.send(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
	if !strings.Contains(h.selected(), "New from Auth0") {
		t.Fatalf("wheel down is on %q", h.selected())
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
	h.send(leftClick(x, y))
	if h.s.st.Depth() != 2 {
		t.Fatalf("a click on ↵ open:\n%s", h.view())
	}
}
