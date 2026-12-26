package playground

import (
	"bytes"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
)

// whyFailed is the answer an assertion expected and the one it got, in words,
// above the reason the engine gives.
func whyFailed(a modeltest.AssertionResult) string {
	var buf bytes.Buffer
	modeltest.RenderExplainMarked(&buf, a, func(result, takesAway bool) string {
		// What a "but not" takes away grants nothing, so it is not "allowed".
		switch {
		case takesAway && result:
			return style.Failure.Render("blocks")
		case takesAway:
			return style.Faint.Render("doesn't block")
		}
		if result {
			return style.Success.Render(saidAs(result))
		}
		return style.Failure.Render(saidAs(result))
	})
	// The first line says both answers as Go prints them.
	_, reason, _ := strings.Cut(buf.String(), "\n")
	out := "expected " + style.Success.Render(saidAs(a.Expected)) + ", got " + style.Failure.Render(saidAs(a.Got))
	if reason = strings.TrimRight(reason, "\n"); reason != "" {
		out += "\n" + reason
	}
	return safeMultiline(out)
}

// saidAs says an answer of a check or of a list in words.
func saidAs(v any) string {
	switch v := v.(type) {
	case bool:
		if v {
			return "allowed"
		}
		return "denied"
	case []string:
		if len(v) == 0 {
			return "nothing"
		}
		return strings.Join(v, ", ")
	}
	return fmt.Sprint(v)
}

// treeGlyphs draw the branches of a reason.
const treeGlyphs = "│├└─ "

// hangTree wraps the lines of a reason's tree to w, so that what runs over
// stays under its own branch and the branches beside it are not cut.
func hangTree(card string, w int) string {
	lines := strings.Split(card, "\n")
	for i, line := range lines {
		plain := ansi.Strip(line)
		lead := plain[:len(plain)-len(strings.TrimLeft(plain, treeGlyphs))]
		lw := lipgloss.Width(lead)
		// A pane too narrow for the branches and a word wraps as plain text.
		if lead == "" || w-lw < 12 || lipgloss.Width(plain) <= w {
			continue
		}
		under := strings.NewReplacer("├─ ", "│  ", "└─ ", "   ").Replace(lead)
		parts := strings.Split(style.WrapID(ansi.TruncateLeft(line, lw, ""), w-lw), "\n")
		for j := range parts {
			if j == 0 {
				parts[j] = style.Faint.Render(lead) + parts[j]
			} else {
				parts[j] = style.Faint.Render(under) + parts[j]
			}
		}
		lines[i] = strings.Join(parts, "\n")
	}
	return strings.Join(lines, "\n")
}

// whatPassed lists each thing a passed test asked, with the answer it got.
func whatPassed(r modeltest.TestResult) string {
	var b strings.Builder
	b.WriteString(style.Success.Render(testPassMark() + " passed"))
	for _, a := range r.Assertions {
		b.WriteString("\n" + safeText(strings.TrimPrefix(a.Subject, "check ")+": "+saidAs(a.Got)))
	}
	return b.String()
}
