package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
)

// An expression that fails comes back as one line, the expression escaped in
// it, then the line at fault and a caret. The first line alone matches too,
// which is all a finding keeps. The reason can quote a value with a newline or
// with what reads as a position, so the fault's own position is the one before
// the line at fault or the end.
var exprFault = regexp.MustCompile(
	`^evaluation error(?: at \d+:\d+)? in expression "(?:[^"\\]|\\.)*": ((?s:.*?)) \((\d+):(\d+)\)(?:\n \| (.*)|$)`)

var (
	nothingThere = regexp.MustCompile(`^cannot fetch (.+) from <nil>$`)
	mismatched   = regexp.MustCompile(`^invalid operation: (\S+) \(mismatched types (.+) and (.+)\)$`)
	badOperands  = regexp.MustCompile(`^invalid operation: (.+?) ([-+*/%<>=!^]+) (.+)$`)
	wrongKind    = regexp.MustCompile(`^interface conversion: interface \{\} is (.+), not (.+)$`)
)

// expressionFault reads msg as a failed expression: what is wrong in one
// sentence, the line at fault and the column in it, from 1. The reason quotes
// values of the sample event, so the sentence is made safe to show here.
func expressionFault(msg string) (say, code string, column int, ok bool) {
	m := exprFault.FindStringSubmatch(msg)
	if m == nil {
		return "", "", 0, false
	}
	line, _ := strconv.Atoi(m[2])
	column, _ = strconv.Atoi(m[3])
	at := fmt.Sprintf("column %d", column)
	if line > 1 {
		at = fmt.Sprintf("line %d, %s", line, at)
	}
	return style.SanitizeTerminal(fmt.Sprintf("%s (%s).", faultWords(m[1]), at)), m[4], column, true
}

// faultWords puts the expression library's reason in plain words. One it has no
// words for is the library's own, capitalised.
func faultWords(reason string) string {
	switch reason {
	case "unexpected token EOF":
		return "The expression ends too early"
	case "literal not terminated":
		return "A quote is not closed"
	case "invalid operation: cannot call nil":
		return "It calls a function that does not exist"
	}
	if m := nothingThere.FindStringSubmatch(reason); m != nil {
		return fmt.Sprintf("There is nothing to read %q from", m[1])
	}
	if m := wrongKind.FindStringSubmatch(reason); m != nil {
		return fmt.Sprintf("It needs %s here, not %s", valueKind(m[2]), valueKind(m[1]))
	}
	op, a, b := "", "", ""
	if m := mismatched.FindStringSubmatch(reason); m != nil {
		op, a, b = m[1], m[2], m[3]
	} else if m := badOperands.FindStringSubmatch(reason); m != nil {
		a, op, b = m[1], m[2], m[3]
	}
	if op != "" {
		return fmt.Sprintf(`"%s" does not work between %s and %s`, op, valueKind(a), valueKind(b))
	}
	r, n := utf8.DecodeRuneInString(reason)
	return string(unicode.ToUpper(r)) + strings.TrimSuffix(reason[n:], ".")
}

// valueKind names a Go type as a person knows the value.
func valueKind(t string) string {
	switch {
	case t == "string":
		return "text"
	case strings.HasPrefix(t, "int"), strings.HasPrefix(t, "uint"), strings.HasPrefix(t, "float"):
		return "a number"
	case t == "bool":
		return "true or false"
	case strings.HasPrefix(t, "map"):
		return "an object"
	case strings.HasPrefix(t, "[]"):
		return "a list"
	case t == "nil", t == "<nil>":
		return "an empty value"
	}
	return t
}

// pointedAt is code wrapped to w columns, with a caret under its column.
func pointedAt(code string, column, w int) string {
	// Cut at the column before sanitizing, which may change the length.
	runes := []rune(code)
	before := style.SanitizeTerminal(string(runes[:min(column-1, len(runes))]))
	code = style.SanitizeTerminal(code)
	rows := wrapLine(code, w)
	var out []string
	from, placed := 0, false
	for i, row := range rows {
		out = append(out, row)
		// Wrapping drops spaces and indents, so each row is found again in code.
		text := strings.TrimLeft(row, " ")
		start := from + max(strings.Index(code[from:], text), 0)
		from = start + len(text)
		if placed || len(before) >= from && i < len(rows)-1 {
			continue
		}
		placed = true
		pad := lipgloss.Width(row) - lipgloss.Width(text) + lipgloss.Width(before[min(start, len(before)):])
		out = append(out, strings.Repeat(" ", min(pad, max(w-1, 0)))+
			lipgloss.NewStyle().Foreground(style.Red).Render("^"))
	}
	return strings.Join(out, "\n")
}
