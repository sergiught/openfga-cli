package style_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/style"
)

func TestLookAlikesAreMarked(t *testing.T) {
	for _, r := range []rune{0x200C, 0x200D, 0x200E, 0x200F, 0x2060, 0x00AD, 0x034F, 0x061C, 0x3164, 0xE0061} {
		for _, in := range []string{"user:an" + string(r) + "ne", "user:anne" + string(r)} {
			got := style.SanitizeTerminal(in)
			assert.Containsf(t, got, "<U+", "%q", in)
			assert.Equalf(t, in, style.Unmark(got), "%q", in)
		}
	}
	assert.Equal(t, "user:an<U+0009>ne", style.SanitizeValue("user:an\tne"))
	assert.Equal(t, "ab", style.SanitizeTerminal("a\tb"), "code text is not a value")
}

// Spaces and blanks that pass for a plain space, or for nothing at all.
func TestOddSpacesAndBlanksAreMarked(t *testing.T) {
	runes := []rune{0x00A0, 0x202F, 0x205F, 0x3000, 0x2028, 0x2029, 0x2800}
	for r := rune(0x2000); r <= 0x200A; r++ {
		runes = append(runes, r)
	}
	for r := rune(0x206A); r <= 0x206F; r++ {
		runes = append(runes, r)
	}
	// A variation selector after a letter selects nothing.
	runes = append(runes, 0xFE0E, 0xFE0F)
	for _, r := range runes {
		in := "user:an" + string(r) + "ne"
		got := style.SanitizeValue(in)
		assert.Containsf(t, got, "<U+", "%q", in)
		assert.Equalf(t, in, style.Unmark(got), "%q", in)
	}
}

// Every character Unicode says is not drawn, not a list of the known ones.
func TestEveryUnseenCharacterIsMarkedInAName(t *testing.T) {
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		if !unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) ||
			unicode.Is(unicode.Prepended_Concatenation_Mark, r) { // drawn, around the digits after it
			continue
		}
		in := "user:an" + string(r) + "ne"
		got := style.SanitizeValue(in)
		if want := fmt.Sprintf("user:an<U+%04X>ne", r); got != want || style.Unmark(got) != in || style.MarkTyped("", in, "") != want {
			t.Fatalf("%q is drawn as %q, want %q", in, got, want)
		}
	}
}

// Each character is judged by what is around it, which must not mean reading the
// whole text again for each.
func TestALongRunIsCleanedInLinearTime(t *testing.T) {
	took := func(clean func(string) string, in string) time.Duration {
		start := time.Now()
		clean(in)
		return time.Since(start)
	}
	for _, r := range []rune{0x200E, 0x034F, 0x200D, 0xFE0F, 0xE0061} {
		short, long := strings.Repeat(string(r), 1_000), strings.Repeat(string(r), 16_000)
		for name, clean := range map[string]func(string) string{
			"SanitizeTerminal":        style.SanitizeTerminal,
			"SanitizeTerminalKeepSGR": style.SanitizeTerminalKeepSGR,
			"MarkTyped":               func(s string) string { return style.MarkTyped("", s, "") },
		} {
			// 16 times the text takes about 16 times as long, on any machine. Reading
			// it all for each character would take 256 times as long.
			var growth time.Duration
			for range 3 { // a busy machine can be late once
				if growth = took(clean, long) / max(took(clean, short), 1); growth <= 64 {
					break
				}
			}
			if growth > 64 {
				t.Errorf("%s of 16 times as many %U took %d times as long", name, r, growth)
			}
		}
	}
}

// A selector picks a form of the one letter before it.
func TestASecondSelectorIsMarked(t *testing.T) {
	for in, want := range map[string]string{
		"葛\U000E0100\U000E0101": "葛\U000E0100<U+E0101>",
		"ᠠ\u180b\u180c":         "ᠠ\u180b<U+180C>",
		"\ufe00山":               "<U+FE00>山",
	} {
		assert.Equalf(t, want, style.SanitizeValue(in), "%q", in)
	}
}

func TestRealWritingStaysAsItIs(t *testing.T) {
	for _, s := range []string{
		"مَرْحَبًا بالعالم",
		"क्\u200dषत्रिय हिन्दी",
		"می\u200cروم",
		"👨\u200d👩\u200d👧 ❤️\u200d🔥 👩🏽\u200d💻",
		"🏴\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F",
		"abc \u200fשלום\u200e",
		"caf\u00e9 cafe\u0301",
		"葛\U000E0100城 山\ufe00 ≨\ufe00 ᠠ\u180bᠡ က\ufe00",
		"❤️ ⚠️ ©️ ℹ️ ‼️ ↔️ 1️⃣ #️⃣ 🏳️\u200d🌈",
	} {
		assert.Equalf(t, s, style.SanitizeValue(s), "%q", s)
	}
}

func TestPlainTextIsLeftAsItWas(t *testing.T) {
	style.DropHidden = true
	t.Cleanup(func() { style.DropHidden = false })
	// The old rule: overrides, U+200B and U+FEFF go, everything else stays.
	assert.Equal(t, "ab\u200dc\u2060d\u00adef", style.SanitizeValue("a\u200bb\u200dc\u2060d\u00ade\u202ef\t"))
	assert.Equal(t, "ab\u200d", style.SanitizeTerminalKeepSGR("a\ufeffb\u200d"))
}

// Without U+20E3 after it, a selector after a digit, # or * selects nothing that
// can be told from the bare character.
func TestASelectorOutsideAKeycapIsMarked(t *testing.T) {
	for _, in := range []string{"user:1\ufe0f", "user:#\ufe0fx", "user:*\ufe0e"} {
		got := style.SanitizeValue(in)
		assert.Containsf(t, got, "<U+FE0", "%q", in)
		assert.Equalf(t, in, style.Unmark(got), "%q", in)
	}
	assert.Equal(t, "1\ufe0f\u20e3 *\ufe0f\u20e3", style.SanitizeValue("1\ufe0f\u20e3 *\ufe0f\u20e3"))
}
