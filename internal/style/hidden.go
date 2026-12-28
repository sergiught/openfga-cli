package style

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// DropHidden is set for output a script reads (plain, JSON, YAML): hidden
// characters are then handled as they always were, with no marks.
var DropHidden bool

// ShowHidden turns the marks back on for as long as a screen is up, and returns
// the call that puts DropHidden back. A screen is read by a person, who has to
// tell names apart and edit them, whatever the command prints.
func ShowHidden() (restore func()) {
	old := DropHidden
	DropHidden = false
	return func() { DropHidden = old }
}

// StripTerminal is SanitizeTerminal for a record a script reads: no marks.
func StripTerminal(s string) string {
	s = ansi.Strip(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r != 0x7f && (r < 0x80 || r > 0x9f) && !spoofingRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// writeShown writes r as it is drawn between before and after: itself, or its
// mark when it is hidden there or changes the reading direction.
func writeShown(b *strings.Builder, r rune, before, after string) {
	switch {
	case DropHidden:
		if !spoofingRune(r) {
			b.WriteRune(r)
		}
	case hidden(r, before, after):
		writeMark(b, r)
	default:
		b.WriteRune(r)
	}
}

func writeMark(b *strings.Builder, r rune) {
	// Not Fprintf: handing it b would move every caller's builder to the heap,
	// hidden characters or none.
	b.Write(fmt.Appendf(nil, "<U+%04X>", r))
}

// Invisible reports whether r is marked wherever it stands: it cannot be seen,
// or passes for a plain space. Joiners and
// direction marks are not: some writing needs them.
func Invisible(r rune) bool {
	switch r {
	case 0x00AD, 0x2060, 0x2061, 0x2062, 0x2063, 0x2064, 0x115F, 0x1160, 0x180E, 0x3164, 0xFFA0,
		0x00A0, 0x202F, 0x205F, 0x3000, 0x2028, 0x2029, 0x2800:
		return true
	}
	if r >= 0x2000 && r <= 0x200A || r >= 0x206A && r <= 0x206F {
		return true
	}
	// Controls for annotations and music, and what Unicode keeps free for more
	// characters that are not drawn.
	if r == 0x2065 || r >= 0xFFF0 && r <= 0xFFFB || r >= 0x1D173 && r <= 0x1D17A ||
		r >= 0xE0080 && r <= 0xE00FF || r >= 0xE01F0 && r <= 0xE0FFF {
		return true
	}
	return spoofingRune(r)
}

// markable reports whether r is ever drawn as a mark.
func markable(r rune) bool {
	switch r {
	case '\t', 0x034F, 0x061C, 0x200C, 0x200D, 0x200E, 0x200F, 0xFE0E, 0xFE0F:
		return true
	}
	return Invisible(r) || isTag(r) || shapes(r) != nil
}

// shapers are the unseen characters that pick a form of the character right
// before them, and the writing in which they do.
var shapers = []struct {
	lo, hi rune
	in     []*unicode.RangeTable
}{
	{0x17B4, 0x17B5, []*unicode.RangeTable{unicode.Khmer}},
	{0x180B, 0x180D, []*unicode.RangeTable{unicode.Mongolian, unicode.Phags_Pa}},
	{0x180F, 0x180F, []*unicode.RangeTable{unicode.Mongolian, unicode.Phags_Pa}},
	{0xFE00, 0xFE0D, []*unicode.RangeTable{
		unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Myanmar, unicode.Phags_Pa,
		unicode.Manichaean, unicode.Egyptian_Hieroglyphs, unicode.Sm,
	}},
	{0x13430, 0x1343F, []*unicode.RangeTable{unicode.Egyptian_Hieroglyphs}},
	{0x1BCA0, 0x1BCA3, []*unicode.RangeTable{unicode.Duployan}},
	{0xE0100, 0xE01EF, []*unicode.RangeTable{unicode.Han}},
}

// shapes is the writing r picks a form in, or nil when it is no such character.
func shapes(r rune) []*unicode.RangeTable {
	for _, s := range shapers {
		if r >= s.lo && r <= s.hi {
			return s.in
		}
	}
	return nil
}

func isTag(r rune) bool { return r >= 0xE0000 && r <= 0xE007F }

// nearby is how many bytes around a character decide whether it is seen. What
// counts is next to it; reading on would cost the whole text for each one.
const nearby = 128

// hidden reports whether r cannot be seen between before and after.
func hidden(r rune, before, after string) bool {
	if r < 0x80 {
		return false
	}
	before, after = before[max(0, len(before)-nearby):], after[:min(nearby, len(after))]
	switch {
	case r == 0x200C || r == 0x200D:
		return !joins(r, before, after)
	case r == 0x200E || r == 0x200F || r == 0x061C:
		return !rtl(lastLetter(ansi.Strip(before))) && !rtl(firstLetter(ansi.Strip(after)))
	case r == 0x034F:
		base := baseRune(before)
		return !unicode.In(base, joiningScripts...) && !unicode.Is(unicode.Hebrew, base)
	case r == 0xFE0E || r == 0xFE0F:
		prev, _ := utf8.DecodeLastRuneInString(before)
		// A keycap's selector counts only with the keycap after it.
		if prev == '#' || prev == '*' || prev >= '0' && prev <= '9' {
			return !strings.HasPrefix(after, "\u20e3")
		}
		return !takesSelector(prev)
	case isTag(r):
		return !inFlag(r, before, after)
	}
	if in := shapes(r); in != nil {
		// Scripts count their own selectors as letters: a second one picks nothing.
		prev, _ := utf8.DecodeLastRuneInString(before)
		return markable(prev) || !unicode.In(prev, in...)
	}
	return Invisible(r)
}

// takesSelector reports whether a variation selector after r picks how it is
// drawn: emoji and symbols.
func takesSelector(r rune) bool {
	switch r {
	case 0x203C, 0x2049, 0x2139, 0x3030, 0x303D:
		return true
	}
	return unicode.In(r, unicode.So, unicode.Sm)
}

var joiningScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Thaana, unicode.Mongolian, unicode.Adlam,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya,
	unicode.Tamil, unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala,
	unicode.Myanmar, unicode.Khmer, unicode.Tibetan,
}

// baseRune is the last rune of s that is not a combining mark.
func baseRune(s string) rune {
	for len(s) > 0 {
		r, n := utf8.DecodeLastRuneInString(s)
		if !unicode.Is(unicode.Mn, r) {
			return r
		}
		s = s[:len(s)-n]
	}
	return 0
}

// joins reports whether the joiner r shapes what is around it: between emoji,
// or inside a script that needs it.
func joins(r rune, before, after string) bool {
	prev, _ := utf8.DecodeLastRuneInString(before)
	next, _ := utf8.DecodeRuneInString(after)
	if r == 0x200D && pictograph(prev) && pictograph(next) {
		return true
	}
	if !unicode.In(baseRune(before), joiningScripts...) {
		return false
	}
	// At the end of a word only a vowel sign or virama calls for one.
	return unicode.In(next, joiningScripts...) || unicode.Is(unicode.Mn, prev)
}

func pictograph(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r >= 0x2300 && r <= 0x2BFF || r == 0xFE0F
}

// inFlag reports whether the tag character r belongs to a flag emoji: a black
// flag, tags, and the closing tag.
func inFlag(r rune, before, after string) bool {
	head := strings.TrimRightFunc(before, isTag)
	flag, _ := utf8.DecodeLastRuneInString(head)
	if flag != 0x1F3F4 {
		return false
	}
	return r == 0xE007F || strings.HasPrefix(strings.TrimLeftFunc(after, func(t rune) bool { return isTag(t) && t != 0xE007F }), "\U000E007F")
}

func rtl(r rune) bool {
	return unicode.In(r, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana, unicode.Nko, unicode.Adlam)
}

func lastLetter(s string) rune {
	if i := strings.LastIndexFunc(s, unicode.IsLetter); i >= 0 {
		r, _ := utf8.DecodeRuneInString(s[i:])
		return r
	}
	return 0
}

func firstLetter(s string) rune {
	if i := strings.IndexFunc(s, unicode.IsLetter); i >= 0 {
		r, _ := utf8.DecodeRuneInString(s[i:])
		return r
	}
	return 0
}

// SanitizeValue is SanitizeTerminal for a value such as a name or an ID, where
// a tab is one more character that would go unseen. Code text keeps to
// SanitizeTerminal, as a tab there is only layout.
func SanitizeValue(s string) string {
	if !DropHidden && strings.ContainsRune(s, '\t') {
		s = strings.ReplaceAll(s, "\t", "<U+0009>")
	}
	return SanitizeTerminal(s)
}

// MarkTyped is text as an input holds it when it stands between before and
// after: its hidden characters as marks, every other character untouched. A
// joiner typed at the very end is left for the letter that follows it.
func MarkTyped(before, text, after string) string {
	var b strings.Builder
	whole := before + text + after
	for i, r := range text {
		if !markable(r) {
			b.WriteRune(r)
			continue
		}
		at := len(before) + i
		head, tail := whole[:at], whole[at+utf8.RuneLen(r):]
		waiting := tail == "" && (r == 0x200C || r == 0x200D) && unicode.In(baseRune(head), joiningScripts...)
		if !waiting && (r == '\t' || hidden(r, head, tail)) {
			writeMark(&b, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HasHidden reports whether s holds a character drawn as a mark in a value.
func HasHidden(s string) bool {
	for i, r := range s {
		if r == '\t' || hidden(r, s[:i], s[i+utf8.RuneLen(r):]) {
			return true
		}
	}
	return false
}

var markPattern = regexp.MustCompile(`<U\+[0-9A-F]{4,6}>`)

// Unmark turns the marks written for hidden characters back into them, for text
// that was drawn in an input and is now read back. Anything else, a mark for an
// ordinary character included, stays as typed. A mark that the text itself spells
// out is not told apart from one. It cannot be escaped where marks are written: a
// line is often cleaned again after its values were, and that would escape every
// real mark in it.
func Unmark(s string) string {
	return markPattern.ReplaceAllStringFunc(s, func(m string) string {
		if r, ok := markRune(m); ok {
			return string(r)
		}
		return m
	})
}

func markRune(m string) (rune, bool) {
	n, err := strconv.ParseInt(m[3:len(m)-1], 16, 32)
	r := rune(n)
	return r, err == nil && markable(r)
}

var markAtEnd = regexp.MustCompile(markPattern.String() + `$`)

// MarkBefore is the length of the mark s ends with, or 0.
func MarkBefore(s string) int {
	m := markAtEnd.FindString(s)
	if m == "" {
		return 0
	}
	if _, ok := markRune(m); !ok {
		return 0
	}
	return len(m)
}

// MarkSpan is the mark of s that rune offset at falls strictly inside, as rune
// offsets; ok is false when at is between characters.
func MarkSpan(s string, at int) (start, end int, ok bool) {
	for _, loc := range markPattern.FindAllStringIndex(s, -1) {
		start = utf8.RuneCountInString(s[:loc[0]])
		end = start + loc[1] - loc[0]
		if _, is := markRune(s[loc[0]:loc[1]]); is && at > start && at < end {
			return start, end, true
		}
	}
	return 0, 0, false
}

// MarkAfter is the length of the mark s starts with, or 0.
func MarkAfter(s string) int {
	loc := markPattern.FindStringIndex(s)
	if loc == nil || loc[0] != 0 {
		return 0
	}
	if _, ok := markRune(s[:loc[1]]); !ok {
		return 0
	}
	return loc[1]
}
