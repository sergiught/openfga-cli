package style

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/theme"
)

// A colour that is not one, with a part that does not fit a byte, is not guessed
// at: the sequence stays as it was written.
func TestRecedeLeavesAColourOutOfRangeAsItWas(t *testing.T) {
	useTheme(t, theme.Default().Name)
	for _, seq := range []string{"\x1b[38;2;256;0;0m", "\x1b[1;48;2;0;999;0m", "\x1b[38;2;0;0;-1m"} {
		assert.Contains(t, Recede(seq+"text", 1), seq+"text")
	}
}
