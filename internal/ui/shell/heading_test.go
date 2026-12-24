package shell

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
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

// The sidebar's vertical line hangs from the rule under the top bar: nothing
// blank between them, and a junction where they meet.
func TestTheSidebarLineMeetsTheTopRule(t *testing.T) {
	s := headedShell(110)
	rows := frame(s)
	at := func(y int) string { return ansi.Cut(rows[y], s.sidebarOccupied(), s.sidebarOccupied()+1) }
	if at(1) != "┬" || at(2) != "│" {
		t.Errorf("rule and line at the sidebar's edge = %q over %q, want ┬ over │", at(1), at(2))
	}
	if strings.Count(rows[1], "─") != 109 {
		t.Errorf("the rule must span the rest of the width: %q", rows[1])
	}
	if n := frame(headedShell(60)); strings.Contains(n[1], "┬") {
		t.Errorf("no sidebar, no junction: %q", n[1])
	}
}

// The rule over the status bar meets the line beside the sidebar from below. It
// takes a row of the body, so a short terminal gives it up.
func TestARuleOverTheStatusBarUnlessTheTerminalIsShort(t *testing.T) {
	s := headedShell(110)
	rows := frame(s)
	at := s.sidebarOccupied()
	if got, want := rows[28], strings.Repeat("─", at)+"┴"+strings.Repeat("─", 109-at); got != want {
		t.Errorf("row over the status bar = %q, want %q", got, want)
	}
	if s.InBody(28) || !s.InBody(27) {
		t.Error("the body must end over the rule")
	}
	s.SetToast("saved")
	if got := frame(s)[28]; got != rows[28] {
		t.Errorf("the toast covers the rule: %q", got)
	}
	s.SetToast("")
	s.SetDialog("Tall", strings.Repeat("line\n", 60))
	if got := frame(s)[28]; got != rows[28] {
		t.Errorf("a tall dialog covers the rule: %q", got)
	}
	s.SetDialog("", "")
	if got := frame(headedShell(60))[28]; got != strings.Repeat("─", 60) {
		t.Errorf("no sidebar: row over the status bar = %q", got)
	}

	s.SetSize(110, shortHeight-1)
	if row := frame(s)[shortHeight-3]; strings.Contains(row, "─") || !s.InBody(shortHeight-3) {
		t.Errorf("short: row over the status bar = %q, want the body's", row)
	}
}

// The heading and its rule replace the blank row, so the body starts where it
// always did; a short terminal gives the rule up first.
func TestTheHeadingHasARuleUnlessTheTerminalIsShort(t *testing.T) {
	s := headedShell(110)
	w, h := s.MainSize()
	if got := pane(s, 2); got != "Tuples" {
		t.Errorf("heading row = %q", got)
	}
	if got := pane(s, 3); got != strings.Repeat("─", w) {
		t.Errorf("rule row = %q, want %d cells of rule", got, w)
	}
	if _, by := s.MainBodyOrigin(); by != 4 || h != 30-s.bottomRows()-4 {
		t.Errorf("body starts on row %d and has %d rows, want 4 and %d", by, h, 30-s.bottomRows()-4)
	}

	s.SetSize(110, shortHeight-1)
	_, h = s.MainSize()
	if _, by := s.MainBodyOrigin(); by != 3 || pane(s, 3) != "BODYCELL" || h != shortHeight-1-statusHeight-3 {
		t.Errorf("short: body starts on row %d (%q) with %d rows", by, pane(s, 3), h)
	}
}

// A detail beside a list heads its own column: both names on one row, both
// rules on the next, with the gutter open between them.
func TestAListAndItsDetailAreTwoHeadedColumns(t *testing.T) {
	s := headedShell(120)
	w, _ := s.MainSize()
	s.SetMainDetail("Selected tuple", 40)
	head, rule := pane(s, 2), pane(s, 3)
	if ansi.Cut(head, 0, 42) != "Tuples"+strings.Repeat(" ", 36) || ansi.Cut(head, 42, 200) != "Selected tuple" {
		t.Errorf("heading row = %q", head)
	}
	if want := strings.Repeat("─", 40) + "  " + strings.Repeat("─", w-42); rule != want {
		t.Errorf("rule row = %q, want %q", rule, want)
	}

	// With nothing selected the list keeps its column and the other has no rule.
	s.SetMainDetail("", 40)
	if got := pane(s, 3); got != strings.Repeat("─", 40) {
		t.Errorf("rule row without a detail name = %q", got)
	}
	// And a name wider than its column is cut.
	s.SetMainDetail(strings.Repeat("n", 200), 40)
	if got := ansi.Cut(pane(s, 2), 42, 300); lipgloss.Width(got) != w-42 || !strings.HasSuffix(got, "…") {
		t.Errorf("a long detail name = %q, want it cut to %d cells", got, w-42)
	}
	// A short terminal has the names and no rules.
	s.SetSize(120, shortHeight-1)
	s.SetMainDetail("Selected tuple", 40)
	if !strings.Contains(pane(s, 2), "Selected tuple") || pane(s, 3) != "BODYCELL" {
		t.Errorf("short: %q over %q", pane(s, 2), pane(s, 3))
	}
}

// A detail that has the pane to itself reads as a step into the section.
func TestADetailAloneIsNamedAfterItsSection(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	s := headedShell(90)
	s.SetMainDetail("Selected tuple", 0)
	w, _ := s.MainSize()
	if got := pane(s, 2); got != "Tuples ▸ Selected tuple" {
		t.Errorf("heading = %q", got)
	}
	if got := pane(s, 3); got != strings.Repeat("─", w) {
		t.Errorf("rule = %q, want one rule across the pane", got)
	}
	icons.Apply(icons.ModeOff)
	if got := pane(s, 2); got != "Tuples > Selected tuple" {
		t.Errorf("glyphs off: heading = %q", got)
	}
}

// The detail is the bright column while the pane has the keys, as its card
// was; from the sidebar both columns rest.
func TestOnlyAFocusedPaneLightsTheDetailHeading(t *testing.T) {
	s := headedShell(120)
	s.SetMainDetail("Selected tuple", 40)
	w, _ := s.MainSize()
	rule := strings.Repeat("─", w-42)
	lit := lipgloss.NewStyle().Foreground(style.Primary).Render(rule)
	rest := lipgloss.NewStyle().Foreground(style.Subtle).Render(rule)
	name := func(c string) bool { return strings.Contains(s.View(), c) }
	on := lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render("Selected tuple")
	if !name(lit) || !name(on) {
		t.Error("focused: the detail's name and rule must be in the primary colour")
	}
	s.SetFocus(FocusSidebar)
	if name(lit) || name(on) || !name(rest) {
		t.Error("unfocused: the detail's name and rule must be at rest")
	}
}

// A server's text cannot reach the terminal through the detail's name.
func TestTheDetailNameIsSanitized(t *testing.T) {
	s := headedShell(120)
	s.SetMainDetail("GET /x\x1b]0;pwned\x07\nnext", 40)
	if v := s.View(); strings.Contains(v, "\x1b]0;") || len(strings.Split(v, "\n")) != 30 {
		t.Errorf("the name reached the terminal raw: %q", pane(s, 2))
	}
}

// The filter takes the tagline's place, and the count stays on the right of
// the list's column.
func TestAFilterReplacesTheTagline(t *testing.T) {
	s := headedShell(120)
	s.SetMainSubtitle("who has which relation to what")
	s.SetMainDetail("Selected tuple", 50)
	filter := ""
	s.SetMainFilter(func(w int) string { return ansi.Truncate(filter, w, "…") })
	if got := pane(s, 2); !strings.Contains(got, "Tuples  who has which relation to what") {
		t.Errorf("no filter: heading = %q", got)
	}
	filter = "filter: ann"
	s.SetTop("", "", "8 of 10 tuples")
	head := pane(s, 2)
	if got := ansi.Cut(head, 0, 50); got != "Tuples  filter: ann"+strings.Repeat(" ", 17)+"8 of 10 tuples" {
		t.Errorf("filtered: list heading = %q", got)
	}
	if !strings.HasSuffix(head, "  Selected tuple") {
		t.Errorf("filtered: heading = %q", head)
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
			s.SetMainDetail("Selected", tc.lw)
			s.SetTop("", "", tc.meta)
			s.SetMainFilter(func(w int) string { return ansi.Truncate(tc.filter, w, "…") })
			head := pane(s, 2)
			list := ansi.Cut(head, 0, tc.lw)
			if !strings.Contains(list, "filter: a") || !strings.Contains(list, tc.title[:4]) {
				t.Errorf("list heading = %q, want the filter and the start of the title", list)
			}
			if strings.Contains(list, tc.meta) {
				t.Errorf("list heading = %q, want no count when there is no room", list)
			}
			if got := ansi.Cut(head, tc.lw, 200); got != "  Selected" {
				t.Errorf("the detail's name moved: %q", got)
			}
		})
	}
}

// A count that says something the page needs outranks the tagline; one that
// only repeats the sidebar's gives way to it.
func TestAnOptionalCountYieldsToTheTagline(t *testing.T) {
	const sub = "who has which relation to what"
	s := headedShell(120)
	s.SetMainSubtitle(sub)
	s.SetTop("", "", "10 tuples")
	s.SetMainDetail("Selected tuple", 40)
	list := func() string { return strings.TrimRight(ansi.Cut(pane(s, 2), 0, 40), " ") }
	if got := list(); got != "Tuples"+strings.Repeat(" ", 25)+"10 tuples" {
		t.Errorf("a count to keep: %q", got)
	}
	s.SetMainMetaOptional(true)
	if got := list(); got != "Tuples  "+sub {
		t.Errorf("an optional count: %q", got)
	}
	s.SetMainDetail("Selected tuple", 60)
	if got := strings.TrimRight(ansi.Cut(pane(s, 2), 0, 60), " "); !strings.HasPrefix(got, "Tuples  "+sub) || !strings.HasSuffix(got, "10 tuples") {
		t.Errorf("room for both: %q", got)
	}
	// Too narrow for the tagline, the count is worth its place.
	s.SetMainDetail("Selected tuple", 30)
	if got := strings.TrimRight(ansi.Cut(pane(s, 2), 0, 30), " "); got != "Tuples"+strings.Repeat(" ", 15)+"10 tuples" {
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
	s.SetStatus(Status{Mode: "TUPLES", Position: "tuple 1/8", Keys: []string{"esc back", "? help"}})
	if foot := lastLine(ansi.Strip(s.View())); strings.Contains(foot, "/ filter") {
		t.Fatalf("the footer has room for the filter: %q", foot)
	}
	if got := pane(s, 2+1); got != "Tuples  / filter · f server filter" {
		t.Errorf("no room in the footer: heading = %q", got)
	}
	// Loading text pushes actions out of the footer for a moment; the heading
	// must not blink with it.
	s.SetSize(120, 30)
	s.SetStatus(Status{Mode: "TUPLES", Position: "tuple 1/8", Left: strings.Repeat("loading ", 9), Keys: []string{"esc back", "? help"}})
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
	s.SetStatus(Status{Mode: "TUPLES", Position: "tuple 1/8", Keys: []string{"esc back", "? help"}})
	for w := 90; w >= 40; w-- {
		s.SetSize(w, 30)
		foot := lastLine(ansi.Strip(s.View()))
		if !strings.Contains(foot, "/ filter") || strings.Contains(foot, "f server filter") {
			continue
		}
		if got := pane(s, 3); !strings.Contains(got, "/ filter · f server filter") {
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
	s.SetStatus(Status{Mode: "TUPLES", Position: "tuple 1/8", Keys: []string{"esc back", "? help"}})
	s.SetActions([]Action{{"n", "new"}, {"d", "delete"}, {"e", "export"}, {"/", "filter"}})
	if got := pane(s, 3); got != "Tuples  / filter" {
		t.Fatalf("heading = %q", got)
	}
	s.SetDialog("Delete", "Delete this tuple?")
	for name, acts := range map[string][]Action{"keys": {{"ctrl+s", "save"}}, "none": nil} {
		s.SetActions(acts)
		if got := pane(s, 3); got != "Tuples  / filter" {
			t.Errorf("behind a dialog (%s): heading = %q", name, got)
		}
	}
}

// A detail's notes share its heading row, at the far end of its column. The
// first that fits shows, so they are given longest first.
func TestADetailsNoteStandsAtTheEndOfItsColumn(t *testing.T) {
	s := headedShell(140)
	w, _ := s.MainSize()
	room := w - 42
	title := "mapping.yaml"
	both, short := "pgup/pgdn 1-9/99 · ctrl+t input payload", "ctrl+t input payload"
	for _, tc := range []struct {
		name, title, want string
		notes             []string
	}{
		{"the first", title, both, []string{both, short}},
		{"a shorter one", strings.Repeat("n", room-len(short)-2), short, []string{both, short}},
		{"none fits", strings.Repeat("n", room-len(short)), "", []string{both, short}},
		{"an empty one", title, "", []string{""}},
	} {
		s.SetMainDetail(tc.title, 40)
		s.SetMainDetailNotes(tc.notes...)
		want := tc.title
		if tc.want != "" {
			want += strings.Repeat(" ", room-lipgloss.Width(tc.title)-lipgloss.Width(tc.want)) + tc.want
		}
		if got := strings.TrimRight(ansi.Cut(pane(s, 2), 42, 300), " "); got != want {
			t.Errorf("%s: heading = %q, want %q", tc.name, got, want)
		}
	}
	// The next title starts without the last one's notes.
	s.SetMainDetail(title, 40)
	if got := strings.TrimRight(ansi.Cut(pane(s, 2), 42, 300), " "); got != title {
		t.Errorf("heading = %q, want no note left over", got)
	}
}
