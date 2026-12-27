package playground

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func storesUI() sectionUI {
	return sectionUI{noun: "store", actions: storeActions, body: storesBody, panel: storesPanel, keys: storesKeys}
}

func storeActions() []action {
	return append([]action{
		detailTab,
		listRows("↑↓", "move"),
		{key: "enter", label: "open", name: "Open the store", words: "use select", help: [2]string{"↵", "open store"}, on: onSelected, at: inPanel, main: true, when: func(m Model) bool { return !onStoreInUse(m) }},
		// The store in use is open already: what enter does there is show its model.
		{key: "enter", label: "see model", name: "See the store's model", words: "open use", help: [2]string{"↵", "see the store's model"}, on: onSelected, at: inPanel, main: true, when: onStoreInUse},
		{key: "a", label: "add", name: "Create store", words: "new add", help: [2]string{"a / n", "add"}, at: inTitle, main: true, anywhere: func(Model) bool { return true }},
		filterRows("filter"),
		{key: "r", label: "reload", quiet: true, name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: idle(secStores)},
		{key: "y", label: "copy", quiet: true, title: "Copy ID", name: "Copy the store ID", words: "clipboard yank", help: [2]string{"y", "copy the store ID"}, on: onSelected, at: inPanel},
		{key: "d", label: "delete", name: "Delete the store", words: "remove", help: [2]string{"d", "delete"}, on: onSelected, at: inPanel, danger: true},
	}, compactToggle(wide)...)
}

// onStoreInUse is whether the highlighted store is the one in use.
func onStoreInUse(m Model) bool {
	it, ok := m.storesList.Selected()
	return ok && it.ID == m.storeID
}

// setStoreColumns sizes the table to the names.
func (m *Model) setStoreColumns(items []uilist.Item) {
	nameW := len("Name")
	for _, it := range items {
		nameW = max(nameW, lipgloss.Width(it.Cells[1]))
	}
	m.storesList.SetColumns(capName([]uilist.Column{
		{Min: 1, Tint: style.Green},
		{Title: "Name", Min: nameW, Weight: 1},
		{Title: "ID", Min: 11, Tint: style.Muted},
		{Title: "Created", Min: 8, Drop: 1, Tint: style.Faintc},
	}, 1, m.storesList.Model.Width()))
}

// storeCells are a row's cells: the open store's mark, name, ID and how long ago
// it was made.
func (m Model) storeCells(s openfga.Store) []string {
	created := ""
	if !s.CreatedAt.IsZero() {
		created = ago(m.clock.Now(), s.CreatedAt)
	}
	return []string{activeMark(s.ID == m.storeID), safeText(s.Name), midElide(safeText(s.ID)), created}
}

func storesBody(m Model, w, _ int) (body string) {
	if len(m.stores) == 0 {
		switch {
		case m.waiting(secStores):
			body = m.sectionLoadingLine("loading stores…", w)
		case m.loadErr[secStores] != nil:
			body, _ = m.loadFailed(secStores, "stores")
		case m.connLost:
			// The server is unreachable — don't invite a create that will
			// just fail; point at retry (r) instead.
			body = m.unreachedBody(secStores, "stores")
		default:
			body = m.emptyState(icons.I().Store, "No stores yet", "[a] create a store")
		}
	} else {
		body = m.storesList.View()
	}
	// Under a list, so that no row moves from where a click looks for it; over
	// an empty one, whose text may fill the pane.
	switch gone := m.goneNote(w); {
	case gone == "":
	case len(m.stores) == 0:
		body = gone + "\n\n" + body
	default:
		body += "\n" + gone
	}
	return body
}

// goneNote says in Stores why no store is open, for as long as that is because
// the last one is gone.
func (m Model) goneNote(w int) string {
	if !m.storeGone || m.storeID != "" {
		return ""
	}
	return style.Failure.Render(ansi.Wordwrap(storeGoneSaid+".", w, ""))
}

func storesPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.storePreview()
	// The buttons stand under the store's ID, in sight however long the
	// overview under them gets.
	id, overview, _ := strings.Cut(card, "\n\n")
	p := textPanel(title, id, w)
	p.After = style.WrapID(overview, w)
	return p
}

func storesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	switch key {
	case "v":
		return handled(m.toggleCompact())
	case "y":
		return handled(m.copySelected())
	case "enter":
		if it, ok := m.storesList.Selected(); ok && it.Index < len(m.stores) {
			// Hoisted: selectStore mutates m through a pointer (renewing
			// reqCtx among other state), and Go leaves the plain read of m
			// unordered against that call — see TUI-F8.
			// The store in use is only looked at: opening it again would drop
			// what was read and asked.
			var cmd tea.Cmd
			if !onStoreInUse(m) {
				cmd = m.selectStore(m.stores[it.Index])
			}
			// Land in the store's model diagram, focused, since that is
			// where exploring a freshly picked store starts.
			nm, navCmd := m.gotoSection(secModel)
			mm := nm.(Model)
			mm.focus = shell.FocusPanel
			return handled(mm, tea.Batch(cmd, navCmd))
		}
	case "a", "n":
		return handled(m.enterForm(formCreateStore))
	case "d":
		if it, ok := m.storesList.Selected(); ok && it.Index < len(m.stores) {
			s := m.stores[it.Index]
			// The profile stands beside the name: a title that long would wrap
			// and leave no room for either in a short window.
			where := ""
			if m.profile != "" {
				where = " on " + m.profile
			}
			// Two rows for the name and the profile leave two for the warning
			// in the shortest window that shows both.
			w, _ := m.sh.DialogSize()
			name := s.Name
			for n := len([]rune(name)) - 1; n > 8 && strings.Count(ansi.Wrap(name+where, w, ""), "\n") > 1; n-- {
				name = elideMiddle(s.Name, n)
			}
			question := &confirmAction{
				ofStore: s.ID,
				title:   "Delete this store?",
				action:  "Delete store",
				subject: name + where,
				detail:  "Gone for good: its models, tuples and assertions.",
				require: s.ID,
			}
			question.run = func(m *Model) tea.Cmd {
				// Another delete can still be on its way: the question stays, ID and all.
				if m.storeDeleting {
					m.confirm = question
					return m.toasts.Push(toast.Info, "A store is still being deleted. Wait for it to finish.")
				}
				m.beginLoad()
				m.storeDeleting = true
				m.storeDeleteGen++
				m.mutationStatus = "deleting store " + s.Name + "…"
				m.status = m.mutationStatus
				origin := m.mutationOrigin("", "", m.storeDeleteGen)
				origin.storeName = s.Name // said if the answer comes late
				return deleteStoreCmd(m.ctx, m.client, origin, s.ID)
			}
			m.confirm = question
		}
		return handled(m, nil)
	case "r":
		if m.sectionLoading(secStores) {
			return handled(m, nil)
		}
		m.beginLoad()
		// A manual reload racing the refresh a create/delete already
		// triggers (or another manual reload) must not let the older of
		// the two overwrite the newer list.
		m.storesGen++
		m.markLoading(secStores)
		m.dropOverviews()
		cmds := []tea.Cmd{loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen)}
		// The open store's count beside the list is read again with it.
		if m.storeID != "" && !m.sectionLoading(secTuples) {
			m.beginLoad()
			m.tuplesGen++
			m.markLoading(secTuples)
			m.dropObjectTuples()
			cmds = append(cmds, m.tuplesReloadCmd())
		}
		return handled(m, tea.Batch(cmds...))
	}
	return m, nil, false
}
