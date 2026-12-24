package playground

import (
	"fmt"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/style"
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

// graphDetail is the selected type in full, for the rows the diagram leaves
// empty: a rule naming it and its definitions, in at most rows rows. It is ""
// when nothing is selected, or the rule and one whole definition don't fit.
func (m *Model) graphDetail(w, rows int) string {
	if m.graphSel == "" || rows < 2 {
		return ""
	}
	var blocks [][]string
	if !m.hasRelations(m.graphSel) {
		blocks = [][]string{{style.Faint.Render(ansi.Truncate("no relations", w, "…"))}}
	}
	for _, d := range typeDefinition(m.modelDSL, m.graphSel) {
		blocks = append(blocks, hangingWrap(dsl.Highlight(safeText(d)), w))
	}

	total := 0
	for _, b := range blocks {
		total += len(b)
	}
	out := []string{style.SectionHeader(safeText(m.graphSel), w)}
	room, shown := rows-1, 0
	if total > room {
		room-- // the line saying how many are left out
	}
	for _, b := range blocks {
		if len(b) > room {
			break
		}
		out = append(out, b...)
		room -= len(b)
		shown++
	}
	if shown == 0 {
		return ""
	}
	if left := len(blocks) - shown; left > 0 {
		out = append(out, style.Faint.Render(ansi.Truncate(fmt.Sprintf("… %d more · e shows the model", left), w, "…")))
	}
	return strings.Join(out, "\n")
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
