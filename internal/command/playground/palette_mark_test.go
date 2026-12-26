package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPaletteDoesNotMatchTheCurrentMark(t *testing.T) {
	for _, words := range []string{"current", "doc"} {
		m := searching(t, newTestModel().(Model), words)
		for _, c := range m.paletteRows() {
			assert.NotContains(t, c.title, currentMark(), words)
		}
	}
}
