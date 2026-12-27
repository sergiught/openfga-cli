package playground

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// definitionIndent is how far a define line stands in, and how much further its
// wrapped rows do.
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

// definitionRows is the open relation's type as the model writes it, in w cells,
// and which of its rows, from first up to end, define the relation: those are
// marked, the others step back.
func (m Model) definitionRows(w int) (rows []string, first, end int) {
	defs := typeDefinition(m.modelDSL, m.graphSel)
	if len(defs) == 0 {
		return hangingWrap(style.Faint.Render("This model has no text to show."), w), 0, 0
	}
	add := func(indent int, s string) {
		pad := strings.Repeat(" ", max(0, min(indent, w-2)))
		for _, l := range hangingWrap(s, max(1, w-len(pad))) {
			rows = append(rows, pad+l)
		}
	}
	dim := func(s string) string { return style.Subtitle.Render(style.SanitizeTerminal(s)) }
	add(0, dim("type "+m.graphSel))
	add(2, dim("relations"))
	for _, d := range defs {
		name, _, _ := strings.Cut(strings.TrimPrefix(d, "define"), ":")
		if strings.TrimSpace(name) != m.rel.rel {
			add(definitionIndent, dim(d))
			continue
		}
		first = len(rows)
		add(definitionIndent, dsl.Highlight(style.SanitizeTerminal(d)))
		end = len(rows)
		for i := first; i < end; i++ {
			rows[i] = "  " + paint(style.Primary, icons.Bar()) + strings.TrimPrefix(rows[i], "   ")
		}
	}
	return rows, first, end
}

// hangingWrap splits s into rows of at most w cells, the later ones indented.
func hangingWrap(s string, w int) []string {
	if ansi.StringWidth(s) <= w {
		return []string{s}
	}
	indent := min(definitionIndent, max(0, w-2))
	// lipgloss closes and reopens styles at each break, so the indent stays plain.
	wrap := func(s string, w int) []string { return strings.Split(lipgloss.Wrap(s, max(1, w), ""), "\n") }
	first := wrap(s, w)[0]
	n := ansi.StringWidth(first)
	if strings.HasPrefix(ansi.Strip(ansi.TruncateLeft(s, n, "")), " ") {
		n++ // the space it broke at
	}
	rows := []string{first}
	for _, l := range wrap(ansi.TruncateLeft(s, n, ""), w-indent) {
		rows = append(rows, strings.Repeat(" ", indent)+l)
	}
	return rows
}
