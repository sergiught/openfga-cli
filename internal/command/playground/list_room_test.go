package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// longName is 42 cells: enough to push every other column off a wide list.
const longName = "quarterly-access-review-of-the-whole-group"

// screenLine is the line of the screen that has text on it.
func screenLine(screen, text string) string {
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func storesNamed(t *testing.T, names ...string) Model {
	t.Helper()
	configtest.Isolate(t)
	m := sectionOf(sizedModel(t, 150, 42), secStores)
	m.stores = nil
	for i, n := range names {
		m.stores = append(m.stores, openfga.Store{ID: "01ARZ3NDEKTSV4RRFFQ69G5FA" + string(rune('A'+i)), Name: n})
	}
	m.storesLoaded = true
	m.populateStores()
	return sized(t, m, 150, 42)
}

func TestOneLongStoreNameLeavesTheOtherColumns(t *testing.T) {
	// Short names keep their width and every column.
	m := storesNamed(t, "demo")
	assert.Contains(t, seen(m), "Created")

	m = storesNamed(t, longName+longName, "demo")
	screen := seen(m)
	assert.Contains(t, screen, "Created")
	assert.Regexp(t, `quarterly-[a-z-]*…[a-z-]* +01ARZ3`, screen)
}

func TestOneLongProfileNameLeavesTheOtherColumns(t *testing.T) {
	configtest.Isolate(t)
	m := sectionOf(sizedModel(t, 150, 42), secProfiles)
	m.ephemeralProfile, m.ephemeralEndpoint = longName+longName, "http://localhost:8080"
	m.populateProfiles()
	screen := seen(sized(t, m, 150, 42))
	for _, column := range []string{"API URL", "Sign-in", "Store"} {
		assert.Contains(t, screen, column)
	}
}

// The open store is marked with a sign, not a colour, and the panel says so.
func TestTheOpenStoreIsMarked(t *testing.T) {
	for mode, sign := range map[icons.Mode]string{icons.ModeNerdFont: "●", icons.ModeOff: ">"} {
		was := icons.Current()
		icons.Apply(mode)
		t.Cleanup(func() { icons.Apply(was) })

		m := storesNamed(t, "first", "second")
		assert.NotContains(t, seen(m), "in use")
		m.selectStore(m.stores[1])
		m = feed(t, sectionOf(m, secStores), tea.WindowSizeMsg{Width: 150, Height: 42})
		m.storesList.SelectID(m.stores[1].ID)
		screen := seen(m)
		assert.Contains(t, screenLine(screen, "second  "), sign+"  second")
		assert.NotContains(t, screenLine(screen, "first  "), sign)
		assert.Contains(t, screen, "in use")
	}
}

// The line that says how to get past an empty filter is never cut short: it is
// worded to fit.
func TestTheNoMatchesHintIsNeverCutInTheMiddle(t *testing.T) {
	configtest.Isolate(t)
	for _, w := range []int{150, 110, 80, 60, 44} {
		m := sectionOf(sizedModel(t, w, 24), secTuples)
		m.tuples, m.tuplesLoaded = nil, true
		m.populateTuples()
		m.tupleFilters.request(tupleFilter{Object: "repo:openfga"})
		m.tupleFilters.applied = tupleFilter{Object: "repo:openfga"}
		line := screenLine(seen(sized(t, m, w, 24)), "No matches")
		assert.NotEmpty(t, line, "width %d", w)
		assert.NotContains(t, line, "…", "width %d", w)
		if strings.Contains(line, "f edits or clears") {
			assert.Contains(t, line, "server filter", "width %d", w)
		}
		if strings.Contains(line, "— f") {
			assert.Contains(t, line, "the filter", "width %d", w)
		}
	}
}

// "v" says what it does, and is still found by the words it had.
func TestTheSidePanelKeySaysWhatItHides(t *testing.T) {
	m := storesNamed(t, "demo")
	m.width, m.height = 150, 42
	for _, want := range []string{"v hide details", "v show details"} {
		var words string
		for _, a := range m.actions() {
			if a.key == "v" && a.label != "" {
				words = a.words
				assert.Equal(t, want, a.hint())
				assert.Contains(t, a.name, "the details")
			}
		}
		for _, w := range []string{"compact", "narrow", "detail"} {
			assert.Contains(t, words, w, want)
		}
		m = feed(t, m, key("v"))
	}
}
