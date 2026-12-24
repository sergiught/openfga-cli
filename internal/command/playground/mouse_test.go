package playground

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// screenAt is the screen cell where text is first drawn right of the sidebar.
func screenAt(t *testing.T, m Model, text string) (x, y int) {
	t.Helper()
	screen := ansi.Strip(m.View().Content)
	bx, by := m.sh.MainBodyOrigin()
	for y, line := range strings.Split(screen, "\n") {
		if y < by {
			continue
		}
		body := ansi.TruncateLeft(line, bx, "")
		if i := strings.Index(body, text); i >= 0 {
			return bx + lipgloss.Width(body[:i]), y
		}
	}
	t.Fatalf("%q is not on screen:\n%s", text, screen)
	return 0, 0
}

// clickAt clicks the cell of the frame as it is drawn now, as a click of its
// own rather than the rest of a double click.
func clickAt(m Model, x, y int) Model {
	m.View()
	m.guard = hit.Repeat{}
	nm, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	nm, _ = nm.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: x, Y: y})
	return nm.(Model)
}

func clickOn(t *testing.T, m Model, text string) Model {
	t.Helper()
	x, y := screenAt(t, m, text)
	return clickAt(m, x, y)
}

// restQueryAt is Tuple Queries at rest in a window of the given size.
func restQueryAt(t *testing.T, w, h int) Model {
	t.Helper()
	return press(t, sizedModel(t, w, h), "6")
}

// onField is the cell of field i's label, found in the fields' own column: the
// question drawn beside the fields has the labels' words too.
func onField(t *testing.T, m Model, i int) (x, y int) {
	t.Helper()
	label := []string{"User", "Relation", "Object"}[i]
	bx, _ := m.sh.MainBodyOrigin()
	screen := ansi.Strip(m.View().Content)
	for y, line := range strings.Split(screen, "\n") {
		body := ansi.TruncateLeft(line, bx, "")
		if strings.HasPrefix(body, "┃ "+label) || strings.HasPrefix(body, "  "+label) {
			return bx + 2, y
		}
	}
	t.Fatalf("no %s field on screen:\n%s", label, screen)
	return 0, 0
}

// labelRow is the drawn row holding text, as plain text.
func labelRow(t *testing.T, m Model, text string) string {
	t.Helper()
	_, y := screenAt(t, m, text)
	return strings.Split(ansi.Strip(m.View().Content), "\n")[y]
}

// The sizes are the wide layout, the roomy single column and the tight one.
var querySizes = [][2]int{{110, 32}, {62, 32}, {70, 20}}

func TestQueryAtRestSaysWhereEnterTypes(t *testing.T) {
	for _, size := range querySizes {
		m := restQueryAt(t, size[0], size[1])
		if row := labelRow(t, m, "User"); !strings.Contains(row, "enter to type") {
			t.Fatalf("%v: User does not say how to type:\n%s", size, m.View().Content)
		}
		_, userY := screenAt(t, m, "User")
		ux, _ := screenAt(t, m, "User")
		if got := ansi.Strip(m.View().Content); !strings.Contains(strings.Split(got, "\n")[userY], "┃ User") {
			t.Fatalf("%v: User has no bar:\n%s", size, got)
		}
		editing := press(t, m, "enter")
		if x, y := screenAt(t, editing, "User"); x != ux || y != userY {
			t.Errorf("%v: enter moved User from %d,%d to %d,%d", size, ux, userY, x, y)
		}
		if strings.Contains(ansi.Strip(editing.View().Content), "enter to type") {
			t.Errorf("%v: the hint stays while typing", size)
		}
		if rest, typing := strings.Count(m.queryBody(), "\n"), strings.Count(editing.queryBody(), "\n"); rest != typing {
			t.Errorf("%v: rows at rest %d, typing %d", size, rest, typing)
		}
	}
}

func TestQueryMarkStaysOnTheFieldThatWasLeft(t *testing.T) {
	m := press(t, press(t, press(t, restQueryAt(t, 110, 32), "enter"), "down"), "esc")
	_, y := onField(t, m, 1)
	if row := strings.Split(ansi.Strip(m.View().Content), "\n")[y]; !strings.Contains(row, "┃ Relation") || !strings.Contains(row, "enter to type") {
		t.Fatalf("the mark should be on Relation: %q", row)
	}
	// Another mode's form at rest marks a field too.
	m = press(t, m, "tab")
	if !strings.Contains(ansi.Strip(m.View().Content), "enter to type") {
		t.Fatalf("no mark after switching mode:\n%s", m.View().Content)
	}
}

func TestClickOnAQueryFieldStartsTypingThere(t *testing.T) {
	for _, size := range querySizes {
		// The label and the input both belong to the field.
		for row := range 2 {
			at := restQueryAt(t, size[0], size[1])
			x, y := onField(t, at, 1)
			m := clickAt(at, x, y+row)
			if !m.editing || m.qform.FocusedIndex() != 1 || m.focus != shell.FocusPanel {
				t.Errorf("%v: click on row %d of Relation: editing=%v field=%d", size, row, m.editing, m.qform.FocusedIndex())
			}
			if m.queryPendingGen != 0 {
				t.Errorf("%v: a click sent a query", size)
			}
		}
	}
}

func TestClickFromTheSidebarStartsTyping(t *testing.T) {
	m := restQueryAt(t, 110, 32)
	m.focus = shell.FocusSidebar
	x, y := onField(t, m, 2)
	m = clickAt(m, x, y)
	if !m.editing || m.qform.FocusedIndex() != 2 || m.focus != shell.FocusPanel {
		t.Fatalf("editing=%v field=%d focus=%v", m.editing, m.qform.FocusedIndex(), m.focus)
	}
}

func TestClickMovesBetweenQueryFieldsAndKeepsTheText(t *testing.T) {
	m := press(t, restQueryAt(t, 110, 32), "enter")
	for _, r := range "user:x" {
		m = press(t, m, string(r))
	}
	x, y := onField(t, m, 2)
	m = clickAt(m, x, y)
	if !m.editing || m.qform.FocusedIndex() != 2 || m.qform.Values()[0] != "user:x" {
		t.Fatalf("editing=%v field=%d values=%q", m.editing, m.qform.FocusedIndex(), m.qform.Values())
	}
	m = press(t, m, "d")
	if m.qform.Values()[2] != "d" {
		t.Fatalf("typing after the click went elsewhere: %q", m.qform.Values())
	}
}

// A row of the suggestion list belongs to the field above it, and a press takes
// the completion on it.
func TestClickOnASuggestionRowTakesItIntoItsField(t *testing.T) {
	m := restQueryAt(t, 110, 32)
	m.graph = suggestGraph()
	m.graph.Types = append(m.graph.Types, fga.TypeNode{Name: "tenant"})
	m.rebuildQueryForm()
	m = press(t, press(t, m, "enter"), "t")
	x, y := screenAt(t, m, "team:  tenant:")
	m = clickAt(m, x, y)
	if !m.editing || m.qform.FocusedIndex() != 0 || m.qform.Values()[0] != "team:" {
		t.Fatalf("editing=%v field=%d values=%q", m.editing, m.qform.FocusedIndex(), m.qform.Values())
	}
}

func TestClickOnTheContextSwitchFlipsIt(t *testing.T) {
	for _, size := range querySizes[:2] {
		for _, editing := range []bool{false, true} {
			m := restQueryAt(t, size[0], size[1])
			if editing {
				m = press(t, m, "enter")
			}
			m = clickOn(t, m, contextToggle)
			if !m.qShowContext || !m.editing || m.qform.FocusedIndex() != 3 {
				t.Fatalf("%v editing=%v: context=%v editing=%v field=%d",
					size, editing, m.qShowContext, m.editing, m.qform.FocusedIndex())
			}
			screenAt(t, m, "Context (JSON)")
			m = clickOn(t, m, "‹ on ›")
			if m.qShowContext {
				t.Fatalf("%v: a second click did not flip it back", size)
			}
		}
	}
}

func TestClickBesideTheQueryFieldsDoesNothing(t *testing.T) {
	m := restQueryAt(t, 110, 32)
	x, y := onField(t, m, 1)
	w, _ := m.contentSize()
	bx, _ := m.sh.MainBodyOrigin()
	if got := clickAt(m, bx+w-3, y); got.editing || got.qform.FocusedIndex() != 0 {
		t.Errorf("a click on the answer pane started typing")
	}
	// The blank row under a field, and the rows under the form.
	if got := clickAt(m, x, y+2); got.editing {
		t.Errorf("a click between fields started typing")
	}
	if got := clickAt(m, x, m.height-3); got.editing {
		t.Errorf("a click under the form started typing")
	}
}

func TestClickReactsToNothingBehindADialogOrATooSmallWindow(t *testing.T) {
	base := restQueryAt(t, 110, 32)
	x, y := onField(t, base, 1)
	for name, m := range map[string]Model{
		"help":    press(t, base, "?"),
		"palette": press(t, base, "ctrl+k"),
	} {
		if _, body := m.dialogContent(); body == "" {
			t.Fatalf("%s: setup: no dialog", name)
		}
		if got := clickAt(m, x, y); got.editing || got.qform.FocusedIndex() != 0 {
			t.Errorf("%s: the field behind reacted", name)
		}
	}
	nm, _ := base.Update(tea.WindowSizeMsg{Width: 39, Height: 32})
	small := nm.(Model)
	for y := range 32 {
		for x := range 39 {
			if got := clickAt(small, x, y); got.editing || got.section != secQuery || got.qmode != 0 || got.focus != small.focus {
				t.Fatalf("too small: a click at %d,%d did something", x, y)
			}
		}
	}
}

// apiLogsAt is API Logs with n requests, paths /req-00 and up, drawn once.
func apiLogsAt(t *testing.T, w, h, n int) Model {
	t.Helper()
	m := sizedModel(t, w, h)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	for i := range n {
		m.recorder.Add(logEntry(i))
	}
	m = press(t, m, "9")
	m.View()
	return m
}

func logEntry(i int) apilog.Entry {
	e := sampleEntry()
	e.URL = fmt.Sprintf("https://api.example/req-%02d", i)
	return e
}

func selectedPath(m Model) string {
	entries := m.recorder.Snapshot()
	return urlPath(entries[len(entries)-1-m.apiLogSel].URL)
}

func TestClickOnAnAPILogRowSelectsIt(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {70, 24}, {40, 10}} {
		m := apiLogsAt(t, size[0], size[1], 40)
		m.focus = shell.FocusSidebar
		text := "req-37"
		m = clickOn(t, m, text)
		if got := selectedPath(m); got != "/"+text || m.focus != shell.FocusPanel {
			t.Errorf("%v: selected %s", size, got)
		}
	}
}

func TestClickOnAPILogRowsInAScrolledList(t *testing.T) {
	m := apiLogsAt(t, 120, 20, 40)
	m = press(t, m, "G")
	m = clickOn(t, m, "req-03")
	if got := selectedPath(m); got != "/req-03" {
		t.Fatalf("selected %s", got)
	}
}

func TestClickOnAPILogDetailAndHeadingsSelectsNothing(t *testing.T) {
	m := apiLogsAt(t, 120, 32, 5)
	_, rowY := screenAt(t, m, "req-02")
	sx, _ := screenAt(t, m, "Status:")
	if got := clickAt(m, sx, rowY); got.apiLogSel != 0 {
		t.Errorf("a click in the detail pane selected %d", got.apiLogSel)
	}
	for _, heading := range []string{"API ", "method"} {
		if got := clickOn(t, m, heading); got.apiLogSel != 0 {
			t.Errorf("a click on %q selected %d", heading, got.apiLogSel)
		}
	}
	// Narrow, with the detail open, the list is not on screen.
	m = press(t, apiLogsAt(t, 70, 24, 5), "enter")
	if !m.detailFull {
		t.Fatal("setup: the detail should be open")
	}
	bx, by := m.sh.MainBodyOrigin()
	for y := by; y < by+10; y++ {
		if got := clickAt(m, bx+2, y); got.apiLogSel != 0 {
			t.Errorf("a click on row %d of the detail selected %d", y, got.apiLogSel)
		}
	}
}

// Requests keep arriving: a click picks the row that was drawn under it.
func TestClickOnAnAPILogRowWhileRequestsArrive(t *testing.T) {
	// A full log drops its oldest entry for each one that arrives, so its length
	// does not tell how far the rows moved.
	for _, held := range []int{5, apiLogHistory} {
		m := apiLogsAt(t, 120, 32, held)
		text := fmt.Sprintf("req-%02d", held-3)
		x, y := screenAt(t, m, text)
		for i := held; i < held+3; i++ {
			m.recorder.Add(logEntry(i))
		}
		// Not clickAt, which draws the frame anew first.
		nm, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
		m = nm.(Model)
		if got := selectedPath(m); got != "/"+text {
			t.Fatalf("%d held: selected %s, want /%s", held, got, text)
		}
		// Their messages arrive after the click and must not move it on.
		for range 3 {
			nm, _ := m.Update(apiLogMsg{})
			m = nm.(Model)
		}
		if got := selectedPath(m); got != "/"+text {
			t.Fatalf("%d held: after the messages the selection is %s", held, got)
		}
	}
}

func TestClickOnAClearedAPILogSelectsNothing(t *testing.T) {
	m := apiLogsAt(t, 120, 32, 5)
	x, y := screenAt(t, m, "req-02")
	m.recorder.Clear()
	if got := clickAt(m, x, y); got.apiLogSel != 0 {
		t.Fatalf("selected %d of an empty log", got.apiLogSel)
	}
}
