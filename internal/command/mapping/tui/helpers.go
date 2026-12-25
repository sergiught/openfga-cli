package tui

import (
	"slices"
	"strings"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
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

// emptyState renders "nothing here yet" plus the one key that fixes it, with
// the key picked out so it reads as an instruction rather than prose.
func emptyState(what, key, action string) string {
	muted := style.Subtitle
	return muted.Render(what) + "\n\n" +
		muted.Render("Press") + style.Keycap(key) + muted.Render("to "+action+".")
}

// listOrEmpty renders l, or its empty state when it has no items. A read-only
// session refuses the key that would fix the emptiness, so it gets no hint.
func listOrEmpty(l *uilist.List, readOnly bool, what, key, action string) string {
	if len(l.Model.Items()) == 0 {
		if readOnly {
			return style.Subtitle.Render(what)
		}
		return emptyState(what, key, action)
	}
	return l.View()
}

// listKeys is a list's footer for the state its filter is in. While the filter
// is typed, o, d, ? and esc are its own, so only enter and esc are offered;
// once applied, the first esc clears it rather than leaving the list.
func listKeys(l *uilist.List, keys []string) []string {
	if l.SettingFilter() {
		if l.Model.FilterValue() == "" {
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
