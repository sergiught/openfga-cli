package playground

// An action is one thing a key does. A section lists its own, and the status
// row, the title's buttons, the palette and ? are all drawn from that list.

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// actionOn is what an action acts on.
type actionOn int

const (
	onSection  actionOn = iota
	onSelected          // the highlighted row: there must be one
	onTyping            // part of the typing itself, so it does not end it
)

// actionPlace is where an action has a button. Those worth a key at hand are in
// the status row too.
type actionPlace int

const (
	inStatus actionPlace = iota
	inTitle
	inPanel
)

type action struct {
	key   string // "d", "ctrl+s"; sent when pressed. "" for a way to move
	label string // in the status row and on the button; "" leaves the row
	name  string // the palette row
	words string // more to find the palette row by

	shown string    // the key as the status row writes it, when not key
	title string    // the button's text, when not the label's
	help  [2]string // the row of ?: keys and words

	on actionOn
	at actionPlace

	main, danger bool
	panelKey     bool // its key does nothing while the sidebar has the keys
	asks         bool // its key asks before anything changes
	quiet        bool // not in the status row: ? and the palette have it

	when     func(Model) bool                 // nil: always
	anywhere func(Model) bool                 // offered in the palette of other sections too
	run      func(Model) (tea.Model, tea.Cmd) // nil: send key
}

// hasRow is whether the section has a highlighted row to act on.
func (m Model) hasRow() bool {
	switch m.section {
	case secTestResults:
		_, _, ok := m.wbSelectedFile()
		return ok
	case secAPILogs:
		return len(m.apiLogEntries()) > 0
	}
	if lst := m.activeList(); lst != nil {
		_, ok := lst.Selected()
		return ok
	}
	return false
}

func (m Model) applies(a action) bool {
	return (a.on != onSelected || m.hasRow()) && (a.when == nil || a.when(m))
}

// The lists never change, so each is built once, on first use.
var actionLists [secAPILogs + 1]struct {
	once sync.Once
	list []action
}

// actionsOf are every action of a section.
func actionsOf(s section) []action {
	l := &actionLists[s]
	l.once.Do(func() { l.list = uiOf(s).actions() })
	return l.list
}

// actions are the current section's that apply now.
func (m Model) actions() []action {
	var out []action
	for _, a := range actionsOf(m.section) {
		if m.applies(a) {
			out = append(out, a)
		}
	}
	return out
}

// actionsAt are the current section's buttons of one place that apply now: the
// main one first, the deleting ones last, so that a narrow window drops those.
func (m Model) actionsAt(p actionPlace) []action {
	var out []action
	for _, a := range m.actions() {
		if a.at == p && a.key != "" {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, byUse)
	return out
}

// byUse orders actions: the main one first, the deleting ones last.
func byUse(a, b action) int { return a.place() - b.place() }

func (a action) place() int {
	switch {
	case a.main:
		return 0
	case a.danger:
		return 100
	}
	return 1
}

// button draws a as something to press.
func (a action) button() widget.Button {
	text := a.title
	if text == "" {
		r, n := utf8.DecodeRuneInString(a.label)
		text = string(unicode.ToUpper(r)) + a.label[n:]
	}
	b := widget.Button{Label: text, Key: a.key, Main: a.main, Danger: a.danger}
	switch {
	// "key:enter" is also the sidebar's way into the section.
	case a.run != nil || a.at == inPanel && a.key == "enter":
		b.ID = "do:action:" + a.name
	case a.on == onTyping:
		b.ID = "type:" + a.key
	}
	return b
}

// titleButtons are the buttons of the heading.
func (m Model) titleButtons() []widget.Button {
	var out []widget.Button
	// Before the others: a narrow row drops the last ones.
	if chip, ok := m.filterChip(); ok {
		out = append(out, chip)
	}
	for _, a := range m.actionsAt(inTitle) {
		b := a.button()
		if a.key == "esc" && (m.escLeavesPanel() || m.escStaysInEditor()) {
			// The press runs the action itself, so it still does what the
			// button says.
			b.Key = ""
		}
		out = append(out, b)
	}
	return out
}

// escLeavesPanel is whether esc goes from the panel back to the list, before it
// does anything of the section's own.
func (m Model) escLeavesPanel() bool {
	return m.section == secModel && !m.editorOpen &&
		(m.focus != shell.FocusSidebar && m.detailShown() || m.panelFocused())
}

// escStaysInEditor is whether esc only leaves a mode of the DSL editor or its
// open line.
func (m Model) escStaysInEditor() bool {
	return inEditor(m) && m.editor.Mode() != vimedit.Normal
}

// runAction does what a's key does in this section.
func (m Model) runAction(a action) (tea.Model, tea.Cmd) {
	switch {
	case a.run != nil:
		return a.run(m)
	case a.on == onTyping: // the typing takes it, so it stays open
		return m.Update(keyMsg(a.key))
	}
	var entered tea.Cmd
	if m.focus == shell.FocusSidebar {
		m.focus = shell.FocusPanel
		nm, cmd := m.onEnterSection()
		m, entered = nm.(Model), cmd
	}
	nm, cmd := m.pressAction(a.key)
	return nm, tea.Batch(entered, cmd)
}

func (a action) hint() string {
	key := a.shown
	switch {
	case key != "":
	case a.key == "enter":
		key = "↵"
	default:
		key = a.key
	}
	return key + " " + a.label
}

// actionHints are the status row's hints for the current section's actions, as
// far as they can be used from where the keys are.
func (m Model) actionHints() []string {
	sidebar := m.focus == shell.FocusSidebar
	detail := !sidebar && m.detailShown()
	var out []string
	opens := false
	for _, a := range m.actions() {
		if a.label == "" || a.quiet {
			continue
		}
		if a.key == "esc" && m.escLeavesPanel() {
			continue
		}
		// The detail alone has no list to filter, reload or redraw.
		if detail && m.section != secAPILogs && !a.main && a.at != inPanel {
			continue
		}
		hint := a.hint()
		if sidebar {
			if !m.sidebarActs(a) {
				continue
			}
			// Enter from the sidebar goes into the panel; only Tuple Queries
			// starts editing there.
			if a.key == "enter" {
				opens = true
				if m.section != secQuery {
					hint = "↵ open"
				}
			}
		}
		out = append(out, hint)
	}
	switch {
	case detail && m.section == secAPILogs:
		out = append([]string{"↑↓ entry"}, out...)
	case detail:
		out = append([]string{"↑↓ move"}, out...)
	case sidebar:
		if !opens {
			out = append([]string{"↵ open"}, out...)
		}
		// Copy stays last, so that it never pushes another one out.
		at := len(out)
		if at > 0 && strings.HasPrefix(out[at-1], "y ") {
			at--
		}
		out = slices.Insert(out, at, "ctrl+k palette")
	}
	return append(m.panelHints(), out...)
}

func hasStore(m Model) bool { return m.storeID != "" }

// detailTab opens the detail that a narrow window keeps behind the list.
var detailTab = action{
	key: "tab", label: "details", name: "Show the details full width", panelKey: true, when: Model.narrowList,
	help: [2]string{"tab", "show the details full width (narrow windows); esc returns"},
}

// detailRow is what enter does on a row whose only use for it is its details.
func detailRow() []action {
	return []action{
		{key: "enter", label: "open details", name: "Open the details", words: "panel show", on: onSelected, when: func(m Model) bool { return !m.panelShown() && !m.detailShown() }, help: [2]string{"↵", "open or close the details"}},
		{key: "enter", label: "close details", name: "Close the details", words: "panel hide", help: [2]string{"↵", "open or close the details"}, on: onSelected, when: func(m Model) bool { return m.panelShown() && !m.detailShown() }},
		{help: [2]string{"tab", "to the details and back"}, when: hasBothSides},
	}
}

// hasBothSides is whether tab goes between a list and its details.
func hasBothSides(m Model) bool { return m.hasDetail() && (m.splitNarrow() || m.panelShown()) }

// hasRows is whether the list shows a row to move to.
func hasRows(m Model) bool {
	lst := m.activeList()
	return lst != nil && len(lst.Model.VisibleItems()) > 0
}

// listRows is a way to move about a list, named while it has rows.
func listRows(keys, words string) action {
	return action{help: [2]string{keys, words}, when: hasRows}
}

// hasItems is whether the list has rows to filter; an empty one takes no "/".
func hasItems(m Model) bool {
	lst := m.activeList()
	return lst != nil && len(lst.Model.Items()) > 0
}

// filterRows is the "/" of a section's list.
func filterRows(help string) action {
	return action{key: "/", label: "filter", name: "Filter the rows", words: "search find", help: [2]string{"/", help}, when: hasItems}
}

// moveRows is a way to move, which ? names and no key stands for.
func moveRows(keys, words string) action { return action{help: [2]string{keys, words}} }

// idle is whether the section has no load on its way, when "r" starts one.
func idle(s section) func(Model) bool {
	return func(m Model) bool { return !m.sectionLoading(s) }
}

// wide is whether "v" can put the detail of Profiles and Stores away: a narrow
// window keeps it behind the list already.
func wide(m Model) bool { return !m.splitNarrow() && m.hasDetail() }

// compactToggle is the two faces of "v" on a list with a detail.
func compactToggle(when func(Model) bool) []action {
	return []action{
		{
			key: "v", label: "hide details", quiet: true, name: "Hide the details", words: "compact narrow detail rows", help: [2]string{"v", "hide or show the details"},
			when: func(m Model) bool { return !m.compact && when(m) },
		},
		{
			key: "v", label: "show details", name: "Show the details", words: "compact narrow detail rows", help: [2]string{"v", "hide or show the details"},
			when: func(m Model) bool { return m.compact && when(m) },
		},
	}
}
