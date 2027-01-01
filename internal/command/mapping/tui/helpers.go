package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// Glyph prefixes text with an icon and a space, or leaves it alone when the
// icon rung has none: under icons = off a decorative icon is empty, and a bare
// leading space would read as an indent.
func Glyph(ic, text string) string {
	if ic == "" {
		return text
	}
	return ic + " " + text
}

// ProblemMark is the one place a severity becomes a character. A model warning
// is not a failure — the mapping saves — but it is not a clean bill either.
func ProblemMark(p mapping.Problem) string {
	if p.Warning {
		return "!"
	}
	return icons.I().Cross
}

// emptyState renders "nothing here yet", what goes there, and the one key
// that fixes it, with the key picked out so it reads as an instruction rather
// than prose and takes a press as the key does.
func emptyState(width, height int, what, purpose, key, action string) string {
	muted := style.Subtitle
	wrap := muted.Width(max(width, 1))
	head := wrap.Render(what) + "\n\n"
	press := muted.Render("Press") + style.Keycap(key) + muted.Render("to "+action+".")
	if lipgloss.Width(press) > width {
		press = lipgloss.NewStyle().Width(max(width, 1)).Render(press)
	} else {
		// The mark has the heading's name, so that the press takes the pane
		// the keys first, wherever they were.
		press = hit.Mark(titleRegion+key, press)
	}
	// A short pane does without the purpose, never without the key.
	if purpose != "" {
		if full := head + wrap.Render(purpose) + "\n\n" + press; lipgloss.Height(full) <= height {
			return full
		}
	}
	return head + press
}

// listOrEmpty renders l, or its empty state when it has no items. A read-only
// session refuses the key that would fix the emptiness, so it gets no hint.
func listOrEmpty(l *uilist.List, width, height int, readOnly bool, what, purpose, key, action string) string {
	if len(l.Model.Items()) == 0 {
		if readOnly {
			return style.Subtitle.Width(max(width, 1)).Render(what)
		}
		return emptyState(width, height, what, purpose, key, action)
	}
	return l.View()
}

// listKeys is a list's footer for the state its filter is in. While the filter
// is typed, o, d, ? and esc are its own, so only enter and esc are offered;
// once applied, the first esc clears it rather than leaving the list.
func listKeys(l *uilist.List, keys []string) []string {
	if l.SettingFilter() {
		if l.Model.FilterValue() == "" || l.NoHit() {
			return []string{"esc clear filter"}
		}
		return []string{"↵ accept filter", "esc clear filter"}
	}
	if l.FilterApplied() {
		keys = slices.Clone(keys)
		for i, k := range keys {
			if strings.HasPrefix(k, "esc ") {
				keys[i] = "esc clear filter"
			}
		}
	}
	return keys
}

// tableFrom is the narrowest list that stands as a table. In a narrower one a
// row is a title over its description.
const tableFrom = 58

// fillTable gives l its rows, and columns at least as wide as what they hold,
// as far as widest cells each.
func fillTable(l *uilist.List, cols []uilist.Column, items []uilist.Item, widest int) {
	for i := range cols {
		cols[i].Min = max(cols[i].Min, lipgloss.Width(cols[i].Title))
		for _, it := range items {
			cols[i].Min = max(cols[i].Min, min(lipgloss.Width(it.Cells[i]), widest))
		}
	}
	l.SetColumns(cols)
	l.SetItems(items)
}

// sizeTable fits l to a pane.
func sizeTable(l *uilist.List, width, height int) {
	l.SetTwoLine(width < tableFrom)
	l.SetSize(width, height)
}

// paintMark gives a row's mark the colour of what it says.
func paintMark(mark string) string {
	switch mark {
	case icons.I().Check:
		return viz.Fg(style.Green, mark)
	case "!":
		return viz.Fg(style.Amber, mark)
	case icons.I().Cross:
		return viz.Fg(style.Red, mark)
	}
	return viz.Fg(style.Faintc, mark)
}

// rowCount is how many rows l has, "1 of 7" while a filter hides some, "" for
// none.
func rowCount(l *uilist.List) string {
	shown, total := l.Counts()
	switch {
	case total == 0:
		return ""
	case shown < total:
		return fmt.Sprintf("%d of %d", shown, total)
	}
	return strconv.Itoa(total)
}

// clearAppliedFilter is the first esc on a list with an applied filter: it
// clears the filter and reports that it did, so the list stays open.
func clearAppliedFilter(l *uilist.List) bool {
	if !l.FilterApplied() {
		return false
	}
	l.ResetFilter()
	return true
}

// newLineKeys adds the alt+↵ hint ahead of the closing hint, only while the
// focused field is multi-line: on a single-line field alt+↵ does nothing.
func newLineKeys(f *field.Form, keys []string) []string {
	if !f.FocusedMultiLine() {
		return keys
	}
	out := slices.Clone(keys)
	return slices.Insert(out, len(out)-1, "alt+↵ new line")
}
