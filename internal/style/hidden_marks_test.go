package style_test

import (
	"testing"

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

func TestRealWritingStaysAsItIs(t *testing.T) {
	for _, s := range []string{
		"مَرْحَبًا بالعالم",
		"क्\u200dषत्रिय हिन्दी",
		"می\u200cروم",
		"👨\u200d👩\u200d👧 ❤️\u200d🔥 👩🏽\u200d💻",
		"🏴\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F",
		"abc \u200fשלום\u200e",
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
