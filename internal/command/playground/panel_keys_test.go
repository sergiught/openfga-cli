package playground

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// While the panel has the keys, the footer says how to get back to the list.
func TestAFocusedPanelNamesTheWayBack(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {110, 32}} {
		for _, sec := range []section{secProfiles, secStores, secTuples, secChanges, secAssertions, secTestResults} {
			configtest.Isolate(t)
			m := onSectionAt(t, sec, size[0], size[1])
			wbSeedDocuments(&m)
			if sec == secTestResults {
				m = press(t, m, "v")
			}
			m = press(t, m, "tab")
			if !m.panelFocused() {
				continue // this section has no panel at this size
			}
			keys := m.statusKeys()
			assert.Contains(t, keys, "esc list", "%s %v", sectionNames[sec], size)
			assert.Contains(t, strings.Split(seen(m), "\n")[size[1]-1], "esc list", "%s %v", sectionNames[sec], size)
			assert.Len(t, slices.DeleteFunc(keys, func(k string) bool { return !strings.HasPrefix(k, "esc ") }), 1,
				"%s %v: one esc", sectionNames[sec], size)
		}
	}
}

// A panel with all of it in view has nothing to scroll, so up and down move the
// list beside it, as in a narrow window.
func TestArrowsMoveTheListBesideAPanelThatCannotScroll(t *testing.T) {
	for _, keys := range [][2]string{{"down", "up"}, {"j", "k"}} {
		m := press(t, narrowTuplesModel(t, 150), "tab")
		first, _ := m.selectedTuple()
		require.True(t, m.panelFocused())
		require.Zero(t, m.sh.PanelMaxScroll(m.sidePanel()), "setup: all of the panel in view")

		m = press(t, m, keys[0])
		second, _ := m.selectedTuple()
		assert.NotEqual(t, first, second, "%s moves the list", keys[0])
		assert.True(t, m.panelFocused(), "%s leaves the keys where they are", keys[0])
		m = press(t, m, keys[1])
		back, _ := m.selectedTuple()
		assert.Equal(t, first, back, "%s moves it back", keys[1])
	}
}

// The keys that go to the ends and by pages move that list too.
func TestEndAndPageKeysMoveTheListBesideAPanelThatCannotScroll(t *testing.T) {
	var tuples []openfga.Tuple
	for i := range 80 {
		tuples = append(tuples, openfga.Tuple{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:" + strconv.Itoa(i)}})
	}
	for _, keys := range [][2]string{{"end", "home"}, {"G", "g"}, {"pgdown", "pgup"}} {
		tm, _ := narrowTuplesModel(t, 150).Update(tuplesLoadedMsg{tuples: tuples})
		m := press(t, tm.(Model), "tab")
		first, _ := m.selectedTuple()
		require.Zero(t, m.sh.PanelMaxScroll(m.sidePanel()), "setup: all of the panel in view")

		m = press(t, m, keys[0])
		moved, _ := m.selectedTuple()
		assert.NotEqual(t, first, moved, "%s moves the list", keys[0])
		assert.True(t, m.panelFocused(), "%s leaves the keys where they are", keys[0])
		m = press(t, m, keys[1])
		back, _ := m.selectedTuple()
		assert.Equal(t, first, back, "%s moves it back", keys[1])
	}
}

// A panel that does scroll keeps the arrows.
func TestArrowsScrollAPanelThatCan(t *testing.T) {
	m := narrowTuplesModel(t, 150)
	m = press(t, sized(t, m, 150, 11), "tab")
	require.True(t, m.panelFocused())
	require.Positive(t, m.sh.PanelMaxScroll(m.sidePanel()), "setup: more than the panel shows")

	first, _ := m.selectedTuple()
	m = press(t, m, "down")
	after, _ := m.selectedTuple()
	assert.Equal(t, first, after)
	assert.Equal(t, 1, m.panelOff)
}

// The first screen names ctrl+k once, in the command bar's corner.
func TestTheFirstScreenNamesThePaletteOnce(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}, {40, 12}} {
		m := playground(t, size[0], size[1])
		assert.Equal(t, 1, strings.Count(seen(m), "ctrl+k"), "%v\n%s", size, seen(m))
	}
}
