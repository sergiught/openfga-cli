package playground

import (
	"slices"

	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func tuplesUI() sectionUI {
	return sectionUI{noun: "tuple", actions: tupleActions, body: tuplesBody, panel: tuplesPanel, keys: tuplesKeys}
}

func tupleActions() []action {
	return slices.Concat([]action{
		detailTab,
		moveRows("↑↓", "move"),
		{key: "a", label: "add", name: "Add tuple", words: "new create write", help: [2]string{"a", "add"}, at: inTitle, main: true, when: hasStore, anywhere: hasStore},
		{key: "d", label: "delete", name: "Delete the tuple", words: "remove", help: [2]string{"d", "delete"}, on: onSelected, at: inPanel, danger: true, when: hasStore},
		filterRows("filter the loaded rows"),
		{key: "f", label: "server filter", name: "Server filter", words: "search find query", help: [2]string{"f", "server filter"}, when: hasStore, anywhere: hasStore},
	}, compactToggle(hasStore), []action{
		{key: "r", label: "reload", name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: func(m Model) bool { return hasStore(m) && idle(secTuples)(m) }},
		{key: "c", label: "check", name: "Check this tuple", words: "query test", help: [2]string{"c", "check the selected tuple"}, on: onSelected, at: inPanel, main: true, panelKey: true, when: hasStore, anywhere: func(m Model) bool {
			_, ok := m.selectedTuple()
			return ok && hasStore(m)
		}},
		{key: "y", label: "copy", name: "Copy the tuple", words: "clipboard yank", help: [2]string{"y", "copy the tuple"}, on: onSelected, at: inPanel},
	})
}

func tuplesBody(m Model, w, _ int) (body string) {
	switch {
	case m.loading && m.storeID != "" && len(m.tuples) == 0:
		body = m.loadingLine("loading tuples…", w)
	case len(m.tuples) == 0:
		body = m.tupleEmptyBody()
	case len(m.tuplesList.Model.VisibleItems()) == 0 && !m.tuplesList.SettingFilter():
		body = style.Faint.Render(findHidesAllHint(len(m.tuples)))
	default:
		body = m.tuplesList.View()
	}
	return body
}

func tuplesPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.tuplePreview()
	return textPanel(title, card, w)
}

// tupleEmptyBody is the Tuples pane when it holds no rows. A filter that
// matches nothing keeps its single line; a genuinely empty store gets the
// centred empty state.
func (m Model) tupleEmptyBody() string {
	if m.storeID == "" {
		return m.noStoreBody()
	}
	if body, ok := m.loadFailed(secTuples, "tuples"); ok {
		return body
	}
	if m.tupleFilters.applied.Active() {
		// Shorter than it wants to be: at 80 columns the longer phrasing clipped
		// exactly the half that says what to do about it.
		return style.Faint.Render("No matches — press f to edit or clear the server filter")
	}
	return m.emptyState(icons.I().Tuple, "No tuples yet", "[a] add a tuple")
}

func tuplesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
	case "y":
		return handled(m.copySelected())
	case "a":
		if m.storeID == "" {
			m.status = "select a store first"
			return handled(m, nil)
		}
		return handled(m.enterForm(formWriteTuple))
	case "f":
		// This shadows the list's own next-page binding (bubbles binds f
		// alongside right/l/pgdown, which still page), the same way d is
		// already shadowed by delete.
		if m.storeID == "" {
			m.status = "select a store first"
			return handled(m, nil)
		}
		return handled(m.enterForm(formTupleFilter))
	case "c":
		if m.storeID == "" {
			m.status = "select a store first"
			return handled(m, nil)
		}
		if k, ok := m.selectedTuple(); ok {
			return handled(m.checkTuple(k))
		}
		return handled(m, nil)
	case "d":
		if k, ok := m.selectedTuple(); ok {
			styled := tupleParts(k.User, k.Relation, k.Object)
			// Whatever the plain form adds after the tuple, such as its condition.
			if rest := strings.TrimPrefix(fga.FormatTuple(k), k.User+" "+k.Relation+" "+k.Object); rest != "" {
				styled += style.Faint.Render(safeText(rest))
			}
			m.confirm = &confirmAction{
				action:  "Delete tuple",
				subject: fga.FormatTuple(k),
				styled:  styled,
				run: func(m *Model) tea.Cmd {
					if m.tupleMutating {
						m.status = "tuple mutation already in progress"
						return nil
					}
					m.beginLoad()
					m.tupleMutating = true
					m.tupleMutationGen++
					m.mutationStatus = "deleting tuple " + fga.FormatTuple(k) + "…"
					m.status = m.mutationStatus
					return writeTupleCmd(m.ctx, m.client,
						m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), k, true)
				},
			}
		}
		return handled(m, nil)
	case "r":
		if m.sectionLoading(secTuples) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.beginLoad()
			m.tuplesGen++
			m.markLoading(secTuples)
			m.dropObjectTuples()
			return handled(m, m.tuplesReloadCmd())
		}
	}
	return m, nil, false
}

// selectedTuple is the highlighted row of the Tuples list, if there is one.
func (m Model) selectedTuple() (openfga.TupleKey, bool) {
	if m.tuplesList == nil {
		return openfga.TupleKey{}, false
	}
	if it, ok := m.tuplesList.Selected(); ok && it.Index < len(m.tuples) {
		return m.tuples[it.Index].Key, true
	}
	return openfga.TupleKey{}, false
}
