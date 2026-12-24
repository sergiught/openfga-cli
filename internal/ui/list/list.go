// Package list wraps bubbles/list with a task-pilot-style delegate: a thick
// left-border selection accent, title+description rows, and built-in filtering.
// Styling is driven by the active theme and can be refreshed via Restyle.
package list

import (
	"bytes"
	"image/color"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/paginator"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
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

func (d *motionDelegate) Height() int  { return d.l.delegate.Height() }
func (d *motionDelegate) Spacing() int { return d.l.delegate.Spacing() }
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
	_, _ = io.WriteString(w, style.TintRows(buf.String(), m.Width(), style.SelectionTint(!d.l.unfocused)))
}

func (d *motionDelegate) render(w io.Writer, m list.Model, index int, item list.Item) {
	l := d.l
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
	// The title bar line is already reserved whenever filtering is enabled (the
	// "/" filter input is drawn there). Turn the title on so that reserved line
	// names an applied filter, at no extra height. HideTitleBar gives it up.
	model.SetShowTitle(true)
	model.Styles.TitleBar = lipgloss.NewStyle().Padding(0, 0, 0, 2)
	model.Styles.Title = style.Faint
	model.FilterInput.Prompt = "filter: "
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
		l.delegate.SetSpacing(0)
	} else {
		l.delegate.ShowDescription = true
		l.delegate.SetSpacing(1)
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
			Border(lipgloss.ThickBorder(), false, false, false, true).
			BorderForeground(accent).
			Foreground(style.Muted).
			Padding(0, 0, 0, 1).MaxWidth(width),
		DimmedTitle: lipgloss.NewStyle().Foreground(style.Muted).Padding(0, 0, 0, 2),
		DimmedDesc:  lipgloss.NewStyle().Foreground(style.Faintc).Padding(0, 0, 0, 2),
		FilterMatch: lipgloss.NewStyle().Underline(true).Foreground(style.Keyword),
	}
	l.Model.Styles.Title = style.Faint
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
		Border(lipgloss.ThickBorder(), false, false, false, true).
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
		ranks := matchWords(term, targets)
		for i, r := range ranks {
			ranks[i].MatchedIndexes = titleMatches(items[r.Index].TitleText, targets[r.Index], r.MatchedIndexes)
		}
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
	// SetItems paginates from the rows it is replacing, not the ones it just set:
	// with a filter applied the matches do not exist yet, and either way the row
	// budget and the page count are computed from each other — the first pass
	// sizes the rows while the pager still reads the old count, and only then sets
	// the new one. A multi-page pager is a line taller than a single-page one in
	// compact view, so a stale count leaves the list a line too tall, which pushes
	// the app's footer off screen. Two passes reach the fixed point; SetSize is
	// the exported way to reach the same repagination SetFilterText does.
	l.Model.SetSize(l.Model.Width(), l.Model.Height())
	l.Model.SetSize(l.Model.Width(), l.Model.Height())
	// A reload can leave fewer rows than the cursor was sitting on. bubbles
	// rebuilds the paginator but not the cursor within the page, so on a partly
	// filled last page the cursor can end up past the last visible row and the
	// pane renders with nothing highlighted until an arrow key nudges it. This
	// is not filter-specific; an unfiltered list shrinks the same way.
	if n := len(l.Model.VisibleItems()); n > 0 && l.Model.Index() >= n {
		l.Model.Select(n - 1)
	}
	l.nameFilter()
}

// ResetFilter clears an applied "/" filter and puts the title bar back to its
// rest. Callers must not reach through to Model.ResetFilter, which leaves
// the title naming a filter that is no longer applied.
func (l *List) ResetFilter() {
	l.Model.ResetFilter()
	l.nameFilter()
}

// SetFilterPlaceholder sets the example text shown inside the "/" filter input
// before the user types anything, hinting at what can be matched.
func (l *List) SetFilterPlaceholder(ph string) {
	l.Model.FilterInput.Placeholder = ph
}

// SetFilterPrompt overrides the "filter: " label shown at the head of the "/"
// input.
func (l *List) SetFilterPrompt(p string) {
	l.Model.FilterInput.Prompt = p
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
		return ansi.Truncate(style.Faint.Render(in.Prompt)+in.Value(), w, "…")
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
	l.Model.SetWidth(width)
	l.Model.SetHeight(height)
	// The title is truncated against the pane, so a narrower pane needs it
	// recomputed — otherwise a title sized for the old width overflows, wraps,
	// and costs the app the row its footer sits on until some message happens to
	// reach this list again.
	l.nameFilter()
	l.Restyle()
}

// SetCompact toggles single-line rows (title only, no inter-row spacing) and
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

// FilterApplied reports whether an accepted "/" filter is narrowing the rows.
func (l *List) FilterApplied() bool { return l.Model.FilterState() == list.FilterApplied }

// ResyncFilter recomputes the filtered matches synchronously. bubbles hands the
// re-run back as a command for a running program to execute; a caller driving
// the list without a bubbletea runtime never runs it, so the visible items would
// lag a keystroke behind. Safe to reapply inline for the same reason SetItems
// does it: pure matching over items already set.
func (l *List) ResyncFilter() {
	if !l.SettingFilter() {
		return
	}
	caret := l.Model.FilterInput.Position()
	l.Model.SetFilterText(l.Model.FilterValue())
	l.Model.SetFilterState(list.Filtering)
	l.Model.FilterInput.SetCursor(caret)
	l.nameFilter()
}

// IndexAt maps a 0-based visible row (from the top of the rendered list) to the
// absolute item index, or -1 if the row is past the last visible item. It
// accounts for the delegate's item height + spacing and the current page.
func (l *List) IndexAt(row int) int {
	// The title/filter bar is rendered above the item viewport unless it is
	// hidden. Mouse rows are relative to the whole list, so remove that row
	// before mapping into the delegate's compact or regular item stride.
	if l.Model.ShowTitle() {
		row--
	}
	if row < 0 {
		return -1
	}
	stride := l.delegate.Height() + l.delegate.Spacing()
	if stride < 1 {
		stride = 1
	}
	itemInPage := row / stride
	p := l.Model.Paginator
	if p.PerPage > 0 && itemInPage >= p.PerPage {
		return -1
	}
	abs := p.Page*p.PerPage + itemInPage
	// Bound against the visible rows, not the full item set: the index returned
	// here is fed to SelectIndex, which (like SelectID) addresses filtered
	// items. Measuring against every item let a click on blank space below a
	// filtered list select a row that is not rendered, leaving the pane with
	// nothing highlighted until an arrow key nudged it back.
	if abs < 0 || abs >= len(l.Model.VisibleItems()) {
		return -1
	}
	return abs
}

// SelectIndex highlights the item at the given absolute index.
func (l *List) SelectIndex(i int) {
	before := l.Model.Index()
	l.Model.Select(i)
	l.noteMove(before)
}

// SelectID highlights an item by ID within the currently visible (filtered)
// rows. It returns false when the filter excludes the item.
func (l *List) SelectID(id string) bool {
	for i, row := range l.Model.VisibleItems() {
		if item, ok := row.(Item); ok && item.ID == id {
			before := l.Model.Index()
			l.Model.Select(i)
			l.noteMove(before)
			return true
		}
	}
	return false
}

// View renders the list.
func (l *List) View() string {
	// The page dots are a glyph: number the pages instead when glyphs are off.
	if icons.Current() == icons.ModeOff {
		l.Model.Paginator.Type = paginator.Arabic
	} else {
		l.Model.Paginator.Type = paginator.Dots
	}
	v := l.Model.View()
	// bubbles leaves the body blank while a filter is being typed and matches
	// nothing; say so, as it does once the filter is applied.
	if l.Model.FilterState() == list.Filtering && len(l.Model.VisibleItems()) == 0 && len(l.Model.Items()) > 0 {
		rows := strings.Split(v, "\n")
		first := 0
		if l.Model.ShowTitle() {
			first = 1
		}
		for i := first; i < len(rows); i++ {
			if strings.TrimSpace(ansi.Strip(rows[i])) == "" {
				rows[i] = l.Model.Styles.NoItems.Render("No items.")
				break
			}
		}
		v = strings.Join(rows, "\n")
	}
	return v
}

// Update forwards a message to the underlying list model.
func (l *List) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	before := l.Model.Index()
	l.Model, cmd = l.Model.Update(msg)
	l.noteMove(before)
	// This is where the filter is applied and cleared, so it is where the title
	// bar has to be recomputed — driving it from SetItems alone left the title a
	// reload behind the state it describes, in both directions.
	l.nameFilter()
	return cmd
}
