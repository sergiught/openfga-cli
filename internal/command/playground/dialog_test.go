package playground

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// buttons is the open dialog's buttons in tab order, the focused one in
// brackets and a disabled one in parentheses.
func buttons(m Model) string {
	var out []string
	for _, b := range m.dialogButtons() {
		label := b.Label
		if b.Focused {
			label = "[" + label + "]"
		}
		if b.Disabled {
			label = "(" + label + ")"
		}
		out = append(out, label)
	}
	return strings.Join(out, " ")
}

// deleting is a model asking whether to delete, and whether it did.
func deleting(t *testing.T, require string) (Model, *bool) {
	t.Helper()
	m := playground(t, 120, 36)
	done := new(bool)
	m.confirm = &confirmAction{action: "Delete tuple", subject: "x", require: require,
		run: func(*Model) tea.Cmd { *done = true; return nil }}
	return m, done
}

func TestAConfirmStartsOnCancelAndTabWalksItsButtons(t *testing.T) {
	m, done := deleting(t, "")
	assert.Equal(t, "Delete [Cancel]", buttons(m))
	assert.NotContains(t, seen(m), "y confirm · ", "the buttons say it")
	for _, k := range []string{"up", "down"} {
		assert.Equal(t, "Delete [Cancel]", buttons(press(t, m, k)), k)
	}
	for _, k := range []string{"tab", "shift+tab", "left", "right"} {
		moved := press(t, m, k)
		assert.Equal(t, "[Delete] Cancel", buttons(moved), k)
		assert.Equal(t, "Delete [Cancel]", buttons(press(t, moved, k)), k)
	}

	m = press(t, m, "enter")
	assert.Nil(t, m.confirm)
	assert.False(t, *done, "enter on Cancel")

	m, done = deleting(t, "")
	m = press(t, press(t, m, "tab"), "enter")
	assert.Nil(t, m.confirm)
	assert.True(t, *done, "enter on Delete")
}

func TestOnlyWhatDeletesOrDiscardsIsRed(t *testing.T) {
	m, _ := deleting(t, "")
	bs := m.dialogButtons()
	assert.True(t, bs[0].Danger)
	assert.False(t, bs[1].Danger)
	m.confirm = nil
	nm, _ := m.enterForm(formCreateStore)
	for _, b := range nm.(Model).dialogButtons() {
		assert.False(t, b.Danger, b.Label)
	}
}

func TestAPressOnAConfirmsButtonIsItsKey(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want bool
	}{{"type:y", true}, {"type:esc", false}} {
		m, done := deleting(t, "")
		m = clickID(t, m, tc.id)
		assert.Nil(t, m.confirm, tc.id)
		assert.Equal(t, tc.want, *done, tc.id)
	}
}

// The press that opened a dialog, or the next of a double click, must not
// answer it from beside it.
func TestAPressBesideADialogWaitsAMoment(t *testing.T) {
	m := playground(t, 150, 42)
	now := time.Unix(1000, 0)
	m.clock.SetNow(func() time.Time { return now })
	m = press(t, clickID(t, m, nav(secStores)), "d")
	require.NotNil(t, m.confirm)

	beside := func(m Model) Model {
		m.View()
		m.guard = hit.Repeat{}
		return pressAt(t, m, 1, 20)
	}
	now = now.Add(outsideGrace - time.Millisecond)
	m = beside(m)
	require.NotNil(t, m.confirm, "too soon")
	now = now.Add(time.Millisecond)
	assert.Nil(t, beside(m).confirm)
}

func TestDeletingAStoreStaysGuardedByItsID(t *testing.T) {
	m, done := deleting(t, "store-1")
	assert.Equal(t, "(Delete) Cancel", buttons(m), "the keys start in the field")
	m = press(t, m, "enter")
	require.NotNil(t, m.confirm)
	assert.False(t, *done)

	// Tab skips the button that cannot be pressed, and on a button nothing is
	// typed.
	m = press(t, m, "tab")
	assert.Equal(t, "(Delete) [Cancel]", buttons(m))
	m = press(t, m, "s")
	assert.Empty(t, m.confirm.input)
	m = press(t, m, "tab")
	assert.Equal(t, "(Delete) Cancel", buttons(m), "back in the field")

	for _, r := range "store-1" {
		m = press(t, m, string(r))
	}
	assert.Equal(t, "Delete Cancel", buttons(m))
	m = press(t, m, "tab")
	assert.Equal(t, "[Delete] Cancel", buttons(m))
	require.True(t, press(t, m, "enter").confirm == nil && *done)

	for _, tc := range []struct {
		id   string
		want bool
	}{{"type:enter", true}, {"type:esc", false}} {
		m, done = deleting(t, "store-1")
		m.confirm.input = "store-1"
		m = press(t, press(t, m, "tab"), "tab") // on Cancel: the press wins
		m = clickID(t, m, tc.id)
		assert.Nil(t, m.confirm, tc.id)
		assert.Equal(t, tc.want, *done, tc.id)
	}
}

func TestClearingTheAPILogsAsks(t *testing.T) {
	m := newTestModel().(Model)
	m.recorder = apilog.NewRecorder(10)
	m.recorder.Add(sampleEntry())
	m.section, m.focus = secAPILogs, shell.FocusPanel
	m = press(t, m, "x")
	require.NotNil(t, m.confirm)
	assert.Equal(t, "Clear [Cancel]", buttons(m))
	m = press(t, m, "enter")
	assert.NotEmpty(t, m.recorder.Snapshot())
	m = press(t, press(t, m, "x"), "y")
	assert.Empty(t, m.recorder.Snapshot())
}

func TestHelpAndErrorDialogsHaveACloseButton(t *testing.T) {
	for name, open := range map[string]func(*Model){
		"help":  func(m *Model) { m.helpOpen = true },
		"error": func(m *Model) { m.formErr = "no" },
	} {
		m := playground(t, 120, 36)
		open(&m)
		assert.Equal(t, "[Close]", buttons(m), name)
		for _, k := range []string{"enter", "space", "esc"} {
			assert.Empty(t, press(t, m, k).dialogID(), "%s %s", name, k)
		}
		assert.Empty(t, clickID(t, m, "type:esc").dialogID(), name)
		assert.Empty(t, pressOutside(t, m).dialogID(), name)
	}
}

func TestAFormsTabWalksItsFieldsThenItsButtons(t *testing.T) {
	m := playground(t, 120, 42)
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	m.form.SetValues([]string{"user:anne", "owner", "document:x"})
	at := func(m Model) int { p, _ := m.form.Position(); return p }
	assert.Equal(t, "Write Cancel", buttons(m))
	m = press(t, press(t, m, "tab"), "tab")
	require.Equal(t, 3, at(m))

	m = press(t, m, "tab")
	assert.Equal(t, "[Write] Cancel", buttons(m))
	m = press(t, m, "z")
	for _, k := range []string{"up", "down"} {
		assert.Equal(t, "[Write] Cancel", buttons(press(t, m, k)), k)
	}
	assert.Equal(t, []string{"user:anne", "owner", "document:x"}, m.form.Values()[:3])
	m = press(t, m, "right")
	assert.Equal(t, "Write [Cancel]", buttons(m))
	m = press(t, m, "left")
	assert.Equal(t, "[Write] Cancel", buttons(m))
	m = press(t, press(t, m, "tab"), "tab")
	assert.Equal(t, "Write Cancel", buttons(m))
	assert.Equal(t, 1, at(m), "round to the first field")

	m = press(t, m, "shift+tab")
	assert.Equal(t, "Write [Cancel]", buttons(m))
	m = press(t, press(t, m, "shift+tab"), "shift+tab")
	assert.Equal(t, "Write Cancel", buttons(m))
	assert.Equal(t, 3, at(m), "back to the last field")

	m = press(t, press(t, m, "tab"), "tab")
	m = press(t, m, "enter")
	assert.Equal(t, formNone, m.formKind, "enter on Cancel")
}

func TestAFormsButtonsAreItsKeys(t *testing.T) {
	m := playground(t, 120, 42)
	m = press(t, clickID(t, m, nav(secStores)), "a")
	require.Equal(t, formCreateStore, m.formKind)
	assert.Equal(t, "Create Cancel", buttons(m))
	assert.Equal(t, formNone, clickID(t, m, "type:esc").formKind)

	// An empty name is refused, by the button as by ctrl+s.
	refused := clickID(t, m, "type:ctrl+s")
	assert.Equal(t, formCreateStore, refused.formKind)
	assert.Contains(t, seen(refused), "required")
	refused = press(t, press(t, m, "tab"), "enter")
	assert.Equal(t, formCreateStore, refused.formKind)
	assert.Equal(t, "Create Cancel", buttons(refused), "back to the field it refuses")

	for name, send := range map[string]func(Model) Model{
		"click": func(m Model) Model { return clickID(t, m, "type:ctrl+s") },
		"enter": func(m Model) Model { return press(t, press(t, m, "tab"), "enter") },
	} {
		// A form is one value however many models hold it, so each gets its own.
		fresh := press(t, clickID(t, playground(t, 120, 42), nav(secStores)), "a")
		for _, r := range "new" {
			fresh = press(t, fresh, string(r))
		}
		done := send(fresh)
		assert.Equal(t, formNone, done.formKind, name)
	}
}

func TestAPressOnAFieldTakesTheFocusOffTheButtons(t *testing.T) {
	m := playground(t, 120, 42)
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	for range 3 {
		m = press(t, m, "tab")
	}
	require.Equal(t, "[Write] Cancel", buttons(m))
	m = clickID(t, m, "field:form:1")
	assert.Equal(t, "Write Cancel", buttons(m))
	m = press(t, m, "q")
	assert.Equal(t, "q", m.form.Values()[1])
}

func TestAWideFormStandsUserRelationAndObjectSideBySide(t *testing.T) {
	for _, tc := range []struct {
		w      int
		beside bool
	}{{120, true}, {90, false}, {40, false}} {
		m := playground(t, tc.w, 36)
		nm, _ := m.enterForm(formWriteTuple)
		var labels string
		for _, row := range strings.Split(ansi.Strip(nm.(Model).viewString()), "\n") {
			if strings.Contains(row, "User ") && strings.Contains(row, "Relation") {
				labels = row
			}
		}
		assert.Equal(t, tc.beside, strings.Contains(labels, "Object"), "%d columns", tc.w)
	}
}

func TestAPickersButtonsAreItsKeys(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.modelPicking = secModel, true
	m.modelID = "model-0" // on the open version there is nothing to load
	assert.Equal(t, "Load Cancel", buttons(m), "the keys start in the list")
	m = press(t, m, "tab")
	assert.Equal(t, "[Load] Cancel", buttons(m))
	assert.False(t, press(t, m, "enter").modelPicking)
	m = press(t, m, "tab")
	assert.Equal(t, "Load [Cancel]", buttons(m))
	assert.False(t, press(t, m, "enter").modelPicking)
	m = press(t, m, "tab")
	assert.Equal(t, "Load Cancel", buttons(m), "back in the list")

	for _, id := range []string{"type:enter", "type:esc"} {
		assert.False(t, clickID(t, m, id).modelPicking, id)
	}
	assert.False(t, pressOutside(t, m).modelPicking)
}

func TestTheNewTestFileDialogHasButtons(t *testing.T) {
	m := playground(t, 120, 36)
	m.wb.newPromptOpen, m.wb.newPromptDir = true, t.TempDir()
	assert.Equal(t, "Create Cancel", buttons(m))
	assert.False(t, clickID(t, m, "type:esc").wb.newPromptOpen)
	m = press(t, press(t, press(t, m, "tab"), "tab"), "enter")
	assert.False(t, m.wb.newPromptOpen, "enter on Cancel")
}

func TestTheWriteDialogStartsOnCancel(t *testing.T) {
	t.Parallel()
	tm, _ := writeDialog(t, referenceDSL(t), true)
	m := tm.(Model)
	m.opt.carry = nil // the copy box has its own test
	assert.Equal(t, "Write [Cancel]", buttons(m))
	nm, cmd := m.Update(key("enter"))
	assert.Nil(t, cmd)
	assert.False(t, nm.(Model).opt.dialog)

	on := press(t, m, "tab")
	assert.Equal(t, "[Write] Cancel", buttons(on))
	_, cmd = on.Update(key("enter"))
	assert.NotNil(t, cmd, "enter on Write writes")
}

func TestTheDialogButtonsFitASmallWindow(t *testing.T) {
	m := playground(t, 40, 10)
	for _, open := range []func(*Model){
		func(m *Model) { m.helpOpen = true },
		func(m *Model) {
			m.confirm = &confirmAction{action: "Quit and discard", subject: "unsaved model edits"}
		},
		func(m *Model) { m.modelPicking, m.section = true, secModel },
	} {
		x := m
		open(&x)
		view := x.viewString()
		checkFrame(t, x, 40, 10)
		for _, b := range x.dialogButtons() {
			assert.Contains(t, regionIDs(x), b.ID, "%s is not on screen:\n%s", b.Label, ansi.Strip(view))
		}
	}
}

// A field left for a button gets its cursor back with the button's key.
func TestAButtonsKeyKeepsTheFieldsCursorBlinking(t *testing.T) {
	m := playground(t, 120, 42)
	nm, _ := m.enterForm(formWriteTuple)
	m = press(t, nm.(Model), "shift+tab")
	require.Contains(t, buttons(m), "[")
	_, cmd := m.Update(key("esc"))
	assert.NotNil(t, cmd)
}

func TestAFormsHintSaysWhatWorksOnAButton(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formCreateStore} {
		m := playground(t, 120, 42)
		nm, _ := m.enterForm(kind)
		m = nm.(Model)
		height := func(m Model) int {
			view := strings.Split(seen(m), "\n")
			top, bottom := 0, 0
			for i, l := range view {
				if strings.Contains(l, "╭") && top == 0 {
					top = i
				}
				if strings.Contains(l, "╰") {
					bottom = i
				}
			}
			return bottom - top
		}
		field := height(m)
		assert.NotContains(t, m.statusKeys(), "↵ press", "%d", kind)
		on := press(t, m, "shift+tab")
		assert.Equal(t, []string{"↵ press", "tab next", "esc cancel"}, on.statusKeys(), "%d", kind)
		assert.Contains(t, seen(on), "↵ press   tab next   esc cancel", "%d", kind)
		assert.NotContains(t, regionIDs(on), "type:shift+tab", "%d: only read", kind)
		assert.Equal(t, field, height(on), "%d: the box keeps its height", kind)
	}
}

func TestAWriteDialogWithNoRoomForTheChangesWritesNothing(t *testing.T) {
	t.Parallel()
	tm, _ := writeDialog(t, referenceDSL(t), true)
	for _, tc := range []struct {
		h    int
		fits bool
	}{{10, false}, {36, true}} {
		m := sized(t, tm.(Model), 40, tc.h)
		assert.Equal(t, !tc.fits, strings.Contains(seen(m), "too small to show the changes"), "%d rows:\n%s", tc.h, seen(m))
		assert.Equal(t, tc.fits, !m.dialogButtons()[0].Disabled, "%d rows", tc.h)
		assert.Equal(t, tc.fits, slices.Contains(regionIDs(m), "type:y"), "%d rows", tc.h)
		_, cmd := m.Update(key("y"))
		assert.Equal(t, tc.fits, cmd != nil, "%d rows: y", tc.h)
	}
}

func TestHelpSaysHowToCloseItOnce(t *testing.T) {
	m := playground(t, 120, 42)
	m.helpOpen = true
	view := seen(m)
	assert.Contains(t, view, "Close")
	assert.NotContains(t, view, "? / esc / q")
}

func TestOnlyFormsWithFieldsSideBySideAreWide(t *testing.T) {
	m := playground(t, 150, 42)
	width := func(kind formKind) int {
		nm, _ := m.enterForm(kind)
		for _, l := range strings.Split(seen(nm.(Model)), "\n") {
			if _, rest, ok := strings.Cut(l, "╭"); ok && strings.Contains(rest, "───────────────────────────────") {
				box, _, _ := strings.Cut(rest, "╮")
				return ansi.StringWidth(box)
			}
		}
		return 0
	}
	narrow, wide := width(formCreateStore), width(formWriteTuple)
	require.Positive(t, narrow)
	assert.Less(t, narrow, wide)
	assert.Equal(t, narrow, width(formAddProfile))
	assert.Equal(t, wide, width(formTupleFilter))
	assert.Equal(t, wide, width(formWriteAssertion))
}

func TestPressingAScrollHintLeavesTheButtonFocused(t *testing.T) {
	m, _ := deleting(t, "")
	m = press(t, m, "tab")
	for _, k := range []string{"up", "down", "pgup", "pgdown"} {
		nm, _ := m.press(hit.Hit{ID: "type:" + k})
		assert.Equal(t, "[Delete] Cancel", buttons(nm.(Model)), k)
	}
}

func TestTypingOnAPickersButtonGoesBackToTheList(t *testing.T) {
	for _, k := range []string{"/", "m"} {
		m := newTestModel().(Model)
		m.section, m.modelPicking = secModel, true
		m.modelID = "model-0" // on the open version there is nothing to load
		m = press(t, press(t, press(t, m, "tab"), "tab"), k)
		assert.Equal(t, "Load Cancel", buttons(m), k)
	}
}
