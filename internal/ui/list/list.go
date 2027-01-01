// Package list wraps bubbles/list with a task-pilot-style delegate: a thick
// left-border selection accent, title+description rows or a table, and built-in
// filtering. It draws the rows itself, so it can scroll them one at a time.
// Styling is driven by the active theme and can be refreshed via Restyle.
package list

import (
	"bytes"
	"image/color"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// Item is a generic list row carrying display text plus an id/index payload.
type Item struct {
	TitleText string
	DescText  string
	// TitleColor, when set, is the title's colour, a tuple part's say. It is
	// not escape codes in TitleText, which the filter's underline would split.
	TitleColor color.Color
	Filter     string
	ID         string
	Index      int
	Cells      []string // a table's row, one per column
	Heading    bool     // names the rows under it, and shows with the first
	Pinned     bool     // no "/" filter takes it away, and it goes below the matches
}

// Title implements list.DefaultItem.
func (i Item) Title() string { return i.TitleText }

// Description implements list.DefaultItem.
func (i Item) Description() string { return i.DescText }

// FilterValue implements list.Item.
func (i Item) FilterValue() string {
	if i.Filter != "" {
		return i.Filter
	}
	return i.TitleText
}

var _ list.DefaultItem = Item{}

// List wraps a bubbles list.Model.
type List struct {
	Model     list.Model
	delegate  list.DefaultDelegate
	compact   bool
	unfocused bool

	// Motion state, fed by the owner each frame (see SetMotion). The defaults
	// (trail 1, from -1) render exactly the static list.
	md        *motionDelegate
	trail     float64
	trailFrom int
	moved     bool
	moveFrom  int

	name    string
	height  int // as given to SetSize, the table's header included
	cols    []Column
	twoLine bool
	layout  []placed // the columns of the view being drawn

	offset  int  // the first row drawn
	follow  bool // the next view brings the selection into it
	wheeled bool // the view was moved away, and a reload keeps it there
	held    Item // what was selected when it was
	seenIdx int
	seenFit int

	drawn   []Item // the rows of the last view, and the index of the first
	drawnAt int
}

// SetMotion sets how far the selection trail has run and the row it fades
// from (-1 for none). 1, -1 is the settled, static list.
func (l *List) SetMotion(trail float64, from int) {
	l.trail, l.trailFrom = trail, from
}

// TrailFrom is the row the selection trail fades from (-1 for none).
func (l *List) TrailFrom() int { return l.trailFrom }

// TakeMove reports, and clears, a selection change recorded by Update,
// SelectIndex or SelectID: from is the row the selection left.
func (l *List) TakeMove() (from int, ok bool) {
	from, ok = l.moveFrom, l.moved
	l.moved = false
	return from, ok
}

func (l *List) noteMove(before int) {
	if after := l.Model.Index(); after != before && !l.moved {
		l.moved, l.moveFrom = true, before
	}
}

// motionDelegate wraps the themed delegate to draw the selection trail. With
// the trail settled it is a pure pass-through.
type motionDelegate struct{ l *List }

func (d *motionDelegate) Height() int {
	if d.l.table() {
		return 1
	}
	return d.l.delegate.Height()
}

// Spacing is a blank line between rows of three lines and more. One line or two
// read as one row without it, and a short window shows more of them.
func (d *motionDelegate) Spacing() int {
	if d.Height() > 2 {
		return 1
	}
	return 0
}
func (d *motionDelegate) Update(msg tea.Msg, m *list.Model) tea.Cmd {
	return d.l.delegate.Update(msg, m)
}

// Render draws one row. The selected row is marked by a bar and a soft tint;
// every other row goes through motion untouched.
func (d *motionDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	// While the filter is being typed bubbles draws every row unselected, so
	// the user sees no row that Enter would pick. Draw the selection as it is
	// once the filter is applied (an empty filter stays dimmed on purpose).
	if m.FilterState() == list.Filtering && m.FilterValue() != "" {
		m.SetFilterState(list.FilterApplied)
	}
	if index != m.Index() || style.Active.Name == "mono" {
		d.render(w, m, index, item)
		return
	}
	var buf bytes.Buffer
	d.render(&buf, m, index, item)
	_, _ = io.WriteString(w, style.ReadableRows(buf.String(), m.Width(), style.SelectionTint(!d.l.unfocused)))
}

func (d *motionDelegate) render(w io.Writer, m list.Model, index int, item list.Item) {
	l := d.l
	if it, ok := item.(Item); ok && l.table() {
		_, _ = io.WriteString(w, l.tableRow(m, index, it))
		return
	}
	if it, ok := item.(Item); ok && it.TitleColor != nil {
		plain := l.delegate.Styles
		defer func() { l.delegate.Styles = plain }()
		l.delegate.Styles.NormalTitle = plain.NormalTitle.Foreground(it.TitleColor)
		l.delegate.Styles.SelectedTitle = plain.SelectedTitle.Foreground(it.TitleColor)
	}
	if l.trail >= 1 || l.trailFrom < 0 {
		l.delegate.Render(w, m, index, item)
		return
	}
	var buf bytes.Buffer
	l.delegate.Render(&buf, m, index, item)
	out := buf.String()
	if index == l.trailFrom && index != m.Index() {
		first, rest, _ := strings.Cut(out, "\n")
		mark := lipgloss.NewStyle().Foreground(style.Blend(style.Secondary, style.BgBase, l.trail)).Render(icons.ASCII("▏"))
		out = mark + ansi.TruncateLeft(first, 1, "")
		if rest != "" || strings.Contains(buf.String(), "\n") {
			out += "\n" + rest
		}
	}
	_, _ = io.WriteString(w, out)
}

// SetRowLines sets how many lines a row takes: its title and n-1 lines of
// description. Compact rows are one line whatever this is.
func (l *List) SetRowLines(n int) {
	l.delegate.SetHeight(n)
	l.Model.SetDelegate(l.md)
}

// New creates a list with the themed delegate.
func New() *List {
	d := list.NewDefaultDelegate()
	l := &List{delegate: d, trail: 1, trailFrom: -1}
	l.md = &motionDelegate{l: l}
	model := list.New(nil, l.md, 0, 0)
	model.SetShowHelp(false)
	model.SetShowStatusBar(false)
	model.SetShowPagination(false) // the rows scroll; there are no pages to number
	// The title bar line is already reserved whenever filtering is enabled (the
	// "/" filter input is drawn there). Turn the title on so that reserved line
	// names an applied filter, at no extra height. HideTitleBar gives it up.
	model.SetShowTitle(true)
	model.Styles.TitleBar = lipgloss.NewStyle().Padding(0, 0, 0, 2)
	model.Styles.Title = style.Faint
	model.FilterInput.Prompt = "/ "
	// The app owns quitting (ctrl+c / q are handled by the playground's key
	// router). Leaving the list's built-in q/esc quit bindings active would let
	// a bare q hard-quit the whole TUI from any list-backed section, bypassing
	// that routing.
	model.DisableQuitKeybindings()
	l.Model = model
	l.Restyle()
	return l
}

// Restyle rebuilds the delegate styling from the current theme.
func (l *List) Restyle() {
	if l.compact {
		l.delegate.ShowDescription = false
	} else {
		l.delegate.ShowDescription = true
	}
	width := l.Model.Width()
	// The delegate cuts a row to the width before styling it. MaxWidth only keeps
	// it there in a pane too narrow for the selection bar; Width would wrap it.
	sel := SelectedStyle(!l.unfocused)
	accent := sel.GetBorderLeftForeground()
	l.delegate.Styles = list.DefaultItemStyles{
		NormalTitle:   lipgloss.NewStyle().Foreground(style.Fg).Padding(0, 0, 0, 2),
		NormalDesc:    lipgloss.NewStyle().Foreground(style.Muted).Padding(0, 0, 0, 2),
		SelectedTitle: sel.MaxWidth(width),
		SelectedDesc: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: icons.Bar()}, false, false, false, true).
			BorderForeground(accent).
			Foreground(style.Muted).
			Padding(0, 0, 0, 1).MaxWidth(width),
		DimmedTitle: lipgloss.NewStyle().Foreground(style.Muted).Padding(0, 0, 0, 2),
		DimmedDesc:  lipgloss.NewStyle().Foreground(style.Faintc).Padding(0, 0, 0, 2),
		FilterMatch: lipgloss.NewStyle().Underline(true).Foreground(style.Keyword),
	}
	l.Model.Styles.Title = style.Faint
	field.StyleInput(&l.Model.FilterInput)
	in := l.Model.FilterInput.Styles()
	in.Focused.Prompt = lipgloss.NewStyle().Foreground(style.Primary)
	in.Blurred.Prompt = in.Focused.Prompt
	l.Model.FilterInput.SetStyles(in)
	l.Model.SetDelegate(l.md)
}

// SelectedStyle is the selected-row style: a thick left bar and one column of
// padding. Focused it is the primary bar with a bold primary title; unfocused
// the pane dims it (subtle bar, plain title; mono has no colour to dim with so
// it keeps the bar and only drops bold). Other selectable rows, such as the
// Tests tree, use it so every selection looks the same.
func SelectedStyle(focused bool) lipgloss.Style {
	accent, fg, bold := style.Primary, style.Primary, true
	if !focused {
		if style.Active.Name != "mono" {
			accent, fg = style.Subtle, style.Fg
		}
		bold = false
	}
	return lipgloss.NewStyle().
		Border(lipgloss.Border{Left: icons.Bar()}, false, false, false, true).
		BorderForeground(accent).
		Foreground(fg).Bold(bold).
		Padding(0, 0, 0, 1)
}

// SetFocused marks whether the list's pane has keyboard focus. An unfocused
// list dims its selected row (the default is focused).
func (l *List) SetFocused(on bool) {
	if l.unfocused == !on {
		return
	}
	l.unfocused = !on
	l.Restyle()
}

// matchWords is the "/" filter: it keeps the rows that contain every word of
// term, in any order and ignoring case, and leaves them in list order. Each
// word's first occurrence is marked, in rune positions of the row as written
// (lower-casing rune by rune keeps them, though not the byte offsets).
func matchWords(term string, targets []string) []list.Rank {
	words := strings.Fields(strings.Map(unicode.ToLower, term))
	ranks := []list.Rank{}
rows:
	for i, target := range targets {
		row := strings.Map(unicode.ToLower, target)
		var marks []int
		for _, word := range words {
			at := strings.Index(row, word)
			if at < 0 {
				continue rows
			}
			from := utf8.RuneCountInString(row[:at])
			for p := range utf8.RuneCountInString(word) {
				marks = append(marks, from+p)
			}
		}
		slices.Sort(marks)
		ranks = append(ranks, list.Rank{Index: i, MatchedIndexes: slices.Compact(marks)})
	}
	return ranks
}

// Matches reports whether the "/" filter keeps row for term, for a list that
// filters its own rows.
func Matches(term, row string) bool {
	return len(matchWords(term, []string{row})) == 1
}

// filterMarkingTitles is matchWords with its matches marked on the items'
// titles, the text a row draws, instead of on their filter text.
func filterMarkingTitles(items []Item) list.FilterFunc {
	return func(term string, targets []string) []list.Rank {
		var ranks, pinned []list.Rank
		for _, r := range matchWords(term, targets) {
			if !items[r.Index].Pinned {
				r.MatchedIndexes = titleMatches(items[r.Index].TitleText, targets[r.Index], r.MatchedIndexes)
				ranks = append(ranks, r)
			}
		}
		for i, it := range items {
			if it.Pinned {
				pinned = append(pinned, list.Rank{Index: i})
			}
		}
		// Below the matches, so the first of them is still the one selected.
		ranks = append(ranks, pinned...)
		return ranks
	}
}

// titleMatches moves match positions from a row's filter text to its title,
// word by word. Positions in a word the title does not show are dropped.
func titleMatches(title, filter string, at []int) []int {
	if title == filter {
		return at
	}
	var moved []int
	from, start := 0, 0 // byte offset in title, rune offset in filter
	for _, word := range strings.Split(filter, " ") {
		n := utf8.RuneCountInString(word)
		if i := strings.Index(title[from:], word); i >= 0 && n > 0 {
			shift := utf8.RuneCountInString(title[:from+i]) - start
			for _, p := range at {
				if p >= start && p < start+n {
					moved = append(moved, p+shift)
				}
			}
			from += i + len(word)
		}
		start += n + 1
	}
	return moved
}

// SetItems replaces the list items, re-running an applied "/" filter over them.
//
// bubbles hands that re-run back as a command carrying a FilterMatchesMsg, but
// that message is applied by whichever list receives it — so a caller that
// routes messages by "the section on screen" can hand one list's matches to
// another, or drop it entirely and leave a filtered list rendering nothing. It
// is pure text matching over the items just set, with nothing to wait on, so
// it runs inline here instead and never escapes. (bubbles does the same in its
// own Model.SetFilterText.)
func (l *List) SetItems(items []Item) {
	old := l.Model.VisibleItems()
	rows := make([]list.Item, len(items))
	for i, it := range items {
		rows[i] = it
	}
	l.Model.Filter = filterMarkingTitles(items)
	if cmd := l.Model.SetItems(rows); cmd != nil {
		// Update early-returns on a FilterMatchesMsg, so the command it hands back
		// is always nil.
		if msg := cmd(); msg != nil {
			l.Model, _ = l.Model.Update(msg)
		}
	}
	// SetItems counts its pages from the rows it is replacing: with a filter
	// applied the new matches do not exist yet. SetSize counts them again, so
	// pgup and pgdn land where they should.
	l.Model.SetSize(l.Model.Width(), l.Model.Height())
	// A reload can leave fewer rows than the cursor was sitting on. bubbles
	// rebuilds the paginator but not the cursor within the page, so on a partly
	// filled last page the cursor can end up past the last visible row and the
	// pane renders with nothing highlighted until an arrow key nudges it. This
	// is not filter-specific; an unfiltered list shrinks the same way.
	if n := len(l.Model.VisibleItems()); n > 0 && l.Model.Index() >= n {
		l.Model.Select(n - 1)
	}
	if l.wheeled {
		l.keepPlace(old)
	}
	l.nameFilter()
}

// ResetFilter clears an applied "/" filter and puts the title bar back to its
// rest. Callers must not reach through to Model.ResetFilter, which leaves
// the title naming a filter that is no longer applied.
func (l *List) ResetFilter() {
	l.Model.ResetFilter()
	l.follow = true
	l.nameFilter()
}

// KeepFilter accepts the "/" filter being typed even when it matches nothing,
// which enter would otherwise drop.
func (l *List) KeepFilter() {
	l.Model.SetFilterState(list.FilterApplied)
	l.nameFilter()
}

// SetFilterPlaceholder sets the example text shown inside the "/" filter input
// before the user types anything, hinting at what can be matched.
func (l *List) SetFilterPlaceholder(ph string) {
	l.Model.FilterInput.Placeholder = ph
}

// nameFilter fills the title bar with the term of an applied "/" filter, and
// with nothing otherwise.
//
// Naming the applied term matters because bubbles hides the input once the
// filter is accepted, so an applied filter is otherwise invisible: the rows are
// narrowed and nothing on screen says by what.
func (l *List) nameFilter() {
	l.Model.Title = ""
	if l.FilterApplied() {
		l.Model.Title = truncateTitle(l.Model.FilterInput.Prompt+l.Model.FilterValue(), l.titleWidth())
	}
}

// HideTitleBar gives the title bar's row to the items, for a caller that shows
// the filter itself (see FilterView).
func (l *List) HideTitleBar() {
	l.Model.SetShowTitle(false)
	l.Model.SetShowFilter(false)
}

// FilterView is the "/" filter in at most w cells, for a caller that hid the
// title bar: the input while it is being typed, the term once it is applied,
// and "" with no filter.
func (l *List) FilterView(w int) string {
	in := l.Model.FilterInput
	switch l.Model.FilterState() {
	case list.Filtering:
		// Only as wide as its text, so what follows it stays close. One cell is
		// the cursor's, and the text scrolls to keep it in sight.
		text := in.Value()
		if text == "" {
			text = in.Placeholder
		}
		in.SetWidth(max(min(lipgloss.Width(text), w-lipgloss.Width(in.Prompt)-1), 1))
		at := in.Position()
		in.SetCursor(0)
		in.SetCursor(at)
		return ansi.Truncate(in.View(), w, "…")
	case list.FilterApplied:
		return ansi.Truncate(in.Styles().Blurred.Prompt.Render(in.Prompt)+lipgloss.NewStyle().Foreground(style.Fg).Render(in.Value()), w, "…")
	}
	return ""
}

// titleWidth is the room the title bar has. Measured, not derived: bubbles
// truncates the title against the pane width but renders it inside a padded
// bar, so the last few columns overflow — a title of Width()-1 already puts the
// line one column over, and an overflowing title wraps, which costs the app a
// row and pushes its footer off screen. TestTitleBarBudget and
// TestTitleBarBudgetIsTight pin it from above and below.
func (l *List) titleWidth() int { return l.Model.Width() - 2 }

// truncateTitle keeps the title bar inside its pane: overflowing it wraps, and
// the extra line pushes the app's own footer off screen.
func truncateTitle(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

// SetSize sets the list dimensions.
func (l *List) SetSize(width, height int) {
	l.height = height
	if l.table() {
		height = max(height-1, 0)
	}
	l.Model.SetWidth(width)
	l.Model.SetHeight(height)
	// The title is truncated against the pane, so a narrower pane needs it
	// recomputed — otherwise a title sized for the old width overflows, wraps,
	// and costs the app the row its footer sits on until some message happens to
	// reach this list again.
	l.nameFilter()
	l.Restyle()
}

// SetCompact toggles single-line rows (title only) and
// restyles. Callers that want the description folded into the row build a
// combined single-line title before SetItems; this only controls the delegate.
func (l *List) SetCompact(b bool) {
	l.compact = b
	l.Restyle()
}

// Selected returns the highlighted item and whether one exists.
func (l *List) Selected() (Item, bool) {
	if it := l.Model.SelectedItem(); it != nil {
		return it.(Item), true
	}
	return Item{}, false
}

// DropPageKeys stops the given keys from paging the list. bubbles binds d and u
// to next/previous page; a section where d is a command (delete) must not page
// on it.
func (l *List) DropPageKeys(drop ...string) {
	strip := func(keys []string) []string {
		var out []string
		for _, k := range keys {
			if !slices.Contains(drop, k) {
				out = append(out, k)
			}
		}
		return out
	}
	l.Model.KeyMap.NextPage.SetKeys(strip(l.Model.KeyMap.NextPage.Keys())...)
	l.Model.KeyMap.PrevPage.SetKeys(strip(l.Model.KeyMap.PrevPage.Keys())...)
}

// SettingFilter reports whether the user is currently typing a filter.
func (l *List) SettingFilter() bool { return l.Model.SettingFilter() }

// blankFilter is a filter opened with nothing typed in it yet.
func (l *List) blankFilter() bool { return l.SettingFilter() && l.Model.FilterValue() == "" }

// NoHit reports whether the filter being typed matches no row.
func (l *List) NoHit() bool {
	return l.SettingFilter() && !l.blankFilter() && len(l.Model.VisibleItems()) == 0
}

// lineBreaks is a run of blanks with a line break or a tab in it.
var lineBreaks = regexp.MustCompile(` *[\r\n\t][ \r\n\t]*`)

// OneLine joins the lines of a pasted text with one space. Spaces at its ends
// stay, as they part it from what was typed; line breaks there go.
func OneLine(s string) string {
	return lineBreaks.ReplaceAllString(strings.Trim(s, "\r\n\t"), " ")
}

// FilterApplied reports whether an accepted "/" filter is narrowing the rows.
func (l *List) FilterApplied() bool { return l.Model.FilterState() == list.FilterApplied }

// matchNow applies the filter text as it stands. bubbles hands that back as a
// command, which would leave the rows a key behind, and lets the matches for an
// older text land last.
func (l *List) matchNow() {
	caret := l.Model.FilterInput.Position()
	l.Model.SetFilterText(l.Model.FilterValue())
	l.Model.SetFilterState(list.Filtering)
	l.Model.FilterInput.SetCursor(caret)
}

// SetName names the list's regions: "list:<name>" over all of it,
// "row:<name>:<n>" over the n-th row drawn and "scrollbar:<name>".
func (l *List) SetName(name string) { l.name = name }

// hasTitleBar reports whether a line above the rows is kept for the filter.
func (l *List) hasTitleBar() bool {
	return l.Model.ShowTitle() || l.Model.ShowFilter() && l.Model.FilteringEnabled()
}

// rows is the lines the rows have, and how many whole rows go in them.
func (l *List) rows() (lines, fit int) {
	lines = l.Model.Height()
	if l.hasTitleBar() {
		lines--
	}
	lines = max(lines, 0)
	gap := l.md.Spacing()
	return lines, max((lines+gap)/max(l.md.Height()+gap, 1), 1)
}

// scrollTo moves the view to start at row, as far as n rows allow, and leaves
// the selection where it is.
func (l *List) scrollTo(row, n, fit int) {
	l.offset = max(min(row, n-fit), 0)
	l.follow, l.seenIdx, l.seenFit = false, l.Model.Index(), fit
	l.wheeled = true
	l.held, _ = l.Selected()
}

// Wheel scrolls the view by rows. The selection stays where it is.
func (l *List) Wheel(rows int) {
	_, fit := l.rows()
	l.scrollTo(l.offset+rows, len(l.Model.VisibleItems()), fit)
}

// ScrollTo answers a press or a drag on row y of the scrollbar.
func (l *List) ScrollTo(y int) {
	lines, fit := l.rows()
	n := len(l.Model.VisibleItems())
	l.scrollTo(widget.ScrollAt(y, lines, lines+n-fit), n, fit)
}

// Pressed is what a press did.
type Pressed int

const (
	// PressNone is a press on no row of this list.
	PressNone Pressed = iota
	// PressMoved is a press that selected its row.
	PressMoved
	// PressAgain is a press on the selected row: the caller opens it.
	PressAgain
)

// Press selects the row that was drawn where h landed, wherever that item is
// now.
func (l *List) Press(h hit.Hit) Pressed {
	digits, ok := strings.CutPrefix(h.ID, "row:"+l.name+":")
	n, err := strconv.Atoi(digits)
	if !ok || err != nil || n < 0 || n >= len(l.drawn) {
		return PressNone
	}
	at := nearest(l.Model.VisibleItems(), l.drawn[n], l.drawnAt+n)
	if at < 0 || l.drawn[n].Heading { // a heading is not a choice
		return PressNone
	}
	if l.blankFilter() {
		// It draws no selection, so the press closes it, and only selects.
		l.ResetFilter()
		l.SelectIndex(at)
		return PressMoved
	}
	switch {
	case at != l.Model.Index():
		l.SelectIndex(at)
		return PressMoved
	case l.SettingFilter():
		return PressMoved // enter would accept the filter, not open the row
	}
	return PressAgain
}

func sameItem(a, b Item) bool {
	if a.ID != "" || b.ID != "" {
		return a.ID == b.ID
	}
	return a.TitleText == b.TitleText && a.DescText == b.DescText && a.Filter == b.Filter && slices.Equal(a.Cells, b.Cells)
}

// nearest is where it is among rows, or -1. Of rows that look alike, the one
// closest to was.
func nearest(rows []list.Item, it Item, was int) int {
	at := -1
	for i, row := range rows {
		if r, ok := row.(Item); ok && sameItem(r, it) && (at < 0 || max(i-was, was-i) < max(at-was, was-at)) {
			at = i
		}
	}
	return at
}

// keepPlace moves a view over new rows so that it shows what it did over old,
// going by the first of those rows that is still there.
func (l *List) keepPlace(old []list.Item) {
	_, fit := l.rows()
	rows := l.Model.VisibleItems()
	for k := range fit {
		if l.offset+k >= len(old) {
			return
		}
		if it, ok := old[l.offset+k].(Item); ok {
			if at := nearest(rows, it, l.offset+k); at >= 0 {
				l.offset = at
				return
			}
		}
	}
}

// Counts is how many rows the filter leaves, and how many there are.
func (l *List) Counts() (shown, total int) {
	return len(l.Model.VisibleItems()), len(l.Model.Items())
}

// IndexAt maps a 0-based visible row (from the top of the rendered list) to the
// item index among the visible ones, or -1 where no item is drawn.
func (l *List) IndexAt(row int) int {
	if l.hasTitleBar() {
		row--
	}
	if l.table() {
		row--
	}
	if row < 0 {
		return -1
	}
	_, fit := l.rows()
	k := row / max(l.md.Height()+l.md.Spacing(), 1)
	if k >= fit || l.offset+k >= len(l.Model.VisibleItems()) {
		return -1
	}
	return l.offset + k
}

// SelectIndex highlights the item at the given absolute index and shows it,
// even where it was the selection already.
func (l *List) SelectIndex(i int) {
	l.follow = true
	before := l.Model.Index()
	l.Model.Select(i)
	l.noteMove(before)
}

// SelectID highlights an item by ID within the currently visible (filtered)
// rows. It returns false when the filter excludes the item. Selecting what was
// selected, as after a reload, leaves a view that was wheeled away where it is.
func (l *List) SelectID(id string) bool {
	for i, row := range l.Model.VisibleItems() {
		if item, ok := row.(Item); ok && item.ID == id {
			if l.wheeled && !sameItem(item, l.held) {
				l.follow = true
			}
			before := l.Model.Index()
			l.Model.Select(i)
			l.noteMove(before)
			return true
		}
	}
	return false
}

// titleBar is the line bubbles keeps over the rows: the filter's input while it
// is typed, else the title that names an applied one.
func (l *List) titleBar() string {
	m := &l.Model
	v := ""
	switch {
	case m.ShowFilter() && m.FilterState() == list.Filtering:
		v = m.FilterInput.View()
	case m.ShowTitle():
		v = ansi.Truncate(m.Styles.Title.Render(m.Title), m.Width(), "…")
	}
	if v == "" {
		return ""
	}
	return m.Styles.TitleBar.Render(v)
}

// View renders the list.
func (l *List) View() string {
	width := l.Model.Width()
	items := l.Model.VisibleItems()
	lines, fit := l.rows()
	i := l.Model.Index()
	if l.follow || fit != l.seenFit || !l.wheeled && i != l.seenIdx {
		top := i
		for top > 0 && top <= len(items) && heading(items[top-1]) {
			top--
		}
		l.offset = max(min(l.offset, top), i-fit+1)
		l.follow, l.wheeled = false, false
	}
	l.seenIdx, l.seenFit = i, fit
	l.offset = max(min(l.offset, len(items)-fit), 0)

	// A blank column stands between the rows and the scrollbar.
	rowWidth := width
	var bar []string
	if len(items) > fit && lines > 0 {
		rowWidth = max(width-2, 0)
		bar = strings.Split(widget.Scrollbar(lines, lines+len(items)-fit, l.offset), "\n")
	}

	// Every line goes in already as wide as its place.
	out := make([]string, 0, lines+2)
	if l.hasTitleBar() {
		out = append(out, sized(l.titleBar(), width))
	}
	if l.table() {
		room := rowWidth - gutter
		if fits(l.cols, room-rowPad) {
			room -= rowPad
		}
		l.layout = place(l.cols, room)
		out = append(out, sized(l.header(), width))
	}
	body := len(out)

	// The delegate cuts its rows to the model's width.
	m := l.Model
	if rowWidth != width {
		m.SetWidth(rowWidth)
	}
	blank := strings.Repeat(" ", max(rowWidth, 0))
	l.drawn, l.drawnAt = l.drawn[:0], l.offset
	var buf bytes.Buffer
	for n := 0; n < fit && l.offset+n < len(items); n++ {
		if n > 0 {
			for range l.md.Spacing() {
				out = append(out, blank)
			}
		}
		buf.Reset()
		l.md.Render(&buf, m, l.offset+n, items[l.offset+n])
		rows := strings.Split(buf.String(), "\n")
		for i := range rows {
			rows[i] = sized(rows[i], rowWidth)
		}
		if it, ok := items[l.offset+n].(Item); ok {
			l.drawn = append(l.drawn, it)
		}
		// A heading is no choice, so it takes no press and never lights.
		if l.name != "" && !heading(items[l.offset+n]) {
			rows = strings.Split(hit.Mark("row:"+l.name+":"+strconv.Itoa(n), strings.Join(rows, "\n")), "\n")
		}
		out = append(out, rows...)
	}
	// bubbles leaves the body blank while a filter is typed over no items.
	if len(items) == 0 && (l.Model.FilterState() != list.Filtering || len(l.Model.Items()) > 0) {
		if term := l.Model.FilterValue(); term != "" && len(l.Model.Items()) > 0 {
			for _, line := range noMatch(term, width) {
				out = append(out, sized(line, width))
			}
		} else {
			out = append(out, sized(l.Model.Styles.NoItems.Render("No items."), width))
		}
	}
	for len(out) < body+lines {
		out = append(out, blank)
	}
	out = out[:min(body+lines, len(out))]
	gap := strings.Repeat(" ", max(width-1-rowWidth, 0))
	for i := range bar {
		cell := bar[i]
		if l.name != "" {
			cell = hit.Area("scrollbar:"+l.name, cell)
		}
		out[body+i] += gap + cell
	}
	v := strings.Join(out, "\n")
	if l.name != "" {
		v = hit.Area("list:"+l.name, v)
	}
	return v
}

// noMatch says that the filter matches nothing and how to get the rows back, in
// the column the rows' text starts in.
func noMatch(term string, width int) []string {
	const lead, tail = `Nothing matches "`, `". esc clears the filter.`
	// The term gives way first, so that the key stays on the line.
	room := max(width-gutter-len(lead)-len(tail), 8)
	text := ansi.Wrap(lead+style.CutMiddle(term, room)+tail, max(width-gutter, 1), "")
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.Repeat(" ", gutter) + style.Faint.Render(lines[i])
	}
	return lines
}

func heading(row list.Item) bool {
	it, ok := row.(Item)
	return ok && it.Heading
}

// sized cuts or pads one line to width cells.
func sized(line string, width int) string {
	switch w := lipgloss.Width(line); {
	case w > width:
		return ansi.Truncate(line, width, "")
	case w < width:
		return line + strings.Repeat(" ", width-w)
	}
	return line
}

// halfPage is how far msg moves the selection: half the rows shown for ctrl+d
// and ctrl+u, which bubbles has no binding for. In a filter being typed they are
// the field's.
func (l *List) halfPage(msg tea.Msg) int {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || l.SettingFilter() {
		return 0
	}
	_, fit := l.rows()
	half := max(fit/2, 1)
	switch k.String() {
	case "ctrl+d":
		return half
	case "ctrl+u":
		return -half
	}
	return 0
}

// Update forwards a message to the underlying list model.
func (l *List) Update(msg tea.Msg) tea.Cmd {
	// The matches bubbles makes in the background may be for an older text;
	// matchNow has made those of this one.
	if _, ok := msg.(list.FilterMatchesMsg); ok {
		return nil
	}
	var cmd tea.Cmd
	// A filter is one line, whatever was copied.
	if p, ok := msg.(tea.PasteMsg); ok && l.Model.SettingFilter() {
		msg = tea.PasteMsg{Content: OneLine(p.Content)}
	}
	before, text := l.Model.Index(), l.Model.FilterValue()
	if k, ok := msg.(tea.KeyPressMsg); ok {
		l.follow = true // even a key that cannot move it shows the selection
		// bubbles ignores enter here: there is nothing to accept.
		if k.String() == "enter" && l.blankFilter() {
			l.ResetFilter()
			return nil
		}
		// bubbles would drop a find with no hit on the keys that move to a
		// row. Enter still leaves it: it is how a click elsewhere does.
		if l.NoHit() && k.String() != "enter" && key.Matches(k, l.Model.KeyMap.AcceptWhileFiltering) {
			return nil
		}
	}
	if by := l.halfPage(msg); by != 0 {
		l.Model.Select(max(min(before+by, len(l.Model.VisibleItems())-1), 0))
	} else {
		l.Model, cmd = l.Model.Update(msg)
		if l.SettingFilter() && l.Model.FilterValue() != text {
			l.matchNow()
		}
	}
	l.noteMove(before)
	// This is where the filter is applied and cleared, so it is where the title
	// bar has to be recomputed — driving it from SetItems alone left the title a
	// reload behind the state it describes, in both directions.
	l.nameFilter()
	return cmd
}
