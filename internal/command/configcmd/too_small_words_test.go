package configcmd

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

// One form in every program, wrapped on words in a narrow window.
func TestTheSmallWindowNoteSaysTheSizeItNeeds(t *testing.T) {
	m := &wizardModel{width: 40, height: 10}
	assert.Equal(t, "Terminal too small. It needs 44x16.", strings.Join(strings.Fields(ansi.Strip(m.viewString())), " "))
}
