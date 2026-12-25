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
	case m.dialogOpen():
		if sideways == 0 {
			m.wheelDialog(rows)
		}
	case m.sh.InSidebar(msg.X):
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
	if wheel := m.ui().wheel; wheel != nil {
		if nm, cmd, ok := wheel(m, h, rows); ok {
			return nm, cmd
		}
	}
	dir := "down"
	if rows < 0 {
		dir = "up"
	}
	id := h.ID
	kind, name, _ := strings.Cut(id, ":")
	switch {
	case id == "list:apilog":
		return m.handleSectionKey(dir, keyMsg(dir))
	case id == "list:tests":
		m.wheelTree(rows)
	case kind == "list" || kind == "scrollbar":
		if l := m.listNamed(name); l != nil {
			l.Wheel(rows)
		}
	case id == "scroll:apilog" && rows < 0:
		m.apiLogVP.ScrollUp(wheelRows)
	case id == "scroll:apilog":
		m.apiLogVP.ScrollDown(wheelRows)
	case id == "scroll:detail":
		_, h := m.contentSize()
		_, detailH := m.wbLayout(h)
		_, card := m.wbDetail()
		for range wheelRows {
			m.wb.detailScroll = clampScroll(m.wb.detailScroll, rows < 0, card, detailH)
		}
	case m.section == secTestResults:
		m.wheelResults(rows)
	case m.section == secQuery && m.showRes:
		m.resVP.SetYOffset(m.resVP.YOffset() + rows)
	case m.section == secQuery:
		m.qform.Wheel(rows)
	}
	return m, nil
}

func (m *Model) wheelResults(rows int) {
	switch {
	case m.wb.running:
	// The coverage report has no cursor: the wheel scrolls its window of lines.
	case m.wb.showCoverage && m.wb.coverage != nil:
		w, h := m.contentSize()
		for range wheelRows {
			m.wb.covScroll = clampScroll(m.wb.covScroll, rows < 0, renderWorkbenchCoverage(m.wb.coverage, w), h)
		}
	default:
		m.wheelTree(rows)
	}
}

// wheelTree moves through the tests tree, which scrolls only with its selection.
func (m *Model) wheelTree(rows int) {
	m.wb.treeSel += rows / wheelRows
	m.wb.detailScroll = 0
	m.clampWbTreeSel()
}

func (m *Model) wheelDialog(rows int) {
	dir := "down"
	if rows < 0 {
		dir = "up"
	}
	switch {
	case m.helpOpen:
		m.scrollHelp(rows)
	case m.formErr != "" || m.confirm != nil:
		for range wheelRows {
			m.scrollMessageDialog(dir)
		}
	case m.opt.dialog:
		m.scrollDialog(rows)
	case m.paletteOpen:
		m.paletteList.Wheel(rows)
	case m.wb.newPromptOpen:
	case m.formKind != formNone:
		m.form.Wheel(rows)
	case m.modelPicking:
		m.modelsList.Wheel(rows)
	case m.historyPicking:
		m.historyList.Wheel(rows)
	}
}
