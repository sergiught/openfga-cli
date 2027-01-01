package shell

import (
	"image/color"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// headedShell is a shell with a sidebar on a 30-row terminal, showing Tuples.
func headedShell(w int) *Shell {
	s := newSidebarShell(w)
	s.SetSize(w, 30)
	s.SetFocus(FocusPanel)
	s.SetMain("Tuples", "BODYCELL")
	return s
}

// frame is the shell's rows without their styling.
func frame(s *Shell) []string { return strings.Split(ansi.Strip(s.View()), "\n") }

// pane is one frame row's main pane: what starts at the body's left edge.
func pane(s *Shell, y int) string {
	bx, _ := s.MainBodyOrigin()
	return strings.TrimRight(ansi.Cut(frame(s)[y], bx, s.width), " ")
}

// The heading stands between two rows of air; a short terminal gives them up.
func TestTheHeadingHasAirAroundItUnlessTheTerminalIsShort(t *testing.T) {
	s := headedShell(110)
	_, h := s.MainSize()
	if pane(s, 1) != "" || pane(s, 2) != "Tuples" || pane(s, 3) != "" {
		t.Errorf("heading rows = %q %q %q", pane(s, 1), pane(s, 2), pane(s, 3))
	}
	if _, by := s.MainBodyOrigin(); by != 4 || h != 30-bottomRows-4 {
		t.Errorf("body starts on row %d and has %d rows, want 4 and %d", by, h, 30-bottomRows-4)
	}

	s.SetSize(110, tallHeight-1)
	_, h = s.MainSize()
	if _, by := s.MainBodyOrigin(); by != 2 || pane(s, 2) != "BODYCELL" || h != tallHeight-1-bottomRows-2 {
		t.Errorf("short: body starts on row %d (%q) with %d rows", by, pane(s, 2), h)
	}
}

// headingRow is the heading's row drawn in w cells.
func headingRow(s *Shell, w int) string {
	head, _ := s.titleRow(s.mainTitle, plainName, w)
	return strings.TrimRight(ansi.Strip(hit.Strip(head)), " ")
}

// The count stands beside the title and the filter at the far end of the
// list's column, the tagline between them while both leave it room.
func TestTheFilterStandsAtTheEndOfTheHeading(t *testing.T) {
	s := headedShell(150)
	s.SetMainSubtitle("who has which relation to what")
	s.SetTop("", "", "64")
	filter := ""
	s.SetMainFilter(func(w int) string { return ansi.Truncate(filter, w, "…") })
	list := func() string {
		head, _ := s.titleRow(s.mainTitle, plainName, 80)
		return ansi.Strip(hit.Strip(head))
	}
	const left = "Tuples  64  who has which relation to what"
	field := " / filter" + strings.Repeat(" ", filterWidth-9)
	if got := list(); got != left+strings.Repeat(" ", 80-len(left)-filterWidth)+field {
		t.Errorf("no filter: heading = %q", got)
	}
	filter = "filter: ann"
	s.SetTop("", "", "8 of 64")
	got := list()
	if !strings.HasPrefix(got, "Tuples  8 of 64  who has") || !strings.HasSuffix(got, " filter: ann"+strings.Repeat(" ", filterWidth-12)) {
		t.Errorf("filtered: list heading = %q", got)
	}
}

// Whatever else is on the row, the filter is there to be read: the count goes
// first, then the title gives way, and the row never overflows its column.
func TestTheFilterAlwaysHasRoom(t *testing.T) {
	for _, tc := range []struct {
		name, title, filter, meta string
		lw                        int
	}{
		{"long filter", "Tuples", "filter: " + strings.Repeat("a", 60), "8 of 10 tuples", 40},
		{"long title", "Tuples ▸ first 500 — press f to narrow", "filter: ann", "8 of 500 tuples", 40},
		{"narrow column", "Assertions", "filter: ann", "8 of 10 assertions", 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := headedShell(120)
			s.SetMain(tc.title, "body")
			s.SetTop("", "", tc.meta)
			s.SetMainFilter(func(w int) string { return ansi.Truncate(tc.filter, w, "…") })
			list := headingRow(s, tc.lw)
			if !strings.Contains(list, "filter: a") || !strings.Contains(list, tc.title[:4]) {
				t.Errorf("list heading = %q, want the filter and the start of the title", list)
			}
			// Only the narrow column has no room for the count.
			if got, want := strings.Contains(list, tc.meta), tc.lw > 20; got != want {
				t.Errorf("list heading = %q, count shown = %v, want %v", list, got, want)
			}
			if got := lipgloss.Width(list); got > tc.lw {
				t.Errorf("list heading = %q, %d cells in %d", list, got, tc.lw)
			}
		})
	}
}

// The count stays beside the title; a column too narrow for the tagline drops
// the tagline.
func TestTheCountStaysBesideTheTitle(t *testing.T) {
	const sub = "who has which relation to what"
	s := headedShell(120)
	s.SetMainSubtitle(sub)
	s.SetTop("", "", "10 tuples")
	if got := headingRow(s, 60); got != "Tuples  10 tuples  "+sub {
		t.Errorf("room for both: %q", got)
	}
	if got := headingRow(s, 30); got != "Tuples  10 tuples" {
		t.Errorf("no room for the tagline: %q", got)
	}
}

// The footer drops actions it has no room for; the ones named here are then
// shown in the heading, so filtering is never a hidden key.
func TestTheHeadingNamesTheFilterKeysTheFooterDropped(t *testing.T) {
	const sub = "who has which relation to what"
	s := headedShell(120)
	s.SetMainSubtitle(sub)
	s.SetMainHints("/", "f")
	s.SetActions([]Action{{"n", "new"}, {"d", "delete"}, {"e", "export"}, {"/", "filter"}, {"f", "server filter"}})
	if got := pane(s, 2); got != "Tuples  "+sub {
		t.Errorf("room in the footer: heading = %q", got)
	}
	s.SetSize(66, 30)
	s.SetStatus(Status{Position: "tuple 1/8", Keys: []string{"esc back", "? help"}})
	if foot := lastLine(ansi.Strip(s.View())); strings.Contains(foot, "/ filter") {
		t.Fatalf("the footer has room for the filter: %q", foot)
	}
	if got := pane(s, 2); got != "Tuples  / filter · f server filter" {
		t.Errorf("no room in the footer: heading = %q", got)
	}
	// Loading text pushes actions out of the footer for a moment; the heading
	// must not blink with it.
	s.SetSize(120, 30)
	s.SetStatus(Status{Position: "tuple 1/8", Left: strings.Repeat("loading ", 9), Keys: []string{"esc back", "? help"}})
	if foot := lastLine(ansi.Strip(s.View())); strings.Contains(foot, "/ filter") {
		t.Fatalf("the loading text should push the filter out: %q", foot)
	}
	if got := pane(s, 2); got != "Tuples  "+sub {
		t.Errorf("while loading: heading = %q", got)
	}
}

// The two filters are only told apart side by side: when the footer has room for
// one of them, the heading still names both.
func TestTheHeadingNamesBothFiltersTogether(t *testing.T) {
	s := headedShell(120)
	s.SetMainSubtitle("who has which relation to what")
	s.SetMainHints("/", "f")
	s.SetActions([]Action{{"n", "new"}, {"/", "filter"}, {"f", "server filter"}})
	s.SetStatus(Status{Position: "tuple 1/8", Keys: []string{"esc back", "? help"}})
	for w := 90; w >= 40; w-- {
		s.SetSize(w, 30)
		foot := lastLine(ansi.Strip(s.View()))
		if !strings.Contains(foot, "/ filter") || strings.Contains(foot, "f server filter") {
			continue
		}
		if got := pane(s, 2); !strings.Contains(got, "/ filter · f server filter") {
			t.Errorf("%d columns: heading = %q", w, got)
		}
		return
	}
	t.Fatal("no width drops just the second filter")
}

// A dialog's keys take the footer over; the heading behind it stays as it was.
func TestTheHeadingStaysPutBehindADialog(t *testing.T) {
	s := headedShell(66)
	s.SetMainSubtitle("who has which relation to what")
	s.SetMainHints("/")
	s.SetStatus(Status{Position: "tuple 1/8", Keys: []string{"esc back", "? help"}})
	s.SetActions([]Action{{"n", "new"}, {"d", "delete"}, {"e", "export"}, {"/", "filter"}})
	if got := pane(s, 2); got != "Tuples  / filter" {
		t.Fatalf("heading = %q", got)
	}
	s.SetDialog("Delete", "Delete this tuple?")
	for name, acts := range map[string][]Action{"keys": {{"ctrl+s", "save"}}, "none": nil} {
		s.SetActions(acts)
		if got := pane(s, 2); got != "Tuples  / filter" {
			t.Errorf("behind a dialog (%s): heading = %q", name, got)
		}
	}
}

// The filter's field is a step brighter while keys go to it.
func TestTheFilterBrightensWhileItIsTypedIn(t *testing.T) {
	s := headedShell(150)
	view := func(w int) string { return ansi.Truncate("/ ann", w, "…") }
	painted := func(c color.Color) bool {
		pre, _, _ := strings.Cut(lipgloss.NewStyle().Background(c).Render("x"), "x")
		head, _ := s.titleRow(s.mainTitle, plainName, 80)
		return strings.Contains(head, pre)
	}
	s.SetMainFilter(view)
	if !painted(style.BgRaised) || painted(style.BgHighlight) {
		t.Error("a kept filter is not on the field's own colour")
	}
	s.SetMainFilterTyping(true)
	if painted(style.BgRaised) || !painted(style.BgHighlight) {
		t.Error("the filter being typed in is not brighter")
	}
	s.SetMainFilter(view)
	if painted(style.BgHighlight) {
		t.Error("a new filter starts as if it were typed in")
	}
}

// Over a panel beside the list, the filter and the buttons span the panel.
func TestTheFilterIsAsWideAsThePanelUnderIt(t *testing.T) {
	for _, w := range []int{120, 141, 180} {
		for _, buttons := range [][]widget.Button{nil, {{Key: "a", Label: "Add"}}} {
			s := headedShell(w)
			s.SetMainFilter(func(int) string { return "" })
			s.SetMainActions(buttons)
			s.SetPanel(&Panel{Title: "Details", Body: "BODY"})
			if !s.SideBySide() {
				t.Fatalf("%d columns: the panel covers the list", w)
			}
			s.View()
			field, ok := s.Regions().Find("key:/")
			if !ok {
				t.Fatalf("%d columns: no filter", w)
			}
			if got, want := field.X, w-s.panelWidth(); got != want {
				t.Errorf("%d columns, %d buttons: the filter starts at %d, the panel at %d", w, len(buttons), got, want)
			}
			if len(buttons) == 0 && field.X+field.W != w {
				t.Errorf("%d columns: the filter ends at %d", w, field.X+field.W)
			}
			for _, row := range frame(s) {
				if ansi.StringWidth(row) > w {
					t.Errorf("%d columns: a row is %d wide", w, ansi.StringWidth(row))
				}
			}
			s.SetPanel(nil)
			s.View()
			if field, _ = s.Regions().Find("key:/"); field.W != filterWidth {
				t.Errorf("%d columns: without a panel the filter is %d wide", w, field.W)
			}
		}
	}
}
