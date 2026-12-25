package playground

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
)

// offered are the hints of the status row and of the panel's buttons in view.
func offered(m Model) []string {
	keys := m.statusKeys()
	if m.buttonsInView() {
		for _, a := range m.actionsAt(inPanel) {
			keys = append(keys, a.hint())
		}
	}
	return keys
}

// seeded is one model with something in every section, opened at sec.
func seeded(t *testing.T, sec section, w, h int) Model {
	t.Helper()
	m := sized(t, playground(t, 150, 42), 150, 42)
	wbSeedDocuments(&m)
	m = withWork(t, m)
	if sec == secModel { // only the review has a panel
		m.modelDSL = referenceDSL(t)
		m = press(t, clickID(t, m, nav(sec)), "o")
		return sized(t, m, w, h)
	}
	return sized(t, clickID(t, m, nav(sec)), w, h)
}

var reopenSizes = [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}}

func TestAHiddenPanelCanBePressedBackOpen(t *testing.T) {
	hidden := 0
	for _, size := range reopenSizes {
		for sec := range section(len(sectionNames)) {
			at := func() Model {
				m := seeded(t, sec, size[0], size[1])
				if !m.splitNarrow() && m.hasDetail() && !m.panelShut() && sec != secModel && sec != secAPILogs {
					nm, _ := m.closePanel()
					m = nm.(Model)
				}
				return m
			}
			first := at()
			if !first.hasDetail() || first.panelShown() {
				continue
			}
			hidden++
			opened := false
			for _, id := range regionIDs(first) {
				if clickID(t, at(), id).panelShown() {
					opened = true
					break
				}
			}
			assert.True(t, opened, "%s at %v\n%s", sectionNames[sec], size, seen(first))
		}
	}
	assert.Greater(t, hidden, 10)
}

func TestThePanelHasItsSectionsButtons(t *testing.T) {
	for sec, want := range map[section][]string{
		secProfiles:    {"Switch", "Edit", "Delete"},
		secStores:      {"Open", "Copy ID", "Delete"},
		secTuples:      {"Check", "Copy", "Delete"},
		secAssertions:  {"Run", "Why", "Edit", "Delete"},
		secTestResults: {"Run file", "Edit", "Delete"},
	} {
		m := seeded(t, sec, 150, 42)
		if sec == secProfiles {
			m.cli.Config.Set("alpha", config.Profile{APIURL: "https://alpha.example"})
			m.populateProfiles()
			m.profilesList.SelectID("alpha")
		}
		if !m.panelShown() {
			m = press(t, m, "v")
		}
		var got []string
		for _, b := range m.sidePanel().Buttons {
			got = append(got, b.Label)
		}
		require.Equal(t, want, got, sectionNames[sec])
		require.True(t, m.buttonsInView(), "%s\n%s", sectionNames[sec], seen(m))
		for _, a := range m.actionsAt(inPanel) {
			assert.NotContains(t, m.statusKeys(), a.hint(), sectionNames[sec])
		}
		shut := press(t, m, "v")
		if !shut.panelShown() && shut.hasRow() {
			for _, a := range shut.actionsAt(inPanel) {
				assert.Contains(t, shut.statusKeys(), a.hint(), "%s with the panel away", sectionNames[sec])
			}
		}
	}
}

func TestVIsOfferedOnlyWhereItDoesSomething(t *testing.T) {
	for _, sec := range []section{secProfiles, secStores} {
		wide := seeded(t, sec, 150, 42)
		assert.Contains(t, wide.statusKeys(), "v compact", sectionNames[sec])
		assert.Contains(t, press(t, wide, "v").statusKeys(), "v detail", sectionNames[sec])
		narrow := seeded(t, sec, 80, 24)
		_, ok := paletteRow(narrow, "Compact view")
		assert.False(t, ok, sectionNames[sec])
	}
}

func TestTheNarrowReviewNamesTheWayToItsDetail(t *testing.T) {
	m := seeded(t, secModel, 80, 24)
	require.True(t, m.narrowList())
	assert.Contains(t, m.statusKeys(), "tab detail")
}

func TestLongPanelTextNamesTheKeysThatScrollIt(t *testing.T) {
	found := map[string]bool{}
	for _, size := range [][2]int{{150, 16}, {60, 10}} {
		m := press(t, seeded(t, secTuples, size[0], size[1]), "tab")
		p := m.sidePanel()
		require.NotNil(t, p, fmt.Sprint(size))
		if m.sh.PanelMaxScroll(p) == 0 {
			continue
		}
		want := "↑↓ scroll"
		if m.detailShown() {
			want = "pgup/pgdn scroll"
		}
		assert.Contains(t, m.statusKeys(), want, "%v\n%s", size, seen(m))
		found[want] = true
	}
	assert.Len(t, found, 2)
}
