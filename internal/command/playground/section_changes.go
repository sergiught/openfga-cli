package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func changesUI() sectionUI {
	return sectionUI{noun: "change", body: changesBody, panel: changesPanel, keys: changesKeys}
}

func changesBody(m Model, w, _ int) (body string) {
	switch {
	case m.loading && m.storeID != "" && len(m.changes) == 0:
		body = m.loadingLine("loading changes…", w)
	case len(m.changes) == 0:
		body = m.changeEmptyBody()
	default:
		body = m.changesList.View()
	}
	return body
}

func changesPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.changePreview()
	return textPanel(title, card, w)
}

func (m Model) changeEmptyBody() string {
	if m.storeID == "" {
		return m.noStoreBody()
	}
	if body, ok := m.loadFailed(secChanges, "changes"); ok {
		return body
	}
	return m.emptyState(icons.I().Change, "No changes yet", "Changes appear as tuples are written")
}

func changesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
	case "r":
		if m.sectionLoading(secChanges) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.beginLoad()
			m.changesGen++
			cmd := m.loadChanges()
			return handled(m, cmd)
		}
	}
	return m, nil, false
}
