package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHalfPageUpPassesAStartHeading(t *testing.T) {
	files := map[string]string{"recent.yaml": miniMapping}
	for i := range 40 {
		files[fmt.Sprintf("found%02d.yaml", i)] = miniMapping
	}
	h := newStartHarness(t, files)
	require.NoError(t, rememberRecent(h.rec, h.dir+"/recent.yaml"))
	h.s = newStartScreen(t.Context(), Options{Dir: h.dir, RecentFile: h.rec})
	h.send(tea.WindowSizeMsg{Width: 120, Height: 40})

	h.view() // the list is sized as it is drawn
	l := h.s.st.items[0].(*start).list
	heading := -1
	for i := range l.Model.Items() {
		l.Model.Select(i)
		if got, _ := l.Selected(); got.Heading && got.TitleText != "" && i > 1 {
			heading = i
			break
		}
	}
	require.Positive(t, heading)
	up := tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	l.Model.Select(30)
	h.send(up)
	half := 30 - l.Model.Index()
	require.Greater(t, half, 1)
	l.Model.Select(heading + half)
	h.send(up)
	assert.Less(t, l.Model.Index(), heading)
}

func TestHelpNamesHalfPages(t *testing.T) {
	h := newStartHarness(t, map[string]string{"a.yaml": miniMapping})
	assert.Contains(t, plain(h.s.helpBody(60, 30)), "ctrl+d/u")

	w := newWsHarness(t, opened{path: t.TempDir() + "/mapping.yaml", doc: &mapping.Document{}}, Options{})
	assert.Contains(t, plain(w.w.helpBody(100, 200)), "ctrl+d / ctrl+u")
}
