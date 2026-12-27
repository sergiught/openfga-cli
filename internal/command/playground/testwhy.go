package playground

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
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
	}, paintLabel)
	// The first line says both answers as Go prints them.
	_, reason, _ := strings.Cut(buf.String(), "\n")
	out := "expected " + style.Success.Render(saidAs(a.Expected)) + ", got " + style.Failure.Render(saidAs(a.Got))
	if reason = strings.TrimRight(reason, "\n"); reason != "" {
		out += "\n" + paintReason(a.Kind, reason)
	}
	// The colours stay: what came from a file was made safe as it was drawn in.
	lines := strings.Split(out, "\n")
	for i := range lines {
		lines[i] = style.SanitizeTerminalKeepSGR(lines[i])
	}
	return strings.Join(lines, "\n")
}

// The parts of a tuple wear the colours they have on the answer to a query.
func paintUser(s string) string     { return viz.Fg(style.TupleUser, safeText(s)) }
func paintRelation(s string) string { return viz.Fg(style.TupleRelation, safeText(s)) }
func paintObject(s string) string   { return viz.Fg(style.TupleObject, safeText(s)) }

// paintRef colours "object#relation".
func paintRef(ref string) string {
	object, relation, ok := strings.Cut(ref, "#")
	if !ok {
		return paintObject(ref)
	}
	return paintObject(object) + "#" + paintRelation(relation)
}

// paintEach colours each of a list apart by sep.
func paintEach(s, sep string, paint func(string) string) string {
	parts := strings.Split(s, sep)
	for i := range parts {
		parts[i] = paint(parts[i])
	}
	return strings.Join(parts, sep)
}

// paintLabel colours a label of the reason's tree: "object#relation", one
// leading "→" to others, one with its users in brackets, or users alone.
func paintLabel(label string) string {
	if head, users, ok := strings.Cut(label, " ["); ok && strings.HasSuffix(users, "]") {
		return paintRef(head) + " [" + paintEach(strings.TrimSuffix(users, "]"), ", ", paintUser) + "]"
	}
	if from, to, ok := strings.Cut(label, " → "); ok {
		return paintRef(from) + " → " + paintEach(to, ", ", paintRef)
	}
	if !strings.Contains(label, ", ") && strings.Contains(label, "#") {
		return paintRef(label)
	}
	return paintEach(label, ", ", paintUser)
}

// suggestedTuple is a "(user, relation, object)" of the nearest miss.
var suggestedTuple = regexp.MustCompile(`\(([^(),]+), ([^(),]+), ([^(),]+)\)`)

// paintReason colours the lines under a reason's tree: the tuple that would
// grant it, and the values a list lacks or has too many of.
func paintReason(kind, reason string) string {
	value := paintObject
	if kind == "list_users" {
		value = paintUser
	}
	lines := strings.Split(reason, "\n")
	for i, line := range lines {
		if head, list, ok := strings.Cut(line, ": "); ok && (head == "+unexpected" || head == "-missing") {
			lines[i] = head + ": " + paintEach(list, ", ", value)
		} else if strings.HasPrefix(line, "nearest miss: ") {
			lines[i] = suggestedTuple.ReplaceAllStringFunc(line, func(t string) string {
				p := suggestedTuple.FindStringSubmatch(t)
				return "(" + paintUser(p[1]) + ", " + paintRelation(p[2]) + ", " + paintObject(p[3]) + ")"
			})
		}
	}
	return strings.Join(lines, "\n")
}

// paintSubject colours what an assertion asked, as its test file's keys name it.
func paintSubject(a modeltest.AssertionResult) string {
	p := strings.Fields(a.Subject)
	switch {
	case len(p) == 4 && p[0] != "list_users":
		return style.Faint.Render(p[0]) + " " + paintUser(p[1]) + " " + paintRelation(p[2]) + " " + paintObject(p[3])
	case len(p) == 3 && p[0] == "list_users":
		return style.Faint.Render(p[0]) + " " + paintObject(p[1]) + " " + paintRelation(p[2])
	}
	return safeText(a.Subject)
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
		// The values come from a test file, and the line keeps its colours.
		safe := make([]string, len(v))
		for i := range v {
			safe[i] = safeText(v[i])
		}
		return strings.Join(safe, ", ")
	}
	return safeText(fmt.Sprint(v))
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
