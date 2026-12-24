package playground

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

func sized(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	return feed(t, m, tea.WindowSizeMsg{Width: w, Height: h})
}

func feed(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	nm, _ := m.Update(msg)
	return nm.(Model)
}

// playground is the test playground in a w by h window.
func playground(t *testing.T, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	return sized(t, newTestModel().(Model), w, h)
}

func seen(m Model) string { return ansi.Strip(m.View().Content) }

// regionIDs names everything that can be pressed or scrolled on the screen.
func regionIDs(m Model) []string {
	m.View()
	return m.sh.Regions().IDs()
}

// regionAt is the middle of the region id on the drawn screen.
func regionAt(t *testing.T, m Model, id string) (x, y int) {
	t.Helper()
	view := seen(m)
	r, ok := m.sh.Regions().Find(id)
	require.True(t, ok, "no %q among %v\n%s", id, m.sh.Regions().IDs(), view)
	return r.X + r.W/2, r.Y + r.H/2
}

func pressAt(t *testing.T, m Model, x, y int) Model {
	t.Helper()
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return feed(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// clickID presses the region id, as a new press and not the rest of a double
// click.
func clickID(t *testing.T, m Model, id string) Model {
	t.Helper()
	x, y := regionAt(t, m, id)
	m.guard = hit.Repeat{}
	return pressAt(t, m, x, y)
}

// wheelID turns the wheel over the region id: down for positive notches.
func wheelID(t *testing.T, m Model, id string, notches int) Model {
	t.Helper()
	x, y := regionAt(t, m, id)
	button := tea.MouseWheelDown
	if notches < 0 {
		button, notches = tea.MouseWheelUp, -notches
	}
	for range notches {
		m = feed(t, m, tea.MouseWheelMsg{X: x, Y: y, Button: button})
	}
	return m
}

// pressOutside presses beside the open dialog.
func pressOutside(t *testing.T, m Model) Model {
	t.Helper()
	m.View()
	m.guard = hit.Repeat{}
	require.False(t, m.sh.InDialog(1, 20))
	return pressAt(t, m, 1, 20)
}

func nav(s section) string { return "nav:" + strconv.Itoa(int(s)) }

func TestPressingANavRowOpensItsSection(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {90, 24}, {70, 24}} {
		m := playground(t, size[0], size[1])
		m = clickID(t, m, nav(secTuples))
		assert.Equal(t, secTuples, m.section, "at %v", size)
		assert.Equal(t, shell.FocusPanel, m.focus, "at %v", size)
	}
}

func TestSectionsAreReachableWhileAQueryIsTyped(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secQuery))
	m = press(t, m, "enter")
	require.True(t, m.editing)
	m = press(t, m, "z")

	m = clickID(t, m, nav(secTuples))
	require.Equal(t, secTuples, m.section)
	assert.False(t, m.editing)
	m = clickID(t, m, nav(secQuery))
	assert.Equal(t, "z", m.qform.Values()[0], "the fields are kept")
}

func TestAPressedActionLeavesTheFilterFirst(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	m = press(t, m, "/")
	m = press(t, m, "a")
	require.True(t, m.filterTyping())

	m = clickID(t, m, "bar")
	assert.True(t, m.paletteOpen)
	assert.False(t, m.filterTyping())
	assert.True(t, m.tuplesList.FilterApplied())
}

func TestEveryHintRegionSendsItsKey(t *testing.T) {
	var states []Model
	for _, size := range [][2]int{{150, 42}, {80, 24}, {48, 15}} {
		for s := range section(len(sectionNames)) {
			m := playground(t, size[0], size[1])
			m = clickID(t, sized(t, m, 150, 42), nav(s))
			m = sized(t, m, size[0], size[1])
			states = append(states, m)
			for _, k := range []string{"a", "e", "d", "n", "f", "/", "enter", "m", "o", "w"} {
				states = append(states, press(t, m, k))
			}
		}
		m := playground(t, size[0], size[1])
		states = append(states, press(t, m, "?"), press(t, m, "ctrl+k"))
	}
	seen := 0
	for _, m := range states {
		for _, id := range regionIDs(m) {
			tok, ok := strings.CutPrefix(id, "key:")
			if !ok {
				tok, ok = strings.CutPrefix(id, "type:")
			}
			if ok {
				seen++
				assert.Equal(t, tok, keyMsg(tok).String())
			}
		}
	}
	assert.Greater(t, seen, 100)
	for _, tok := range []string{"alt+enter", "ctrl+c", "ctrl+s", "shift+tab", "tab", "esc", "space", "enter", "y", "?", "/", ":"} {
		assert.Equal(t, tok, keyMsg(tok).String())
	}
}

func TestTheRestOfADoubleClickActsOnNothingNew(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, "bar")
	require.True(t, m.paletteOpen)
	x, y := regionAt(t, m, "row:palette:2")
	m = pressAt(t, m, x, y)
	require.False(t, m.paletteOpen)
	chosen := m.section

	m = pressAt(t, m, x, y)
	assert.Equal(t, chosen, m.section)
	assert.False(t, m.paletteOpen)
	assert.False(t, m.formDialogActive())
}

func TestASecondPressOnARowOpensIt(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secStores))
	x, y := regionAt(t, m, "row:stores:1")
	m = pressAt(t, m, x, y)
	assert.Equal(t, "store-1", m.storeID, "the first press only selects")
	m = pressAt(t, m, x, y)
	assert.Equal(t, "store-2", m.storeID)
}

func TestAFooterSaveAndAConfirmAnswerToAPress(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	m = press(t, m, "a")
	require.Equal(t, formWriteTuple, m.formKind)
	m.form.SetValues([]string{"user:zed", "viewer", "document:zed", "", ""})
	m = clickID(t, m, "type:ctrl+s")
	assert.Equal(t, formNone, m.formKind)

	m = press(t, m, "d")
	require.NotNil(t, m.confirm)
	m = clickID(t, m, "type:y")
	assert.Nil(t, m.confirm)
}

func TestAPressBesideATypedFormKeepsIt(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secStores))

	m = press(t, m, "a")
	m = pressOutside(t, m)
	assert.Equal(t, formNone, m.formKind, "an untouched form closes")

	m = press(t, m, "a")
	m = press(t, m, "x")
	m = pressOutside(t, m)
	require.Equal(t, formCreateStore, m.formKind)
	assert.Contains(t, seen(m), "esc discards what you typed")
}

func TestTheSidebarButtonRemembersTheChoiceInAWideWindow(t *testing.T) {
	m := playground(t, 150, 42)
	require.Equal(t, shell.SidebarOpen, m.sh.SidebarShown())
	m = clickID(t, m, "sidebar")
	assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())
	assert.Equal(t, "closed", m.cli.Config.SidebarMode())
	m = press(t, m, "ctrl+b")
	assert.Equal(t, shell.SidebarOpen, m.sh.SidebarShown())
	assert.Equal(t, "open", m.cli.Config.SidebarMode())
}

func TestTheSidebarOpensOverANarrowWindowUntilASectionIsChosen(t *testing.T) {
	m := playground(t, 70, 24)
	require.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())
	m = clickID(t, m, "sidebar")
	require.Equal(t, shell.SidebarOver, m.sh.SidebarShown())
	m = clickID(t, m, nav(secChanges))
	assert.Equal(t, secChanges, m.section)
	assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())

	m = press(t, m, "ctrl+b")
	m = press(t, m, "esc")
	assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())

	m = press(t, m, "ctrl+b")
	m = clickID(t, m, "do:sidebar-outside")
	assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())
	assert.Empty(t, m.cli.Config.SidebarMode(), "nothing is saved")
}

func TestLeavingAnEditedModelIsAskedAbout(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secModel))
	m = press(t, m, "e")
	require.True(t, m.editorOpen)
	m = clickID(t, m, nav(secTuples))
	require.False(t, m.editorOpen, "nothing was changed")

	m = clickID(t, m, nav(secModel))
	m = press(t, m, "e")
	m = press(t, m, "i")
	m = press(t, m, "x")
	m = clickID(t, m, nav(secTuples))
	require.NotNil(t, m.confirm)
	assert.True(t, m.editorOpen)
	m = clickID(t, m, "type:y")
	assert.False(t, m.editorOpen)
	assert.Equal(t, secTuples, m.section)
}

func TestMovesOverOneThingAreFilteredOut(t *testing.T) {
	m := playground(t, 150, 42)
	x, y := regionAt(t, m, nav(secTuples))
	passed := 0
	for i := range 1000 {
		msg := hit.Filter(m, tea.MouseMotionMsg{X: x + i%2, Y: y})
		if msg == nil {
			continue
		}
		passed++
		m = feed(t, m, msg)
	}
	assert.Equal(t, 1, passed)
	assert.Equal(t, nav(secTuples), m.hover)

	m = press(t, m, "j")
	assert.Empty(t, m.hover, "a key ends the hover")
}

func TestAPressedLogRowIsTheOneThatWasDrawn(t *testing.T) {
	configtest.Isolate(t)
	rec := apilog.NewRecorder(apiLogHistory)
	for _, p := range []string{"/first", "/second"} {
		e := sampleEntry()
		e.URL = "http://localhost:8080" + p
		rec.Add(e)
	}
	cl, _ := openfga.NewClient("http://localhost:8080")
	nm := newModel(context.Background(), cliApp(), cl, "store-1", "")
	nm.recorder = rec
	m := sized(t, nm, 150, 42)
	m = clickID(t, m, nav(secAPILogs))
	x, y := regionAt(t, m, "do:log:1")

	e := sampleEntry()
	e.URL = "http://localhost:8080/third"
	rec.Add(e)
	m.guard = hit.Repeat{}
	m = pressAt(t, m, x, y)

	entries, _ := rec.Since(0)
	assert.Contains(t, entries[len(entries)-1-m.apiLogSel].URL, "/first")
}

func TestAServerNameCannotPlantARegion(t *testing.T) {
	m := playground(t, 150, 42)
	m = feed(t, m, tuplesLoadedMsg{tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}},
		{Key: openfga.TupleKey{User: "a\x1b[1z", Relation: "owner", Object: "document:roadmap"}},
	}})
	m = clickID(t, m, nav(secTuples))
	m = clickID(t, m, "row:tuples:1")
	selected, ok := m.tuplesList.Selected()
	require.True(t, ok)
	assert.Contains(t, selected.ID+selected.Title(), "a")
	assert.Equal(t, 1, m.tuplesList.Model.Index())
}

func TestADialogCutsADragShort(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secModel))
	x, y := regionAt(t, m, "scroll:graph")
	r, _ := m.sh.Regions().Find("scroll:graph")
	m.guard = hit.Repeat{}
	m = feed(t, m, tea.MouseClickMsg{X: r.X + r.W - 1, Y: r.Y + r.H - 1, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	m = press(t, m, "?")
	assert.Nil(t, m.drag)
	m = feed(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	assert.True(t, m.helpOpen)
}

func cliApp() *cli.CLI { return cli.New(log.New(io.Discard), config.New(), "test") }

func TestAPressOnAFieldMovesTheTypingThere(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	m = press(t, m, "a")
	require.Equal(t, formWriteTuple, m.formKind)
	m = clickID(t, m, "field:form:2")
	m = press(t, m, "z")
	assert.Equal(t, "z", m.form.Values()[2])
}

func TestTheWheelMovesAListWithoutChoosing(t *testing.T) {
	m := playground(t, 150, 20)
	m = clickID(t, m, nav(secTuples))
	many := make([]openfga.Tuple, 60)
	for i := range many {
		many[i] = openfga.Tuple{Key: openfga.TupleKey{User: fmt.Sprintf("user:%02d", i), Relation: "viewer", Object: "doc:1"}}
	}
	m = feed(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: many})
	before, shown := m.tuplesList.Model.Index(), seen(m)

	m = wheelID(t, m, "list:tuples", 2)
	assert.Equal(t, before, m.tuplesList.Model.Index())
	assert.NotEqual(t, shown, seen(m))
}

// A sidebar that lay over the content gives the focus back when it is put away,
// so the panel keeps its keys and q does not quit from it.
func TestPuttingTheOpenSidebarAwayGivesTheFocusBack(t *testing.T) {
	ways := map[string]func(*testing.T, Model) Model{
		"press outside": func(t *testing.T, m Model) Model { return clickID(t, m, "do:sidebar-outside") },
		"esc":           func(t *testing.T, m Model) Model { return press(t, m, "esc") },
		"button":        func(t *testing.T, m Model) Model { return clickID(t, m, "sidebar") },
		"ctrl+b":        func(t *testing.T, m Model) Model { return press(t, m, "ctrl+b") },
	}
	for name, away := range ways {
		for _, focus := range []shell.Focus{shell.FocusPanel, shell.FocusSidebar} {
			m := playground(t, 90, 24)
			m = clickID(t, m, nav(secTuples))
			m.focus = focus
			m = clickID(t, m, "sidebar")
			require.Equal(t, shell.SidebarOver, m.sh.SidebarShown(), name)

			m = away(t, m)
			assert.NotEqual(t, shell.SidebarOver, m.sh.SidebarShown(), name)
			assert.Equal(t, focus, m.focus, name)
		}
	}
}

func TestAPressOnTheFilterFieldStartsTypingFromAnyFocus(t *testing.T) {
	for _, focus := range []shell.Focus{shell.FocusPanel, shell.FocusSidebar} {
		m := playground(t, 150, 42)
		m = clickID(t, m, nav(secTuples))
		m.focus = focus
		m = clickID(t, m, "key:/")
		require.True(t, m.filterTyping())
		m = press(t, m, "a")

		m = clickID(t, m, "key:/")
		assert.True(t, m.filterTyping())
		assert.Equal(t, "a", m.tuplesList.Model.FilterValue(), "the second press types nothing")
	}
}

func TestAPressElsewhereLeavesTheFilterAndKeepsIt(t *testing.T) {
	for _, id := range []string{"row:tuples:0", "list:tuples", "bar", nav(secStores), "crumb:store"} {
		m := playground(t, 150, 42)
		m = clickID(t, m, nav(secTuples))
		m = press(t, m, "/")
		m = press(t, m, "a")

		m = clickID(t, m, id)
		assert.False(t, m.filterTyping(), id)
		assert.True(t, m.tuplesList.FilterApplied(), id)
		assert.Equal(t, "a", m.tuplesList.Model.FilterValue(), id)
	}
}

func TestAStatusMessageNeverPushesOutTheMainHint(t *testing.T) {
	for _, width := range []int{40, 48, 60, 80, 100} {
		m := playground(t, width, 30)
		m = clickID(t, sized(t, m, 150, 30), nav(secTuples))
		m = sized(t, m, width, 30)
		acts, _ := m.footerActions()
		require.NotEmpty(t, acts)
		main := "key:" + shell.KeyToken(acts[0].Key+" "+acts[0].Label)
		quiet := regionIDs(m)

		m.mutationStatus = "writing tuple user:somebody-with-a-long-name viewer document:roadmap…"
		got := regionIDs(m)
		assert.Contains(t, got, main, "at %d", width)
		if slices.Contains(quiet, "key:?") {
			assert.Contains(t, got, "key:?", "at %d", width)
		}
		rows := strings.Split(seen(m), "\n")
		if status := rows[len(rows)-1]; strings.Contains(status, "writing") {
			assert.Contains(t, status, "roadmap…", "the message is shown whole or not at all, at %d", width)
		}
	}
}

func TestAShortTitleRowDropsTheSubtitle(t *testing.T) {
	m := playground(t, 90, 30)
	m = clickID(t, m, nav(secStores))
	assert.NotContains(t, seen(m), "isolated sets")
}
