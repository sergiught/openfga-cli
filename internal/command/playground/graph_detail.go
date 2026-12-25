package playground

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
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

// graphDetail is the lines of the selected type's definition, wrapped to the
// panel; nil when nothing is selected.
func (m *Model) graphDetail(w int) []string {
	if m.graphSel == "" {
		return nil
	}
	inner := max(1, w-2*definitionPad-1) // the scrollbar's column
	row := func(indent int, s string) []string {
		lines := hangingWrap(s, max(1, inner-indent))
		for i := range lines {
			lines[i] = strings.Repeat(" ", max(0, min(indent, inner-2))) + lines[i]
		}
		return lines
	}
	highlight := func(s string) string { return dsl.Highlight(safeText(s)) }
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

const (
	// definitionPad is the blank columns either side of the definition.
	definitionPad = 2
	// graphDetailMinGraph is the rows the diagram keeps for itself.
	graphDetailMinGraph = 8
)

// graphDetailRows is the height of the definition panel for lines lines in a
// body of avail rows under a diagram of diagram rows, with a selected card of
// card rows: all of it when the diagram leaves the room, else up to two fifths
// and, where it can, not so much that the card is cut; 0 when the diagram would
// be left too little.
func graphDetailRows(lines, avail, diagram, card int) int {
	want := lines + 2 // a row of padding above and below
	room := avail - graphDetailMinGraph - 1
	if lines == 0 || room < min(want, 4) {
		return 0
	}
	return min(want, room, max(avail*2/5, avail-diagram-1, 4), max(avail-card-1, 4))
}

// definitionPanel draws the raised panel holding the definition, w cells wide
// and graphDetailRows high.
func (m Model) definitionPanel(w int) string {
	lines := m.graphDetail(w)
	view := m.graphDetailRows - 2
	top := max(0, min(m.graphDetailTop, len(lines)-view))
	bar := strings.Split(widget.Scrollbar(view, len(lines), top), "\n")
	pad := strings.Repeat(" ", definitionPad)
	rows := make([]string, 0, m.graphDetailRows)
	// Mono has no surfaces: a rule marks where the panel starts.
	first := ""
	if style.Active.Name == "mono" {
		first = style.Faint.Render(strings.Repeat("─", w))
	}
	rows = append(rows, first)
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
	return hit.Area("scroll:definition", style.TintRows(strings.Join(rows, "\n"), w, fill))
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
