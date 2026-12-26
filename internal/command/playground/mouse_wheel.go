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
	// A sideways swipe pans the diagram; elsewhere it is ignored rather than
	// taken for a downward scroll.
	case sideways != 0:
		if h, _ := m.sh.Regions().Area(msg.X, msg.Y); h.ID == "scroll:graph" && m.opt.view == optNone {
			return m.panGraph(sideways)
		}
	default:
		h, _ := m.sh.Regions().Area(msg.X, msg.Y)
		return m.wheelArea(h, rows)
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
