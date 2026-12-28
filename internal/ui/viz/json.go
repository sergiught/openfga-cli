package viz

import (
	"image/color"
	"regexp"
	"strings"

	"github.com/sergiught/openfga-cli/internal/style"
)

// jsonTokenRE matches a string (with the colon that makes it a key, or cut off
// at the end of its line), a literal, a number or punctuation.
var jsonTokenRE = regexp.MustCompile(`(?m)("(?:[^"\\\n]|\\.)*(?:"|\\?$))(\s*:)?|\b(?:true|false|null)\b|-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b|[{}\[\],:]`)

// JSON colours the tokens of s and changes nothing else. s need not be valid
// JSON.
func JSON(s string) string {
	// The colour's escapes go around the token as it is: Render would rewrite
	// the tabs inside a string.
	paint := func(c color.Color) func(string) string {
		pre, post, _ := strings.Cut(Fg(c, "x"), "x")
		return func(t string) string { return pre + t + post }
	}
	key, str, lit, punct := paint(style.Keyword), paint(style.Secondary), paint(style.Orange), paint(style.Faintc)
	return jsonTokenRE.ReplaceAllStringFunc(s, func(t string) string {
		switch {
		case t[0] == '"':
			m := jsonTokenRE.FindStringSubmatch(t)
			if m[2] == "" {
				return str(t)
			}
			return key(m[1]) + strings.TrimSuffix(m[2], ":") + punct(":")
		case strings.ContainsRune("{}[],:", rune(t[0])):
			return punct(t)
		}
		return lit(t)
	})
}
