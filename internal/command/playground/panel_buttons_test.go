package playground

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// offered are the hints of the status row and of the panel's buttons in view.
func offered(m Model) []string {
	keys := m.statusKeys()
	if m.buttonsInView() {
		for _, a := range m.actionsAt(inPanel) {
			keys = append(keys, a.hint())
		}
	}
	return append(keys, bodyHints(m)...)
}

// bodyHints are the hints of the buttons the section draws in its body.
func bodyHints(m Model) []string {
	if m.section != secQuery || m.storeID == "" || m.overlayOpen() {
		return nil
	}
	w, _ := m.sh.MainSize()
	_, shown := m.bodyButtons(w)
	var out []string
	for _, a := range m.actionsAt(inBody) {
		if slices.Contains(shown, a.name) {
			out = append(out, a.hint())
		}
	}
	return out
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
				if !strings.HasPrefix(id, "nav:") && clickID(t, at(), id).panelShown() {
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
		assert.Contains(t, wide.statusKeys(), "v hide panel", sectionNames[sec])
		assert.Contains(t, press(t, wide, "v").statusKeys(), "v show panel", sectionNames[sec])
		narrow := seeded(t, sec, 80, 24)
		_, ok := paletteRow(narrow, "Hide the side panel")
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

func TestThePanelButtonsWorkWithTheFocusOnTheSidebar(t *testing.T) {
	cl, writes := writesSent(t)
	pressed := 0
	for _, sec := range []section{secProfiles, secStores, secTuples, secAssertions, secTestResults} {
		at := func(focus shell.Focus) Model {
			m := seeded(t, sec, 150, 42)
			m.client = cl
			if sec == secProfiles { // the active profile cannot be deleted
				m.cli.Config.Set("alpha", config.Profile{APIURL: "https://alpha.example"})
				m.populateProfiles()
				m.profilesList.SelectID("alpha")
			}
			m.focus = shell.FocusPanel
			m.wb.verbose = true // Tests shows its panel only then
			require.NotNil(t, m.sidePanel(), sectionNames[sec])
			m.focus = focus
			seen(m)
			return m
		}
		actions := at(shell.FocusSidebar).actionsAt(inPanel)
		require.NotEmpty(t, actions, sectionNames[sec])
		for _, a := range actions {
			name := sectionNames[sec] + " " + a.name
			want := press(t, at(shell.FocusPanel), a.key)
			got := clickID(t, at(shell.FocusSidebar), cmp.Or(a.button().ID, "key:"+a.key))
			assert.Equal(t, seen(want), seen(got), name)
			if a.danger {
				assert.NotNil(t, got.confirm, name)
			}
			pressed++
		}
	}
	assert.GreaterOrEqual(t, pressed, 15)
	assert.Empty(t, writes())
}

func TestReloadAndViewAreOfferedWhereTheyWork(t *testing.T) {
	empty := seeded(t, secAssertions, 150, 42)
	empty.assertions, empty.assertOrder = nil, nil
	empty.populateAssertions()
	require.True(t, empty.assertionsLoaded)
	assert.Contains(t, empty.statusKeys(), "r reload")

	review := seeded(t, secModel, 150, 42)
	require.NotEqual(t, optNone, review.opt.view)
	assert.Contains(t, review.statusKeys(), "v graph view")
	after := press(t, review, "v")
	assert.Equal(t, optNone, after.opt.view)
}
