package playground

import (
	"slices"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
)

// The keys are what ? is opened for: the section's first, then those that work
// anywhere, then what the view is for and what the words mean.
func TestHelpPutsTheKeysBeforeTheProse(t *testing.T) {
	help := unwrapped(inPanelOf(t, secTuples, 110).helpBody())
	at := func(s string) int {
		i := strings.Index(help, s)
		require.GreaterOrEqual(t, i, 0, "%q in %s", s, help)
		return i
	}
	require.True(t, strings.HasPrefix(help, "TUPLES "), help)
	assert.Less(t, at("filter the loaded rows"), at("GLOBAL"))
	assert.Less(t, at("GLOBAL"), at("A tuple is one fact"))
	assert.Less(t, at("A tuple is one fact"), at("WORDS"))
}

// The smallest screen the program draws in full opens ? on keys.
func TestHelpShowsKeysOnTheFirstSmallScreen(t *testing.T) {
	m := sized(t, inPanelOf(t, secTuples, 60), 60, 16)
	m.helpOpen = true
	screen := unwrapped(m.viewString())
	front, _ := m.helpRows()
	require.NotEmpty(t, front)
	assert.Contains(t, screen, front[0][0]+" "+front[0][1][:min(10, len(front[0][1]))])
	assert.NotContains(t, screen, "A tuple is one fact")
}

// A wide window puts the section's keys in two columns, as it does the others.
func TestHelpSectionKeysTakeTwoColumns(t *testing.T) {
	m := sized(t, inPanelOf(t, secTuples, 141), 141, 38)
	front, _ := m.helpRows()
	require.Greater(t, len(front), 3)
	keys, _, _ := strings.Cut(ansi.Strip(m.helpBody()), "GLOBAL")
	first := strings.Split(keys, "\n")[1]
	assert.Contains(t, first, front[0][0])
	assert.Contains(t, first, front[(len(front)+1)/2][0])
	w, _ := m.sh.WideDialogSize()
	for _, l := range strings.Split(keys, "\n") {
		assert.LessOrEqual(t, lipgloss.Width(l), w, l)
	}
}

// "test" and "workspace" are used on screen, so ? says what they are.
func TestHelpSaysWhatATestAndAWorkspaceAre(t *testing.T) {
	_, words, ok := strings.Cut(unwrapped(helpModel(141, 38, secTuples).helpBody()), "WORDS ")
	require.True(t, ok)
	for _, w := range []string{
		"assertion a check with the answer you expect, kept on the server, with this model version",
		"test A question with its expected answer, kept in a file. Runs on its own tuples, without a server.",
		"workspace A folder with an ofga.yaml: the model and its tests.",
	} {
		assert.Contains(t, words, w)
	}
}

// J scrolls down and K up: each row of the palette names its own.
func TestPaletteNamesOneKeyForEachWayToScroll(t *testing.T) {
	a := actionsOf(secAPILogs)
	for name, key := range map[string]string{"Scroll the details down": "J", "Scroll the details up": "K"} {
		i := slices.IndexFunc(a, func(a action) bool { return a.name == name })
		require.GreaterOrEqual(t, i, 0, name)
		assert.Equal(t, key, actionRow(secAPILogs, a[i], "Do").keyHint, name)
		if key == "J" { // the status row still names both at once
			assert.Equal(t, "J/K scroll", a[i].hint())
		}
	}
}

// The Add button in the heading is enough: the status row does not repeat it.
func TestStatusRowLeavesAddToItsButton(t *testing.T) {
	for _, sec := range []section{secProfiles, secStores, secTuples, secAssertions} {
		for _, size := range [][2]int{{141, 38}, {80, 24}, {60, 16}} {
			m := sized(t, inPanelOf(t, sec, size[0]), size[0], size[1])
			m.storeID, m.assertionsLoaded = "s1", true
			screen := strings.Split(ansi.Strip(m.viewString()), "\n")
			assert.NotContains(t, screen[len(screen)-1], "a add", "%s %v", sectionNames[sec], size)
			assert.Contains(t, strings.Join(screen[:4], "\n"), "Add", "%s %v", sectionNames[sec], size)
		}
	}
}

// The first message says to press the keys it names, and colours them as the
// status row does.
func TestFirstMessageShowsItsKeys(t *testing.T) {
	m := hinted(t, 141, 38, SandboxOptions{}, storesCalled("a", "b", "c"))
	assert.Equal(t, "Sandbox with 3 sample stores. Press 3 to see the model, 6 to ask a question, ? for help.", chipWords(t, m))
	on, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(style.Primary).Render("x"), "x")
	chip := m.toasts.View()
	for _, key := range []string{"3", "6", "?"} {
		assert.Contains(t, chip, on+key, key)
	}
	// The count of stores is not a key.
	assert.Equal(t, 1, strings.Count(chip, on+"3"))
}

func TestSelectAStoreIsSaidOneWay(t *testing.T) {
	const want = "Select a store first (press 2)."
	m := newTestModel().(Model)
	m.storeID = ""
	m.sayNoStore()
	assert.Equal(t, want, m.status)
	assert.Equal(t, want, ansi.Strip(m.tupleEmptyBody()))
}

func TestTooSmallNoteIsSaidOneWay(t *testing.T) {
	m := sized(t, newTestModel().(Model), 39, 9)
	assert.Equal(t, "Terminal too small. It needs 40x10.", unwrapped(m.viewString()))
}
