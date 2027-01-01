package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// On the narrow rail a tick beside Tests' count reads as "all passed".
func TestTheRailPutsNoTickBesideTheTestsCount(t *testing.T) {
	was := icons.Current()
	icons.Apply(icons.ModeUnicode)
	t.Cleanup(func() { icons.Apply(was) })
	h := loadedWs(t, explainSrc)
	h.resize(80, 24)
	view := ansi.Strip(h.w.View())
	assert.Contains(t, view, "3 "+icons.I().Assert)
	assert.NotContains(t, view, "3 "+icons.I().Check)
}
