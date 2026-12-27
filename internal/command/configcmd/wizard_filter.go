package configcmd

// The filter over the wizard's store and model lists. It narrows what is already
// loaded, so it asks the server for nothing.

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// list is the store or model list on screen, or nil when there is none to filter.
func (m *wizardModel) list() *picker.Picker {
	switch {
	case m.step == stepStore && !m.storeManual && len(m.stores) > 0:
		return m.storePick
	case m.step == stepModel && !m.modelManual && !m.modelLoading && len(m.models) > 0:
		return m.modelPick
	}
	return nil
}

// setList puts p in place of the list on screen.
func (m *wizardModel) setList(p *picker.Picker) {
	if m.step == stepStore {
		m.storePick = p
	} else {
		m.modelPick = p
	}
}

// filtered reports whether the list on screen is being filtered.
func (m *wizardModel) filtered() bool { return (m.typing || m.query != "") && m.list() != nil }

// isAction reports whether a row does something rather than name a store or
// model. Those rows always stay.
func isAction(it picker.Item) bool { return it.Value == valManual || it.Value == valNone }

// matching is the items the query keeps, by name or ID, and how many of them
// are stores or models.
func (m *wizardModel) matching() (out []picker.Item, n int) {
	q := strings.ToLower(m.query)
	names := map[string]string{}
	if m.step == stepStore {
		for _, s := range m.stores {
			names[s.ID] = s.Name
		}
	}
	for _, it := range m.items {
		switch {
		case isAction(it):
			if q != "" {
				out = append(out, it)
				continue
			}
		case !strings.Contains(strings.ToLower(it.Value), q) && !strings.Contains(strings.ToLower(names[it.Value]), q):
			continue
		}
		out = append(out, it)
		if !isAction(it) {
			n++
		}
	}
	return out, n
}

// applyFilter rebuilds the list from the matches. The cursor keeps its item
// while that still matches, else it goes to the first match, else to the first
// action row. The row a no-match moved it from gets it back once it shows
// again, unless the user has moved since.
func (m *wizardModel) applyFilter() {
	cur := m.list().Selected().Value
	items, n := m.matching()
	// An action row is always listed, so it only counts as showing again once
	// the query is gone.
	find := func(v string, byHand bool) int {
		return slices.IndexFunc(items, func(it picker.Item) bool {
			return it.Value == v && (m.query == "" || byHand || !isAction(it))
		})
	}
	at := -1
	if m.held != nil {
		if at = find(*m.held, false); at >= 0 {
			m.held = nil
		}
	}
	if at < 0 {
		at = find(cur, m.byHand)
	}
	if at < 0 {
		if n == 0 && m.held == nil {
			m.held = &cur
		}
		at = slices.IndexFunc(items, func(it picker.Item) bool { return n == 0 || !isAction(it) })
	}
	name := "model"
	if m.step == stepStore {
		name = "store"
	}
	p := newList(name, items)
	p.SetCursor(at)
	m.setList(p)
}

// clearFilter shows the whole list again, the cursor where it was.
func (m *wizardModel) clearFilter() {
	on := m.filtered()
	m.typing, m.query = false, ""
	if on {
		m.applyFilter()
	}
	m.held, m.byHand = nil, false
}

// typeFilter adds typed or pasted text to the query. Control characters, such
// as a pasted line end, are dropped.
func (m *wizardModel) typeFilter(text string) {
	m.query += strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	m.applyFilter()
}

// listKey routes a key to the store or model list and its filter, reporting
// whether a row was picked.
func (m *wizardModel) listKey(p *picker.Picker, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.list() == nil {
		return m.pickerKey(p, k)
	}
	if (k.Text == "" || !m.typing) && p.Key(k.String()) {
		// A move by hand is the user's choice: nothing takes the cursor back.
		if m.filtered() {
			m.held, m.byHand = nil, true
		}
		return nil, false
	}
	if !m.typing {
		if k.String() == "/" {
			m.typing = true
			return nil, false
		}
		return m.pickerKey(p, k)
	}
	switch k.String() {
	case "enter":
		// With no match the cursor is on an action row nobody chose, so this
		// Enter only ends the typing.
		if _, n := m.matching(); n == 0 {
			m.typing = false
			return nil, false
		}
		return nil, true
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			m.applyFilter()
		}
	default:
		if k.Text != "" {
			m.typeFilter(k.Text)
		}
	}
	return nil, false
}

// filterLine is the query and how many it keeps, in at most cw cells. A long
// query shows its end, where the typing happens.
func (m *wizardModel) filterLine(cw int) string {
	_, n := m.matching()
	total := 0
	for _, it := range m.items {
		if !isAction(it) {
			total++
		}
	}
	count := fmt.Sprintf("  %d of %d stores", n, total)
	switch {
	case m.step == stepModel:
		count = fmt.Sprintf("  %d of %d models", n, total)
	case m.capped:
		// Without the noun, so the query keeps room on a narrow card.
		count = fmt.Sprintf("  %d of first %d", n, total)
	}
	caret := ""
	if m.typing {
		caret = "_"
	}
	query := style.SanitizeTerminal(m.query) + caret
	if room := max(cw-2-lipgloss.Width(count), 2); ansi.StringWidth(query) > room {
		query = ansi.TruncateLeft(query, ansi.StringWidth(query)-room+1, icons.ASCII("…"))
	}
	return ansi.Truncate(style.Value.Render("/ "+query)+
		lipgloss.NewStyle().Foreground(style.Faintc).Render(count), cw, "")
}

// scrollTo puts the row of the scrollbar that was pressed or dragged to at its
// place in the list.
func (m *wizardModel) scrollTo(y int) {
	p := m.shownList()
	r, ok := m.hits.Find("scrollbar:list")
	if p == nil || !ok {
		return
	}
	top, total := p.Scroll()
	p.Wheel(widget.ScrollAt(y, r.H, total) - top)
}

// scrolled draws the list in rows rows, with a scrollbar beside one that does
// not fit.
func scrolled(p *picker.Picker, cw, rows int) string {
	all, _ := p.Lines(cw)
	if rows > unbounded/2 { // the card is measured, which leaves the window where it is
		return strings.Join(all, "\n")
	}
	if len(all) <= rows {
		return p.ViewRows(cw, rows)
	}
	out := p.ViewRows(cw-2, rows)
	top, total := p.Scroll()
	return lipgloss.JoinHorizontal(lipgloss.Top, out, " ",
		hit.Mark("scrollbar:list", widget.Scrollbar(rows, total, top)))
}

// listView draws the list in at most rows rows. Filtered, it keeps the height
// of the whole list, so the card does not move under the typing.
func (m *wizardModel) listView(p *picker.Picker, cw, rows int) string {
	if !m.filtered() {
		return scrolled(p, cw, rows)
	}
	want := min(lipgloss.Height(picker.New(m.items).View(cw)), rows)
	var out string
	if _, n := m.matching(); n == 0 {
		note := lipgloss.NewStyle().Foreground(style.Faintc).Render("  no match")
		// Only the first stores were loaded, so the one wanted may well exist.
		if m.step == stepStore && m.capped {
			note = lipgloss.NewStyle().Foreground(style.Muted).PaddingLeft(2).Width(cw).Render(
				fmt.Sprintf("Not in the first %d stores. Enter its ID instead.", storeProbeCap))
		}
		out = note + "\n" + scrolled(p, cw, max(rows-lipgloss.Height(note), 1))
	} else {
		out = scrolled(p, cw, rows)
	}
	return out + strings.Repeat("\n", max(want-lipgloss.Height(out), 0))
}
