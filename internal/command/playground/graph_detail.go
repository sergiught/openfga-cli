package playground

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// definitionIndent is how far a wrapped definition's later rows hang in.
const definitionIndent = 4

// typeDefinition is the `define …` lines of type typ in a model's DSL, without
// their comments; nil when the type is absent or has none.
func typeDefinition(model, typ string) []string {
	var defs []string
	in := false
	for _, line := range strings.Split(model, "\n") {
		line = strings.TrimSpace(line)
		// A "#" opens a comment only at the start or after a space; elsewhere
		// it is a userset (group#member).
		if strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, " #"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch f := strings.Fields(line); {
		case len(f) < 2:
		case f[0] == "type":
			in = f[1] == typ
		case f[0] == "condition":
			in = false
		case f[0] == "define" && in:
			defs = append(defs, line)
		}
	}
	return defs
}

// definitionCache keeps the definition's rows and the panel drawn from them:
// highlighting and wrapping them on every frame is most of a redraw's cost.
type definitionCache struct {
	of    definitionOf
	lines []string
	panel string
	at    panelAt

	longest   int // see longestDefinition
	longestOf definitionOf
}

// definitionOf is what the definition's rows are made from.
type definitionOf struct {
	typ, dsl, theme string
	graph           *fga.TypeNode
	w               int
	light           bool
}

// panelAt is what else the drawn panel depends on. bar is the scrollbar.
type panelAt struct {
	rows, top int
	bar       string
}

// graphDetail is the lines of the selected type's definition, wrapped to the
// panel; nil when nothing is selected.
func (m *Model) graphDetail(w int) []string {
	if m.graphSel == "" || len(m.graph.Types) == 0 {
		return nil
	}
	of := definitionOf{typ: m.graphSel, dsl: m.modelDSL, theme: style.Active.Name, graph: &m.graph.Types[0], w: w, light: style.IsLight()}
	if m.definition.of != of {
		m.definition.of, m.definition.lines, m.definition.at = of, m.definitionLines(w), panelAt{}
	}
	return m.definition.lines
}

// definitionRoom is the columns the definition's text has in a panel w wide,
// the last one left to the scrollbar.
func definitionRoom(w int) int { return max(1, w-2*definitionPad-1) }

func (m *Model) definitionLines(w int) []string {
	inner := definitionRoom(w)
	row := func(indent int, s string) []string {
		lines := hangingWrap(s, max(1, inner-indent))
		for i := range lines {
			lines[i] = strings.Repeat(" ", max(0, min(indent, inner-2))) + lines[i]
		}
		return lines
	}
	highlight := func(s string) string { return dsl.Highlight(style.SanitizeTerminal(s)) }
	out := row(0, highlight("type "+m.graphSel))
	if !m.hasRelations(m.graphSel) {
		return append(out, row(2, style.Faint.Render(ansi.Truncate("no relations", max(1, inner-2), "…")))...)
	}
	out = append(out, row(2, highlight("relations"))...)
	for _, d := range typeDefinition(m.modelDSL, m.graphSel) {
		out = append(out, row(4, highlight(d))...)
	}
	return out
}

// longestDefinition is the rows of the longest definition of any type.
func (m *Model) longestDefinition(w int) int {
	at := definitionOf{dsl: m.modelDSL, graph: &m.graph.Types[0], w: w}
	if m.definition.longestOf == at {
		return m.definition.longest
	}
	longest := 0
	for _, t := range m.graph.Types {
		n := 2 // "type x" and "relations", or that it has none
		for _, d := range typeDefinition(m.modelDSL, t.Name) {
			n += len(hangingWrap(d, definitionRoom(w)-4))
		}
		longest = max(longest, n)
	}
	m.definition.longest, m.definition.longestOf = longest, at
	return longest
}

const (
	// definitionPad is the blank columns either side of the definition, and
	// definitionRows the rows above and below it together: the first holds what
	// hides it, the last is blank.
	definitionPad  = 2
	definitionRows = 2
	// graphDetailMinGraph is the rows the diagram keeps for itself.
	graphDetailMinGraph = 8
)

// graphDetailRows is the height of the definition panel for lines lines in a
// body of avail rows under a diagram of diagram rows, with a selected card of
// card rows: all of it when the diagram leaves the room, else up to two fifths,
// and never so much that a card which fits the body is cut; 0 when the diagram
// or the card would be left too little.
func graphDetailRows(lines, avail, diagram, card int) int {
	want := lines + definitionRows
	room := avail - graphDetailMinGraph - 1
	if lines == 0 || room < min(want, 4) {
		return 0
	}
	rows := min(want, room, max(avail*2/5, avail-diagram-1, 4))
	switch {
	case card > avail: // cut with or without the panel
		rows = min(rows, 4)
	case rows > avail-card-1:
		rows = avail - card - 1
	}
	if rows < min(want, 4) {
		return 0
	}
	return rows
}

// definitionPanel draws the raised panel holding the definition, w cells wide
// and graphDetailRows high.
func (m Model) definitionPanel(w int) string {
	lines := m.graphDetail(w)
	view := m.graphDetailRows - 2
	top := max(0, min(m.graphDetailTop, len(lines)-view))
	at := panelAt{rows: m.graphDetailRows, top: top, bar: widget.Scrollbar(view, len(lines), top)}
	if m.definition.at == at {
		return m.definition.panel
	}
	bar := strings.Split(at.bar, "\n")
	pad := strings.Repeat(" ", definitionPad)
	rows := make([]string, 0, m.graphDetailRows)
	hide := icons.ASCII("▾ hide")
	// Mono has no surfaces: a rule marks where the panel starts.
	edge := " "
	if style.Active.Name == "mono" {
		edge = "─"
	}
	edge = strings.Repeat(edge, max(0, w-lipgloss.Width(hide)-1-definitionPad))
	rows = append(rows, style.Faint.Render(edge)+hit.Mark("key:d", style.Faint.Render(" "+hide+pad)))
	for i := range view {
		line := ""
		if top+i < len(lines) {
			line = lines[top+i]
		}
		if len(lines) > view {
			line += strings.Repeat(" ", max(0, w-definitionPad-1-definitionPad-ansi.StringWidth(line))+definitionPad) + hit.Area("scrollbar:definition", bar[i])
		}
		rows = append(rows, pad+line)
	}
	rows = append(rows, "")
	var fill color.Color
	if style.Active.Name != "mono" {
		fill = style.BgPanel
	}
	m.definition.at = at
	m.definition.panel = hit.Area("scroll:definition", style.TintRows(strings.Join(rows, "\n"), w, fill))
	return m.definition.panel
}

// scrollDefinition moves the definition by delta lines, within its ends.
func (m *Model) scrollDefinition(delta int) {
	w, _ := m.sh.MainSize()
	last := len(m.graphDetail(w)) - (m.graphDetailRows - 2)
	m.graphDetailTop = max(0, min(m.graphDetailTop+delta, last))
}

// dragDefinition scrolls the definition to where its scrollbar was pressed.
func (m *Model) dragDefinition(y int) {
	w, _ := m.sh.MainSize()
	m.graphDetailTop = widget.ScrollAt(y, m.graphDetailRows-2, len(m.graphDetail(w)))
}

// hangingWrap splits s into rows of at most w cells, the later ones indented.
func hangingWrap(s string, w int) []string {
	if ansi.StringWidth(s) <= w {
		return []string{s}
	}
	indent := min(definitionIndent, max(0, w-2))
	// lipgloss closes and reopens styles at each break, so the indent stays plain.
	lines := strings.Split(lipgloss.Wrap(s, max(1, w-indent), ""), "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = strings.Repeat(" ", indent) + lines[i]
	}
	return lines
}
