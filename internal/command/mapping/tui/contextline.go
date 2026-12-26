package tui

// The forms hold a condition context on one line: key=value pairs separated by
// commas. A value the line would otherwise change is written in double quotes,
// with Go's escapes, so that every value a file can hold reads back as it was.

import (
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

var (
	errContextPair  = errors.New("need key=template")
	errContextQuote = errors.New("a quote is left open or has text after it")
)

func joinContext(entries []mapping.ContextEntry) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		v := e.Template
		if needsQuotes(v) {
			v = strconv.Quote(v)
		}
		k := e.Key
		if keyNeedsQuotes(k) {
			k = strconv.Quote(k)
		}
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, ", ")
}

func needsQuotes(v string) bool {
	return v == "" || v != strings.TrimSpace(v) || v[0] == '"' ||
		strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) ||
		// A comma outside {{ }}, or an unclosed {{, would run into the next pair.
		splitOutsideTemplates(v+",", ',')[0] != v
}

func keyNeedsQuotes(k string) bool {
	return k != strings.TrimSpace(k) || strings.HasPrefix(k, `"`) || strings.ContainsAny(k, "=,") ||
		strings.ContainsFunc(k, func(r rune) bool { return !unicode.IsPrint(r) })
}

// quotedKey reads the key at the head of s when it is written in quotes, giving
// what follows its "=".
func quotedKey(s string) (key, rest string, ok bool) {
	quoted, err := strconv.QuotedPrefix(s)
	if err != nil || quoted[0] != '"' {
		return "", "", false
	}
	rest, ok = strings.CutPrefix(strings.TrimSpace(s[len(quoted):]), "=")
	key, _ = strconv.Unquote(quoted) // a quoted prefix always unquotes
	return key, rest, ok
}

// splitContext reads the line back. It reads all of it or nothing: a part left
// out would be dropped from the file.
func splitContext(s string) ([]mapping.ContextEntry, error) {
	var out []mapping.ContextEntry
	for {
		s = strings.TrimLeft(s, ", \t\n")
		if s == "" {
			return out, nil
		}
		key, rest, quoted := quotedKey(s)
		if !quoted {
			i := strings.IndexAny(s, "=,")
			if i < 0 || s[i] != '=' || strings.TrimSpace(s[:i]) == "" {
				return nil, errContextPair
			}
			key, rest = strings.TrimSpace(s[:i]), s[i+1:]
		}
		s = strings.TrimSpace(rest)
		var value string
		if strings.HasPrefix(s, `"`) {
			quoted, err := strconv.QuotedPrefix(s)
			if err != nil {
				return nil, errContextQuote
			}
			value, _ = strconv.Unquote(quoted) // a quoted prefix always unquotes
			s = strings.TrimSpace(s[len(quoted):])
			if s != "" && s[0] != ',' {
				return nil, errContextQuote
			}
		} else {
			bare := splitOutsideTemplates(s, ',')[0]
			value, s = strings.TrimSpace(bare), s[len(bare):]
			if value == "" {
				return nil, errContextPair
			}
		}
		out = append(out, mapping.ContextEntry{Key: key, Template: value})
	}
}
