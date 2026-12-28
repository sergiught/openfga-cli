package playground

// Finding a type or a relation of the model by its name: "/" in Model lists
// them alone, and the command bar lists them after its commands.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const (
	findPrompt = "Type or relation"
	findTitle  = "Find in the model"
	findGroup  = "Types and relations"
)

// findRowsShown bounds the types and relations the command bar lists.
const findRowsShown = 8

// openFind is "/" in Model: the menu with the model's types and relations only.
func (m *Model) openFind() {
	m.showMenu(&palette{find: true}, findPrompt)
}

// findCommands are the types and relations of the model, each type before its
// own. The editor would hide what they open, so it has none.
func (m Model) findCommands() []paletteCmd {
	if m.editorOpen {
		return nil
	}
	var cmds []paletteCmd
	for _, t := range m.graph.Types {
		cmds = append(cmds, paletteCmd{group: findGroup, title: safeText(t.Name), id: "find:" + t.Name, run: showInModel(t.Name, "")})
		for _, f := range m.graph.Facts(t.Name) {
			name := t.Name + "#" + f.Name
			cmds = append(cmds, paletteCmd{group: findGroup, title: safeText(name), id: "find:" + name, run: showInModel(t.Name, f.Name)})
		}
	}
	return cmds
}

// showInModel opens typ's relation rel on the diagram, or with rel "" the card
// of typ, which is only selected when it has no relations.
func showInModel(typ, rel string) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) {
		if m.unwritten() > 0 {
			return m.leaving(showInModel(typ, rel))
		}
		nm, enter := inSection(m, secModel, "")
		m, ok := nm.(Model)
		if !ok {
			return nm, enter
		}
		m.stopOptimizer()
		if m.graphView == 1 {
			m.graphView = 0
			m.staleGraph()
		}
		cmds := []tea.Cmd{enter, m.showGraph()}
		switch {
		case rel != "":
			cmds = append(cmds, m.openRelation(typ, rel))
		case m.hasRelations(typ):
			cmds = append(cmds, m.openCard(typ))
		default:
			m.graphSel = typ
			cmds = append(cmds, m.closeRelation())
			m.uncoverGraphCard()
			m.status = safeText(typ) + " has no relations."
			cmds = append(cmds, m.toasts.PushKeyed(toast.Named, toast.Info, m.status))
		}
		return m, tea.Batch(cmds...)
	}
}
