package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKeyTokenNamesTheArrowsAndBackspace(t *testing.T) {
	for hint, want := range map[string]string{"← back to the card": "left", "→ look inside": "right", "⌫ back": "backspace", "→ scroll": ""} {
		assert.Equal(t, want, KeyToken(hint), "%q", hint)
	}
}
