package playground

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// wheelRows is how far one notch of the wheel moves a view.
const wheelRows = 3

func (m Model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.ready && m.tooSmall() {
		return m, nil
	}
	rows, sideways := wheelRows, 0
	switch msg.Button {
	case tea.MouseWheelUp:
		rows = -wheelRows
	case tea.MouseWheelLeft:
		sideways = -graphColStep
	case tea.MouseWheelRight:
		sideways = graphColStep
	}
	if sideways == 0 && msg.Mod.Contains(tea.ModShift) {
		sideways = rows / wheelRows * graphColStep
	}
	switch {
	case m.pal != nil:
		if sideways == 0 {
			m.pal.view.Wheel(rows)
		}
	case m.dialogOpen():
		if sideways == 0 {
			m.wheelDialog(rows)
		}
	case m.sh.InSidebar(msg.X, msg.Y):
	case sideways != 0:
		h, _ := m.sh.Regions().Area(msg.X, msg.Y)
		return m.wheelSideways(h, sideways)
	default:
		h, _ := m.sh.Regions().Area(msg.X, msg.Y)
		return m.wheelArea(h, rows)
	}
	return m, nil
}

// wheelSideways moves the view of the pane under the pointer by cols, for a
// sideways swipe or the wheel with shift held. A pane that has nothing out of
// sight to the side ignores it rather than take it for a scroll down.
func (m Model) wheelSideways(h hit.Hit, cols int) (tea.Model, tea.Cmd) {
	switch {
	case h.ID == "panel" || h.ID == "scrollbar:panel":
	case m.section == secModel && m.editorOpen:
		if h.ID == "scroll:editor" || h.ID == "scrollbar:editor" {
			m.panEditor(cols)
		}
	case h.ID == "scroll:graph" && m.opt.view == optNone:
		return m.panGraph(cols)
	case m.section == secQuery && m.showRes:
		if cols < 0 {
			m.resVP.ScrollLeft(-cols)
		} else {
			m.resVP.ScrollRight(cols)
		}
	case h.ID == "list:apilog" || h.ID == "scrollbar:apilog":
		if cols < 0 || m.apiLogURLCut() {
			m.scrollAPILogURL(cols)
		}
	}
	return m, nil
}

// wheelArea moves the view of the pane under the pointer, not its selection,
// where the pane keeps the two apart.
func (m Model) wheelArea(h hit.Hit, rows int) (tea.Model, tea.Cmd) {
	if h.ID == "panel" || h.ID == "scrollbar:panel" {
		m.scrollPanel(rows)
		return m, nil
	}
	if wheel := m.ui().wheel; wheel != nil {
		if nm, cmd, ok := wheel(m, h, rows); ok {
			return nm, cmd
		}
	}
	kind, name, _ := strings.Cut(h.ID, ":")
	if kind == "list" || kind == "scrollbar" {
		if l := m.listNamed(name); l != nil {
			l.Wheel(rows)
		}
	}
	return m, nil
}

func (m *Model) wheelDialog(rows int) {
	dir := "down"
	if rows < 0 {
		dir = "up"
	}
	switch {
	case m.helpOpen:
		m.scrollHelp(rows)
	case m.formErr != "" || m.confirm != nil || m.shownReview() != nil:
		for range wheelRows {
			m.scrollMessageDialog(dir)
		}
	case m.opt.dialog:
		m.scrollDialog(rows)
	case m.wb.newPromptOpen:
	case m.formKind != formNone:
		m.form.Wheel(rows)
	case m.modelPicking:
		m.modelsList.Wheel(rows)
	case m.historyPicking:
		m.historyList.Wheel(rows)
	}
}
