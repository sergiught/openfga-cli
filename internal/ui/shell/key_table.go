package shell

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// keyTableMin is the narrowest description column worth wrapping in.
const keyTableMin = 12

// KeyTable is rows of a key and what it does for a help overlay width columns
// wide: the keys in a column and each description wrapped beside its key. With
// no room for a second column the descriptions are left whole.
func KeyTable(rows [][2]string, width int) string {
	kw := 0
	for _, r := range rows {
		kw = max(kw, lipgloss.Width(icons.ASCII(r[0])))
	}
	indent := strings.Repeat(" ", kw+2)
	var out []string
	for _, r := range rows {
		// Folded first: the columns are measured on what is drawn.
		key, desc := icons.ASCII(r[0]), icons.ASCII(r[1])
		if dw := width - kw - 2; dw >= keyTableMin {
			desc = ansi.Wrap(desc, dw, "")
		}
		lead := lipgloss.NewStyle().Foreground(style.Primary).Render(key) + indent[lipgloss.Width(key):]
		for _, line := range strings.Split(desc, "\n") {
			out = append(out, lead+style.Subtitle.Render(line))
			lead = indent
		}
	}
	return strings.Join(out, "\n")
}
