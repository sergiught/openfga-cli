package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// One form in every program, wrapped on words in a narrow window.
func TestTheSmallWindowNoteSaysTheSizeItNeeds(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(40, 10)
	assert.Equal(t, "Terminal too small. It needs 60x16.", strings.Join(strings.Fields(plain(h.view())), " "))
}
