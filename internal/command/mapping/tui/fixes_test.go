package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// An open dialog has the keys and the presses, whatever the preview covers.
func TestADialogOverTheCoveringPreviewWorks(t *testing.T) {
	t.Parallel()
	covered := func(size [2]int) *wsHarness {
		h := openIn(t, size, func(h *wsHarness) { h.press("d", "y") })
		h.press("ctrl+t")
		require.True(t, h.w.covered(), "%v", size)
		return h
	}
	dialogs := map[string]func(*wsHarness){
		"quit": func(h *wsHarness) { h.press("ctrl+c") },
		"conflict": func(h *wsHarness) {
			writeFile(t, h.w.path, strings.Replace(twoRules, "member-added", "theirs", 1))
			h.press("ctrl+s")
		},
		"model": func(h *wsHarness) { h.clickID("crumb:model") },
	}
	for _, size := range [][2]int{{100, 30}, {60, 16}} {
		for name, open := range dialogs {
			for how, leave := range map[string]func(*wsHarness){
				"esc":     func(h *wsHarness) { h.press("esc") },
				"button":  func(h *wsHarness) { h.clickID("key:esc") },
				"outside": func(h *wsHarness) { h.click(0, 1) },
			} {
				h := covered(size)
				open(h)
				h.run()
				require.NotNil(t, h.w.overlay, "%v %s: no dialog", size, name)
				h.press("tab", "1")
				assert.Equal(t, paneRules, h.w.active, "%v %s: the pane changed under it", size, name)
				assert.NotContains(t, h.view(), "esc close", "%v %s: the preview's hints", size, name)
				leave(h)
				h.run()
				assert.Nil(t, h.w.overlay, "%v %s: %s left it open:\n%s", size, name, how, h.view())
				assert.True(t, h.w.previewUp, "%v %s: %s closed the preview", size, name, how)
			}
		}
		// Help stands over the preview too.
		h := covered(size)
		h.press("?", "esc")
		assert.False(t, h.w.help, "%v: help", size)
		assert.True(t, h.w.previewUp, "%v: help closed the preview", size)

		// A delete question asked before the window narrowed.
		h = openIn(t, [2]int{150, 42}, func(h *wsHarness) { h.press("d") })
		h.w.previewUp = true
		h.resize(size[0], size[1])
		h.clickID("key:y")
		h.run()
		assert.Len(t, h.w.doc.Rules, 1, "%v: Delete did nothing:\n%s", size, h.view())
	}
}

// Nothing typed into the palette may answer a question that arrives meanwhile.
func TestNoQuestionOpensUnderThePalette(t *testing.T) {
	store := &fakeStore{}
	h := teamWs(t, store, added(3))
	h.planned()
	now := h.w.now()
	h.w.now = func() time.Time { return now.Add(planMaxAge + time.Minute) }
	h.press("a") // the plan is old, so it plans again and then asks
	h.press("ctrl+k")
	require.NotNil(t, h.w.pal)
	h.settleApply()
	assert.Nil(t, h.confirming(), "a question opened under the palette:\n%s", h.view())
	h.typeText("y")
	h.press("enter")
	h.run()
	assert.Zero(t, store.written())

	h = openIn(t, [2]int{150, 42}, func(h *wsHarness) { h.press("d", "y") })
	writeFile(t, h.w.path, strings.Replace(twoRules, "member-added", "theirs", 1))
	h.press("ctrl+k", "ctrl+s")
	assert.Nil(t, h.w.overlay, "the conflict opened under the palette")
	assert.Contains(t, h.toastText(), "changedondisk")
	h.press("esc", "ctrl+s")
	assert.NotNil(t, h.w.overlay, "ctrl+s asks once the palette is closed")
}

// A heading button does what its key does while a filter is typed.
func TestTitleButtonsWhileFilteringEqualTheirKeys(t *testing.T) {
	for name, open := range map[string]func(*wsHarness){
		"rules":  func(h *wsHarness) { h.press("/"); h.typeText("removed") },
		"tests":  func(h *wsHarness) { h.press("3", "/"); h.typeText("add") },
		"tuples": func(h *wsHarness) { openSelectedTuples(h); h.press("/"); h.typeText("member") },
	} {
		for _, b := range openIn(t, [2]int{150, 42}, open).w.titleButtons() {
			typed, pressed := openIn(t, [2]int{150, 42}, open), openIn(t, [2]int{150, 42}, open)
			typed.send(hintKey(b.Key))
			pressed.clickID(b.ID)
			assert.Equal(t, screen(typed), screen(pressed), "%s: %s", name, b.Label)
		}
	}
}

func TestVHidesAndShowsThePreview(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {100, 30}, {60, 16}} {
		h := openIn(t, size, func(*wsHarness) {})
		if !h.w.previewShown() {
			if size[0] > 100 {
				assert.Contains(t, strings.ToLower(h.view()), "show preview", "%v: nothing says how to open it", size)
			}
			h.press("v")
		}
		require.True(t, h.w.previewShown(), "%v", size)
		h.press("v")
		assert.False(t, h.w.previewShown(), "%v: v left it open", size)
		h.press("ctrl+t")
		assert.True(t, h.w.previewShown(), "%v: ctrl+t did not reopen it", size)

		h.press("v")
		h.press("ctrl+k")
		h.typeText("show preview")
		assert.Equal(t, []string{"key:v"}, h.paletteValues(), "%v", size)
		h.press("esc")
		h.chooseInPalette("key:v")
		assert.True(t, h.w.previewShown(), "%v: the palette row", size)
		h.press("ctrl+k")
		h.typeText("hide preview")
		assert.Equal(t, []string{"key:v"}, h.paletteValues(), "%v", size)
		h.press("esc")
	}
	h := openIn(t, [2]int{150, 42}, func(h *wsHarness) { h.press("/") })
	h.press("v")
	assert.True(t, h.w.previewShown(), "v typed into a filter closed the preview")
	h.press("esc")
	h.press("?")
	assert.Contains(t, plain(h.w.helpBody(200, 1000)), "hide or show the preview")
}

func TestThePaletteListsSaveWheneverCtrlSSaves(t *testing.T) {
	h := freshWs(t, &mapping.Document{})
	h.press("ctrl+k")
	assert.Contains(t, h.paletteValues(), "key:ctrl+s", "a file never saved")

	h = teamWs(t, &fakeStore{}, added(3))
	h.planned()
	h.press("a", "y") // applying
	require.True(t, h.w.applying)
	h.press("ctrl+k")
	values := h.paletteValues()
	assert.NotContains(t, values, "key:ctrl+s")
	assert.Equal(t, 1, strings.Count(strings.Join(values, " "), "key:ctrl+c"), "%v", values)
}

func TestUpAndDownDoNotMoveBetweenButtons(t *testing.T) {
	for _, move := range []string{"down", "up"} {
		h := openIn(t, [2]int{100, 30}, func(*wsHarness) {})
		h.press("d", move, "enter")
		h.run()
		assert.Len(t, h.w.doc.Rules, 2, "%s then enter deleted", move)
	}
}

func TestButtonsThatThrowWorkAwayAreRed(t *testing.T) {
	bs, _ := dialogButtons([]string{"y drop", "n cancel"})
	assert.True(t, bs[0].Danger, "Drop")
	bs, _ = dialogButtons([]string{"y reload", "n cancel"})
	assert.True(t, bs[0].Danger, "Reload")
	bs, _ = dialogButtons(newSaveConflict(nil, "m.yaml", false).Keys())
	for _, b := range bs[:2] {
		assert.True(t, b.Danger, b.Label)
	}
	bs, _ = dialogButtons([]string{"y save over it", "n cancel"})
	assert.True(t, bs[0].Danger, "Save over it")
}

func TestThePaletteHasOneRowForTheSidebar(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {60, 16}} {
		h := openIn(t, size, func(*wsHarness) {})
		h.press("ctrl+k")
		values := h.paletteValues()
		assert.Contains(t, values, "key:ctrl+b", "%v", size)
		assert.NotContains(t, values, "key:esc", "%v", size)
	}
}
