package playground

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
	m.dlg.opened = time.Time{} // long enough after it came up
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

// Every hint does what its key does, on every section and in the dialogs.
func TestEveryHintRegionSendsItsKey(t *testing.T) {
	var states []func() Model
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for sec := range section(len(sectionNames)) {
			// Built anew for every press: copies of a model share their lists.
			at := func() Model {
				m := sized(t, playground(t, 150, 42), 150, 42)
				return sized(t, clickID(t, m, nav(sec)), size[0], size[1])
			}
			states = append(states, at)
			for _, k := range []string{"a", "d", "/", "m", "H"} {
				states = append(states, func() Model { return press(t, at(), k) })
			}
		}
		for _, k := range []string{"?", "ctrl+k"} {
			states = append(states, func() Model { return press(t, playground(t, size[0], size[1]), k) })
		}
	}
	pressed, changed := 0, 0
	for _, state := range states {
		for _, id := range regionIDs(state()) {
			tok, ok := strings.CutPrefix(id, "key:")
			if !ok {
				tok, ok = strings.CutPrefix(id, "type:")
			}
			if !ok {
				continue
			}
			before := state()
			shown := seen(before)
			// A hint leaves a query field or a filter before it acts.
			byKey := state()
			seen(byKey) // the frame the click has seen too
			if !strings.HasPrefix(id, "type:") {
				if tok == "/" && byKey.filterTyping() {
					tok = ""
				} else {
					byKey, _ = byKey.leaveTyping()
				}
			}
			if tok != "" {
				byKey = press(t, byKey, tok)
			}
			want := seen(byKey)
			require.Equal(t, want, seen(clickID(t, before, id)), "%s on\n%s", id, shown)
			pressed++
			if want != shown {
				changed++
			}
		}
	}
	assert.Greater(t, pressed, 100)
	assert.Greater(t, changed, 50)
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
	// Marked with the program's own marker, which only this process knows.
	name := "user:" + hit.Mark("do:planted", "eve")
	m = clickID(t, m, nav(secTuples))
	m = feed(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: name, Relation: "owner", Object: "document:roadmap"}},
	}})
	require.Contains(t, seen(m), "eve")
	assert.NotContains(t, regionIDs(m), "do:planted")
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
	m := playground(t, 64, 30)
	m = clickID(t, m, nav(secStores))
	assert.NotContains(t, seen(m), "isolated sets")
}

// The sidebar button moves the sidebar and nothing else: what was being typed
// is still being typed.
func TestTheSidebarButtonLeavesTypingAlone(t *testing.T) {
	for _, width := range []int{150, 90} {
		for _, what := range []string{"query", "filter"} {
			m := typing(t, playground(t, width, 30), what)
			m = clickID(t, m, "sidebar")
			assert.Equal(t, "z", typedText(m, what), "%s at %d", what, width)
			m = clickID(t, m, "sidebar")
			m = press(t, m, "y")
			assert.Equal(t, "zy", typedText(m, what), "%s at %d", what, width)
		}
	}
}

// typing is m with "z" typed into a query field, a list filter or the DSL editor.
func typing(t *testing.T, m Model, what string) Model {
	t.Helper()
	switch what {
	case "query":
		m = press(t, clickID(t, m, nav(secQuery)), "enter")
	case "filter":
		m = press(t, clickID(t, m, nav(secTuples)), "/")
	case "editor insert", "editor normal":
		m = press(t, press(t, clickID(t, m, nav(secModel)), "e"), "i")
	}
	m = press(t, m, "z")
	if what == "editor normal" {
		m = press(t, m, "esc")
	}
	return m
}

func typedText(m Model, what string) string {
	switch what {
	case "query":
		return m.qform.Values()[0]
	case "filter":
		return m.tuplesList.Model.FilterValue()
	}
	return m.editor.Value()
}

// While the sidebar lies over the content the keys are its own.
func TestKeysBelongToASidebarLyingOverTheContent(t *testing.T) {
	for _, what := range []string{"query", "filter", "editor insert", "editor normal"} {
		m := typing(t, playground(t, 90, 30), what)
		text, at := typedText(m, what), m.section
		m = clickID(t, m, "sidebar")
		require.Equal(t, shell.SidebarOver, m.sh.SidebarShown(), what)

		for _, k := range []string{"q", "x", "d", "i", "a", "j", "r", "/", "enter"} {
			m = press(t, m, k)
		}
		m = feed(t, m, tea.PasteMsg{Content: "pasted"})
		assert.Equal(t, text, typedText(m, what), what)
		assert.Equal(t, at, m.section, what)
		require.Equal(t, shell.SidebarOver, m.sh.SidebarShown(), what)

		m = press(t, m, "esc")
		assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown(), what)
		assert.Equal(t, shell.FocusPanel, m.focus, what)
		assert.Equal(t, text, typedText(m, what), what)
	}

	// Over a form at rest no letter reaches the panel either.
	m := clickID(t, playground(t, 90, 30), nav(secQuery))
	m = clickID(t, m, "sidebar")
	for _, k := range []string{"r", "a", "e"} {
		m = press(t, m, k)
	}
	assert.False(t, m.editing)
	assert.Equal(t, shell.SidebarOver, m.sh.SidebarShown())
	m = press(t, m, "esc")
	assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())
}

func TestASectionChosenOverAnEditedModelIsAskedAbout(t *testing.T) {
	m := typing(t, playground(t, 90, 30), "editor insert")
	m = clickID(t, m, "sidebar")
	m = press(t, m, "4")
	require.NotNil(t, m.confirm)
	assert.True(t, m.editorOpen)
}

func TestAPressOnNothingLeavesAQueryField(t *testing.T) {
	for _, at := range [][2]int{{100, 36}, {5, 30}} {
		m := typing(t, playground(t, 150, 42), "query")
		m = pressAt(t, m, at[0], at[1])
		assert.False(t, m.editing, "at %v", at)
		assert.Equal(t, "z", m.qform.Values()[0], "at %v", at)
	}
}

// The warning is read, not pressed: a second stray press must not discard.
func TestTheDiscardWarningIsNotAButton(t *testing.T) {
	for _, form := range []struct {
		sec  section
		open string
	}{{secTuples, "a"}, {secStores, "a"}, {secTestResults, ""}} {
		m := clickID(t, playground(t, 150, 42), nav(form.sec))
		if form.open == "" {
			m.wb.newPromptOpen = true // opening it takes a workspace
		} else {
			m = press(t, m, form.open)
		}
		m = press(t, m, "u")
		require.True(t, m.dialogOpen(), "%v", form.sec)
		m = pressOutside(t, m)

		x, y := cellOf(t, m, "esc discards what you typed")
		m.guard = hit.Repeat{}
		m = pressAt(t, m, x, y)
		assert.True(t, m.dialogOpen(), "%v:\n%s", form.sec, seen(m))
	}
}

// cellOf is the screen cell where text first shows.
func cellOf(t *testing.T, m Model, text string) (x, y int) {
	t.Helper()
	view := seen(m)
	for y, line := range strings.Split(view, "\n") {
		if i := strings.Index(line, text); i >= 0 {
			return ansi.StringWidth(line[:i]), y
		}
	}
	t.Fatalf("%q is not on screen:\n%s", text, view)
	return 0, 0
}

func TestAResizeGivesTheFocusBack(t *testing.T) {
	m := clickID(t, playground(t, 90, 30), nav(secTuples))
	m = clickID(t, m, "sidebar")
	m = sized(t, m, 88, 30)
	assert.Equal(t, shell.SidebarClosed, m.sh.SidebarShown())
	assert.Equal(t, shell.FocusPanel, m.focus)
}

func TestTheWheelScrollsTheDiagramOnlyOverIt(t *testing.T) {
	m := clickID(t, playground(t, 100, 10), nav(secModel))
	_, barY := regionAt(t, m, "bar")
	for _, y := range []int{0, barY} {
		for _, b := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelRight} {
			got := feed(t, m, tea.MouseWheelMsg{X: 60, Y: y, Button: b})
			assert.Zero(t, got.graphTarget, "row %d, button %v", y, b)
			assert.Zero(t, got.graphVP.XOffset(), "row %d, button %v", y, b)
			assert.False(t, got.clock.Animating(), "row %d, button %v", y, b)
		}
	}
	require.NotZero(t, wheelID(t, m, "scroll:graph", 1).graphTarget, "setup: the diagram scrolls")
}

// A held button with nothing to drag costs no more than a free pointer.
func TestAHeldButtonDraggingNothingIsFilteredOut(t *testing.T) {
	m := playground(t, 150, 42)
	x, y := regionAt(t, m, nav(secTuples))
	held := func(dx int) tea.Msg {
		return hit.Filter(m, tea.MouseMotionMsg{X: x + dx, Y: y, Button: tea.MouseLeft})
	}
	m = feed(t, m, held(0))
	assert.Nil(t, held(1))

	m = clickID(t, m, nav(secModel))
	// The move changes nothing under the pointer, so only the drag lets it pass.
	gx, gy := regionAt(t, m, "scroll:graph")
	m = feed(t, m, tea.MouseMotionMsg{X: gx, Y: gy})
	require.Equal(t, m.HoverAt(gx+1, gy), m.Hovered())
	m = feed(t, m, tea.MouseClickMsg{X: gx, Y: gy, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	assert.NotNil(t, hit.Filter(m, tea.MouseMotionMsg{X: gx + 1, Y: gy, Button: tea.MouseLeft}), "a drag passes")
}

func TestLeavingASectionEndsADrag(t *testing.T) {
	m := clickID(t, playground(t, 150, 42), nav(secModel))
	x, y := regionAt(t, m, "scroll:graph")
	m.guard = hit.Repeat{}
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	m = press(t, m, "4")
	require.NotEqual(t, secModel, m.section)
	assert.Nil(t, m.drag)
}

// A press lands on the letter drawn under it, in a line scrolled sideways too.
func TestAPressInTheEditorFindsTheLetterDrawnThere(t *testing.T) {
	m := clickID(t, playground(t, 90, 30), nav(secModel))
	m = press(t, press(t, m, "e"), "i")
	for _, r := range strings.Repeat("abcdefghij", 12) + "KLM" {
		m = press(t, m, string(r))
	}
	row := m.editor.Cursor().Row
	x, y := cellOf(t, m, "KLM")
	m.guard = hit.Repeat{}
	m = pressAt(t, m, x+1, y)
	assert.Equal(t, row, m.editor.Cursor().Row)
	assert.Equal(t, 'L', m.editor.Line(row)[m.editor.Cursor().Col])
}
