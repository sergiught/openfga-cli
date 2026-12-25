package shell

import (
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// DetailGutter is the space between a list and the detail beside it.
const DetailGutter = 2

// SetMain sets the main pane title and body.
func (s *Shell) SetMain(title, body string) { s.mainTitle, s.mainBody = title, body }

// SetMainSubtitle sets faint text after the main title, dropped whole when it
// does not fit. The default, "", draws nothing.
func (s *Shell) SetMainSubtitle(sub string) { s.mainSub = sub }

// SetMainDetail names the detail in the main pane. Beside a list listW columns
// wide it heads a column of its own; with listW 0 it has the pane to itself and
// is named after the main title, "Tuples ▸ Selected tuple". With title "" the
// column stays empty; "" and 0 clear it.
func (s *Shell) SetMainDetail(title string, listW int) {
	s.detailTitle, s.detailListW = style.SanitizeTerminal(title), listW
	s.detailNotes = nil
}

// SetMainDetailNotes sets faint text at the far end of the detail's column,
// longest first: the first that fits beside its title shows. SetMainDetail,
// called before it, clears them.
func (s *Shell) SetMainDetailNotes(notes ...string) { s.detailNotes = notes }

// SetMainFilter sets what draws the main list's filter in at most w cells, ""
// while there is none; nil says there is nothing to filter and no field is drawn.
func (s *Shell) SetMainFilter(view func(w int) string) { s.mainFilter = view }

// SetMainActions sets the buttons at the far end of the heading. A short row
// drops them from the right.
func (s *Shell) SetMainActions(bs []widget.Button) { s.mainActions = bs }

// SetMainShortMeta gives shorter forms of the count, best first, each tried
// before a button is dropped from the heading.
func (s *Shell) SetMainShortMeta(forms ...string) { s.shortMeta = forms }

// SetMainHints names the action keys the heading shows, in place of the
// subtitle, when the footer has no room for one of them.
func (s *Shell) SetMainHints(keys ...string) { s.mainHints = keys }

// headRows is the height of the main pane's heading: the title between two rows
// of air, or the title alone under tallHeight.
func (s *Shell) headRows() int {
	if s.height < tallHeight {
		return 1
	}
	return 3
}

// headColumns are the title of the heading's row, w cells wide, the columns it
// has and those of a detail named beside it.
func (s *Shell) headColumns(w int) (title string, listW, detailW int, beside bool) {
	title, listW = s.mainTitle, w
	detailW = w - s.detailListW - DetailGutter
	beside = s.detailListW > 0 && detailW > 0
	if beside {
		listW = s.detailListW
	} else if s.detailTitle != "" {
		title += icons.ASCII(" ▸ ") + s.detailTitle
	}
	return title, listW, detailW, beside
}

// headButtons are the heading's buttons that are on the screen and whose keys
// are still theirs: a dialog or a menu takes the keys for itself.
func (s *Shell) headButtons() []widget.Button {
	if s.dialogTitle != "" || s.dialogBody != "" || s.menu != "" || len(s.mainActions) == 0 {
		return nil
	}
	title, listW, _, _ := s.headColumns(max(s.width-s.sideWidth()-2, 1))
	_, n := s.titleRow(title, lipgloss.NewStyle(), listW)
	return s.mainActions[:n]
}

// inHeading is whether one of the heading's buttons does what a footer hint
// names. From the sidebar "↵" does something else.
func (s *Shell) inHeading(buttons []widget.Button, a Action) bool {
	key := KeyToken(a.Key + " " + a.Label)
	if key == "" || key == "enter" && s.focus == FocusSidebar {
		return false
	}
	return slices.ContainsFunc(buttons, func(b widget.Button) bool {
		return b.Key == key || b.ID == "key:"+key
	})
}

// renderHeading draws the main pane's heading rows, w cells wide.
func (s *Shell) renderHeading(w int) []string {
	name := lipgloss.NewStyle().Bold(true).Foreground(style.Fg)
	if s.focus == FocusPanel {
		name = name.Foreground(style.Primary)
	} else if style.Active.Name == "mono" {
		// No colour to show which region has focus: only the focused title
		// stays bold.
		name = name.Bold(false)
	}

	title, listW, detailW, beside := s.headColumns(w)
	head, _ := s.titleRow(title, name, listW)
	if beside && s.detailTitle != "" {
		head += strings.Repeat(" ", max(listW-lipgloss.Width(head), 0)+DetailGutter) +
			s.detailRow(name, detailW)
	}
	if s.headRows() == 1 {
		return []string{head}
	}
	return []string{"", head, ""}
}

// detailRow is the detail's title and the note that fits at the far end.
func (s *Shell) detailRow(name lipgloss.Style, w int) string {
	row := name.Render(ansi.Truncate(s.detailTitle, w, "…"))
	for _, note := range s.detailNotes {
		note = icons.ASCII(style.SanitizeTerminal(note))
		if gap := w - lipgloss.Width(row) - lipgloss.Width(note); note != "" && gap >= 2 {
			return row + strings.Repeat(" ", gap) + style.Faint.Render(note)
		}
	}
	return row
}

// The filter field's width: at rest, the least that still says what it is, and
// shrunk to its key.
const (
	filterWidth = 24
	filterLeast = 10
	filterKey   = 3
	titleLeast  = 5 // of a title cut short beside its count
)

// titleRow is the heading's one row in w cells: the title, its count and the
// subtitle, then the filter field and the buttons at the far end. A short row
// gives up the subtitle, then narrows the field, then drops buttons from the
// right. It also says how many buttons it shows.
func (s *Shell) titleRow(title string, name lipgloss.Style, w int) (string, int) {
	views := make([]string, len(s.mainActions))
	for i, b := range s.mainActions {
		views[i] = b.View()
	}
	count := ""
	if s.mainMeta != "" {
		count = style.Faint.Render(s.mainMeta)
	}
	// A field with a term in it is being read, so it never shrinks to its key.
	term, full, least := 0, 0, 0
	if s.mainFilter != nil {
		term = lipgloss.Width(s.mainFilter(w))
		full, least = filterWidth, filterLeast
		if term > 0 {
			full = max(filterWidth, term+2)
			least = min(term+2, filterLeast+6)
		}
	}

	left := func(title, count string) string {
		if count == "" {
			return name.Render(title)
		}
		return name.Render(title) + "  " + count
	}
	head := left(title, count)
	headW := lipgloss.Width(head)
	right := func(field, n int) (string, int) {
		var parts []string
		if field > 0 {
			parts = append(parts, s.filterField(field, term > 0))
		}
		if n > 0 {
			parts = append(parts, strings.Join(views[:n], " "))
		}
		r := strings.Join(parts, "  ")
		return r, lipgloss.Width(r)
	}
	join := func(left, right string, rightW int) string {
		if rightW == 0 {
			return left
		}
		return left + strings.Repeat(" ", max(w-lipgloss.Width(left)-rightW, 2)) + right
	}
	fits := func(leftW, rightW int) bool {
		if rightW > 0 {
			rightW += 2
		}
		return leftW+rightW <= w
	}

	n := len(views)
	narrow := min(filterKey, full)
	if term > 0 {
		narrow = least
	}
	for _, short := range s.shortMeta {
		if _, rw := right(narrow, n); fits(headW, rw) {
			break
		}
		count = ""
		if short != "" {
			count = style.Faint.Render(short)
		}
		head = left(title, count)
		headW = lipgloss.Width(head)
	}
	r, rw := right(full, n)
	for _, sub := range s.subtitles() {
		if fits(headW+2+lipgloss.Width(sub), rw) {
			return join(head+"  "+sub, r, rw), n
		}
	}
	// room is what the title, the count and n buttons leave for the field.
	room := func(n int) int {
		_, bw := right(0, n)
		if bw > 0 {
			bw += 2
		}
		return w - headW - 2 - bw
	}
	field := min(full, room(n))
	if field < least {
		field = least
		if term == 0 {
			field = min(filterKey, full)
		}
	}
	_, rw = right(field, n)
	for n > 0 && !fits(headW, rw) {
		n--
		for n > 0 && s.mainActions[n].Joined { // no half a pair
			n--
		}
		_, rw = right(field, n)
	}
	if term > 0 {
		field = min(full, max(room(n), least))
	}
	r, rw = right(field, n)
	if fits(headW, rw) {
		return join(head, r, rw), n
	}

	// Not even the title and the field: they share the row.
	if term > 0 {
		// The count stays where the title and the term can still be read.
		keep, countW := min(term+2, filterLeast+6), lipgloss.Width(count)+2
		if count == "" || w-countW-2-keep < titleLeast {
			keep, countW, count = min(term+2, w*2/3), 0, ""
		}
		head = left(ansi.Truncate(title, max(w-countW-2-keep, 1), "…"), count)
		r, rw = right(min(full, max(w-2-lipgloss.Width(head), 1)), 0)
		return join(head, r, rw), 0
	}
	avail := w
	if rw > 0 {
		avail -= rw + 2
	}
	if count != "" {
		count = ansi.Truncate(count, max(avail-min(lipgloss.Width(title), avail/2)-2, 1), "…")
		title = ansi.Truncate(title, max(avail-lipgloss.Width(count)-2, 1), "…")
	} else {
		title = ansi.Truncate(title, max(avail, 1), "…")
	}
	return join(left(title, count), r, rw), n
}

// filterField is the filter as a field w cells wide, its key alone when that is
// all there is room for. A press on it types in it.
func (s *Shell) filterField(w int, term bool) string {
	open, shut := " ", " "
	mono := style.Active.Name == "mono"
	if mono {
		open, shut = "[", "]"
	}
	inner := max(w-2, 1)
	slash := lipgloss.NewStyle().Foreground(style.Primary).Render("/")
	text := slash
	switch {
	case term:
		text = s.mainFilter(inner)
	case w >= filterLeast:
		text += " " + style.Faint.Render("filter")
	}
	field := open + padLine(text, inner) + shut
	if !mono {
		field = style.TintRows(field, w, style.BgRaised)
	}
	return hit.Mark("key:/", field)
}

// setHeadHints picks the actions the heading names, given that the footer shows
// the first n of actions: those named by SetMainHints, all of them once one is missing. A
// dialog's own keys leave the heading behind it as it was.
func (s *Shell) setHeadHints(actions []Action, n int) {
	if s.dialogTitle != "" || s.dialogBody != "" {
		return
	}
	s.headHints = nil
	named := func(a Action) bool { return slices.Contains(s.mainHints, a.Key) }
	if slices.ContainsFunc(actions[n:], named) {
		for _, a := range actions {
			if named(a) {
				s.headHints = append(s.headHints, a)
			}
		}
	}
}

// subtitles are the texts to put after the title, best first: the action keys
// for the heading, as many as fit, or else the subtitle.
func (s *Shell) subtitles() []string {
	var hints, out []string
	for _, a := range s.headHints {
		hints = append(hints, lipgloss.NewStyle().Foreground(style.Muted).Render(icons.ASCII(a.Key))+
			" "+style.Faint.Render(icons.ASCII(a.Label)))
	}
	for n := len(hints); n > 0; n-- {
		out = append(out, strings.Join(hints[:n], style.Faint.Render(" · ")))
	}
	if len(out) == 0 && s.mainSub != "" {
		out = append(out, style.Faint.Render(s.mainSub))
	}
	return out
}
