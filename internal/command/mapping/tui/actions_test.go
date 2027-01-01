package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/racetest"
)

// openIn is a loaded workspace of a size, brought to where a test starts.
func openIn(t *testing.T, size [2]int, open func(*wsHarness)) *wsHarness {
	t.Helper()
	h := loadedWs(t, twoRules)
	h.resize(size[0], size[1])
	open(h)
	h.w.View()
	return h
}

// places are the panes and lists a palette is opened over.
var places = map[string]func(*wsHarness){
	"rules":  func(*wsHarness) {},
	"check":  func(h *wsHarness) { h.press("2") },
	"tests":  func(h *wsHarness) { h.press("3") },
	"apply":  func(h *wsHarness) { h.press("4") },
	"rule":   func(h *wsHarness) { h.press("enter") },
	"tuples": openSelectedTuples,
}

// forms take what is typed, so no palette opens over them.
var forms = map[string]func(*wsHarness){
	"tuple":   func(h *wsHarness) { openSelectedTuples(h); h.press("enter") },
	"trigger": func(h *wsHarness) { openPart(h, 0) },
}

// screen is what a person sees once everything a press started is done, less
// what differs between two runs: the harness's folder and how long a test
// took, with the padding that follows it.
func screen(h *wsHarness) string {
	h.run()
	v := tempName.ReplaceAllString(h.view(), "/N/")
	return tookRe.ReplaceAllString(v, "(T)$2 ")
}

var tookRe = regexp.MustCompile(` *(<1|\d+)ms(\)?) *`)

func (h *wsHarness) paletteValues() []string {
	h.t.Helper()
	require.NotNil(h.t, h.w.pal, "no palette:\n%s", h.view())
	var out []string
	for range h.w.pal.pick.Len() {
		out = append(out, h.w.pal.pick.Selected().Value)
		h.w.pal.pick.Move(1)
	}
	return out
}

// chooseInPalette opens the palette and chooses the row of a value.
func (h *wsHarness) chooseInPalette(value string) {
	h.t.Helper()
	h.clickID("bar")
	values := h.paletteValues() // the cursor is back on the first row
	i := slices.Index(values, value)
	require.GreaterOrEqual(h.t, i, 0, "no row %q in %v", value, values)
	for range i {
		h.w.pal.pick.Move(1)
	}
	h.press("enter")
}

func TestAFormHasNoPalette(t *testing.T) {
	for name, open := range forms {
		h := openIn(t, [2]int{150, 42}, open)
		h.press("ctrl+k")
		assert.Nil(t, h.w.pal, name)
		_, ok := h.w.sh.Regions().Find("bar")
		assert.False(t, ok, "%s: the command bar takes a press", name)
	}
}

// An action does the same from its key, its palette row and its button.
func TestEveryActionIsTheSameByKeyPaletteAndClick(t *testing.T) {
	racetest.SkipSweep(t)
	size := [2]int{150, 42}
	for name, open := range places {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // a press waits out its cursor's blink
			var keys []string
			for _, a := range openIn(t, size, open).w.paneActions() {
				keys = append(keys, a.key)
			}
			require.NotEmpty(t, keys)
			for _, key := range keys {
				typed, chosen := openIn(t, size, open), openIn(t, size, open)
				// ? is a character in a field, so there the palette opens the help.
				if key == "?" {
					typed.w.openHelp()
				} else {
					typed.send(hintKey(key))
				}
				chosen.chooseInPalette("key:" + key)
				want := screen(typed)
				assert.Equal(t, want, screen(chosen), "%s from the palette", key)
				assert.Equal(t, typed.quit, chosen.quit, "%s from the palette", key)

				pressed := openIn(t, size, open)
				id := titleRegion + key
				if _, ok := pressed.w.sh.Regions().Find(id); !ok {
					continue
				}
				pressed.clickID(id)
				assert.Equal(t, want, screen(pressed), "%s from its button", key)
			}
		})
	}
}

// Every row of the palette is in ?, and every key on screen is in the palette.
func TestThePaletteHoldsWhatAppliesHere(t *testing.T) {
	for name, open := range places {
		h := openIn(t, [2]int{150, 42}, open)
		onScreen := h.w.sh.Regions().IDs()
		// esc to the sidebar has its row in "open or close the sidebar".
		toSidebar := slices.Contains(h.w.keys(), "esc sidebar")
		h.w.openHelp()
		help := plain(h.w.helpBody(200, 1000))
		h.press("esc")
		h.press("ctrl+k")
		values := h.paletteValues()
		for _, id := range onScreen {
			k, ok := strings.CutPrefix(strings.Replace(id, titleRegion, "key:", 1), "key:")
			if ok && k != "tab" && k != "/" && k != "?" && (k != "esc" || !toSidebar) {
				assert.Contains(t, values, "key:"+k, "%s: on screen and not in the palette", name)
			}
		}
		for _, v := range values {
			if k, ok := strings.CutPrefix(v, "key:"); ok {
				assert.True(t, strings.Contains(help, k) || strings.Contains(help, shortcut(k)), "%s: %s is in the palette and not in ?", name, k)
			}
		}
		for i := range int(paneCount) {
			assert.Equal(t, pane(i) != h.w.active, slices.Contains(values, "nav:"+strconv.Itoa(i)), "%s: pane %d", name, i)
		}
		assert.Subset(t, values, []string{"rule:0", "rule:1"}, name)
	}
}

func TestThePaletteListsTheRulesHubsActions(t *testing.T) {
	h := openIn(t, [2]int{150, 42}, func(*wsHarness) {})
	h.press("ctrl+k")
	assert.Equal(t, []string{
		"key:enter", "key:a", "key:d", "key:/", "key:m", "key:t", "key:ctrl+s", "key:v",
		"key:pgup", "key:pgdown", "key:ctrl+t", "key:ctrl+b", "key:?", "key:ctrl+c",
		"nav:1", "nav:2", "nav:3", "rule:0", "rule:1",
	}, h.paletteValues())
}

func TestThePaletteOpensAndClosesInPlace(t *testing.T) {
	t.Parallel()
	for _, opener := range []string{"ctrl+k", ":", "bar"} {
		for _, closer := range []string{"esc", "ctrl+k", "outside"} {
			h := openIn(t, [2]int{100, 30}, func(h *wsHarness) { h.press("down") })
			before := h.view()
			if opener == "bar" {
				h.clickID("bar")
			} else {
				h.press(opener)
			}
			require.NotNil(t, h.w.pal, "%s opened nothing:\n%s", opener, h.view())
			h.typeText("zzzz")
			assert.Contains(t, h.view(), "No command matches.")
			if closer == "outside" {
				h.click(99, 3)
			} else {
				h.press(closer)
			}
			assert.Nil(t, h.w.pal, "%s left it open", closer)
			assert.Equal(t, before, h.view(), "%s then %s", opener, closer)
		}
	}
}

func TestThePaletteKeepsWhatTheFilterHolds(t *testing.T) {
	h := openIn(t, [2]int{150, 42}, func(h *wsHarness) { h.press("/"); h.typeText("removed") })
	h.press("ctrl+k")
	require.NotNil(t, h.w.pal)
	h.press("esc")
	assert.True(t, h.w.stacks[paneRules].FilterTyping())
	assert.Contains(t, h.view(), "✓  member-removed")
	assert.NotContains(t, h.view(), "member-added")
}

func TestThePaletteSearchesOtherWordsAndGoesToARule(t *testing.T) {
	h := openIn(t, [2]int{100, 30}, func(h *wsHarness) { h.press("2") })
	h.press("ctrl+k")
	h.typeText("removed")
	require.Equal(t, []string{"rule:1"}, h.paletteValues())
	h.press("enter")
	assert.Equal(t, paneRules, h.w.active)
	spoke, ok := h.topOf(paneRules).(*ruleSpoke)
	require.True(t, ok, "top is %T", h.topOf(paneRules))
	assert.Equal(t, 1, spoke.at.Rule)

	for _, word := range []string{"delete", "remove"} {
		h = openIn(t, [2]int{100, 30}, func(*wsHarness) {})
		h.press("ctrl+k")
		h.typeText(word)
		assert.Contains(t, h.paletteValues(), "key:d", word)
	}
}

func TestThePalettePagesByKey(t *testing.T) {
	t.Parallel()
	h := openIn(t, [2]int{100, 30}, func(*wsHarness) {})
	h.press("ctrl+k")
	require.Greater(t, h.w.pal.pick.Len(), 10)
	h.press("pgdown")
	assert.Equal(t, 10, h.w.pal.pick.Cursor())
	h.press("pgup", "pgup")
	assert.Zero(t, h.w.pal.pick.Cursor())
}

func TestDeleteAsksInADialogThatStartsOnCancel(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{150, 42}, {100, 30}, {60, 16}} {
		ask := func() *wsHarness {
			h := openIn(t, size, func(*wsHarness) {})
			h.press("d")
			h.w.View()
			return h
		}
		kept := func(h *wsHarness, how string) {
			t.Helper()
			h.run()
			assert.Nil(t, h.topQuestion(), "%v: %s", size, how)
			assert.Len(t, h.w.doc.Rules, 2, "%v: %s deleted", size, how)
		}
		gone := func(h *wsHarness, how string) {
			t.Helper()
			h.run()
			assert.Len(t, h.w.doc.Rules, 1, "%v: %s kept the rule", size, how)
		}
		press := func(keys ...string) *wsHarness {
			h := ask()
			h.press(keys...)
			h.w.View()
			return h
		}
		assert.Contains(t, ask().view(), "❯ Cancel")
		assert.Contains(t, ask().view(), "Add", "%v: the heading lost its buttons under the question", size)
		for _, keys := range [][]string{{"enter"}, {"space"}, {"n"}, {"esc"}, {"tab", "tab", "enter"}, {"right", "left", "enter"}} {
			h := press(keys...)
			assert.Nil(t, h.topQuestion(), "%v: %v left the question", size, keys)
			assert.Len(t, h.w.doc.Rules, 2, "%v: %v deleted", size, keys)
		}
		for _, keys := range [][]string{{"y"}, {"tab", "enter"}, {"shift+tab", "enter"}, {"left", "enter"}} {
			gone(press(keys...), strings.Join(keys, " "))
		}
		h := ask()
		h.clickID("key:esc")
		kept(h, "Cancel")
		h = ask()
		h.click(0, 1)
		assert.Nil(t, h.topQuestion(), "%v: a press outside left the question", size)
		kept(h, "outside")
		h = ask()
		h.clickID("key:y")
		gone(h, "Delete")

		// The palette and the heading's button ask the same.
		h = openIn(t, size, func(*wsHarness) {})
		h.chooseInPalette("key:d")
		assert.NotNil(t, h.topQuestion(), "%v: the palette did not ask", size)
		h.press("enter")
		assert.Len(t, h.w.doc.Rules, 2)
		if _, ok := h.w.sh.Regions().Find(titleRegion + "d"); ok {
			h.clickID(titleRegion + "d")
			assert.NotNil(t, h.topQuestion(), "%v: the button did not ask", size)
			assert.Len(t, h.w.doc.Rules, 2)
		}
	}
}

// topQuestion is the delete question on the Rules pane, nil with none.
func (h *wsHarness) topQuestion() *confirmDelete {
	c, _ := h.topOf(paneRules).(*confirmDelete)
	return c
}

// Neither the palette nor the button writes before the question is answered.
func TestNoWriteFromThePaletteOrTheButton(t *testing.T) {
	for name, apply := range map[string]func(*wsHarness){
		"palette": func(h *wsHarness) { h.chooseInPalette("key:a") },
		"button":  func(h *wsHarness) { h.clickID(titleRegion + "a") },
	} {
		store := &fakeStore{}
		h := teamWs(t, store, added(3))
		h.planned()
		h.run()
		apply(h)
		h.run()
		require.NotNil(t, h.confirming(), "%s: no question:\n%s", name, h.view())
		assert.Zero(t, store.written(), name)
		h.press("enter")
		h.run()
		assert.Zero(t, store.written(), "%s: enter on the question wrote", name)
		assert.Nil(t, h.confirming(), name)

		apply(h)
		h.press("y")
		h.run()
		assert.NotZero(t, store.written(), "%s: y did not apply", name)
	}
}

func TestThePreviewPanelClosesAndComesBack(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {100, 30}, {60, 16}} {
		h := openIn(t, size, func(*wsHarness) {})
		if !h.w.sh.SideBySide() {
			assert.False(t, h.w.previewShown(), "%v: the preview starts over the list", size)
			h.press("ctrl+t")
		}
		require.True(t, h.w.previewShown(), "%v", size)
		assert.Contains(t, h.view(), "✓ write", "%v: nothing evaluated", size)
		h.clickID("do:close-panel")
		assert.False(t, h.w.previewShown(), "%v: × left it open", size)
		h.press("ctrl+t")
		assert.True(t, h.w.previewShown(), "%v: ctrl+t did not bring it back", size)
	}
}

// Over the list the preview has the keys, so nothing acts on what is unseen.
func TestAPreviewOverTheListTakesTheKeys(t *testing.T) {
	h := openIn(t, [2]int{60, 16}, func(h *wsHarness) { h.press("ctrl+t") })
	h.press("d", "a", "enter")
	assert.IsType(t, &rulesHub{}, h.topOf(paneRules))
	h.press("ctrl+k")
	assert.NotContains(t, h.paletteValues(), "key:d")
	h.press("esc", "esc")
	assert.False(t, h.w.previewShown(), "esc did not close it")
}

func TestTheFilterCountShowsInSmallWindows(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		h := openIn(t, size, func(h *wsHarness) {
			openPart(h, 4)
			h.press("a")
			h.typeText("x")
			h.press("esc")
		})
		require.IsType(t, &filterList{}, h.topOf(paneRules), "%v:\n%s", size, h.view())
		assert.Contains(t, h.view(), "1 of 3 used", "%v", size)
	}
}

// Everything that opens fits the smallest window there is.
func TestPaletteDialogsAndPreviewFitSixtyBySixteen(t *testing.T) {
	for name, keys := range map[string][]string{
		"palette": {"ctrl+k"}, "preview": {"ctrl+t"}, "delete": {"d"}, "help": {"?"}, "model": {"m"},
	} {
		h := openIn(t, [2]int{60, 16}, func(h *wsHarness) { h.press(keys...); h.run() })
		rows := strings.Split(h.view(), "\n")
		assert.Len(t, rows, 16, name)
		for i, row := range rows {
			assert.LessOrEqual(t, lipgloss.Width(row), 60, "%s: row %d", name, i)
		}
	}
}

func TestAClosedPreviewHasAButton(t *testing.T) {
	for _, size := range [][2]int{{60, 16}, {80, 24}, {100, 30}, {150, 42}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := loadedWs(t, twoRules)
			h.resize(size[0], size[1])
			if h.w.previewShown() {
				h.press("v")
			}
			require.False(t, h.w.previewShown())
			// The status row has the way back, unless it is too narrow for the
			// hint: then the palette does.
			if size[0] >= 80 {
				assert.Contains(t, h.view(), "v show preview")
				h.clickID("key:v")
			} else {
				h.chooseInPalette("key:v")
			}
			assert.True(t, h.w.previewShown())
			assert.NotContains(t, h.view(), "show preview", "the hint stays while the preview is open")
		})
	}
}

func TestThePaletteIsATitledMenuWithItsKeysAtTheRight(t *testing.T) {
	h := openIn(t, [2]int{150, 42}, func(*wsHarness) {})
	h.press("ctrl+k")
	screen := h.view()
	assert.Contains(t, screen, "Go to or run ╱")
	assert.Regexp(t, `Check +2 +│`, screen)
}

// An action picked from the menu while a "/" filter is being typed keeps the
// filter and is not typed into it.
func TestTheMenuKeepsAFilterBeforeItActs(t *testing.T) {
	for _, value := range []string{"key:ctrl+b", "key:?", "nav:" + strconv.Itoa(int(paneCheck)), "rule:1"} {
		t.Run(value, func(t *testing.T) {
			h := openIn(t, [2]int{150, 42}, func(h *wsHarness) { h.press("/"); h.typeText("rem") })
			h.press("ctrl+k")
			at := slices.Index(h.paletteValues(), value)
			require.GreaterOrEqual(t, at, 0, "no row %q", value)
			h.press("ctrl+k", "ctrl+k")
			for range at {
				h.press("down")
			}
			h.press("enter")
			require.Nil(t, h.w.pal)
			assert.False(t, h.w.stacks[paneRules].FilterTyping())
			if value != "rule:1" { // the jump to a rule starts its list afresh
				hub := h.w.stacks[paneRules].items[0].(*rulesHub)
				assert.Equal(t, "rem", hub.list.Model.FilterValue())
			}
		})
	}
}
