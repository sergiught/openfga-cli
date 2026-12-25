package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// "a Add" stands in the heading, so the status row does not say it again.
func TestAKeyOnAHeadingButtonIsNotRepeated(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(150, 42)
	rows := strings.Split(h.view(), "\n")
	// The button draws no key, so the status row is the one place naming it.
	head := plain(strings.Join(rows[:4], "\n"))
	assert.Contains(t, head, "Add")
	assert.NotContains(t, head, "a add")
	assert.Equal(t, 1, strings.Count(plain(rows[len(rows)-1]), "a add"))
	h.w.dirty = true
	rows = strings.Split(h.view(), "\n")
	assert.Contains(t, rows[len(rows)-1], "ctrl+s save")
}

// ↵ picks the palette's row, not the rule the heading behind it can open.
func TestThePaletteNamesEnterOverAHeadingButton(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(150, 42)
	h.press("1")
	h.press("ctrl+k")
	rows := strings.Split(h.view(), "\n")
	assert.Contains(t, rows[len(rows)-1], "↵ run")
}

// A heading offers one thing, the pane's main action, and it is its key.
func TestEveryPaneHasOneMainButtonInItsHeading(t *testing.T) {
	for _, pane := range []string{"1", "2", "3", "4"} {
		t.Run(pane, func(t *testing.T) {
			// Apply has nothing to offer without a store.
			open := func() *wsHarness {
				h := applyWs(t, twoRules, &fakeStore{})
				h.resize(150, 42)
				h.press(pane)
				h.view()
				return h
			}
			typed, pressed := open(), open()
			var drawn []string
			for _, a := range pressed.w.paneActions() {
				if _, ok := pressed.w.sh.Regions().Find(titleRegion + a.key); ok {
					drawn = append(drawn, a.key)
				}
			}
			require.Len(t, drawn, 1, pressed.view())
			buttons := pressed.w.titleButtons()
			require.Len(t, buttons, 1)
			assert.True(t, buttons[0].Main)

			typed.send(hintKey(drawn[0]))
			pressed.clickID(titleRegion + drawn[0])
			assert.Equal(t, screen(typed), screen(pressed), "%s from its button", drawn[0])
		})
	}
}
