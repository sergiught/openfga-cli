package playground

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// With no folder open there is nothing to count.
func TestNoOpenFolderCountsNoFiles(t *testing.T) {
	for _, dir := range []string{t.TempDir(), testFolder(t, goodManifest)} {
		t.Chdir(dir)
		view := plainView(onTests(t, 200, 40))
		assert.NotContains(t, view, "0 files")
		assert.NotContains(t, view, "0 tests")
		assert.NotContains(t, view, "model test files in")
	}
}

func TestAddingWithNoOpenFolderNamesTheNextStep(t *testing.T) {
	for want, dir := range map[string]string{
		"Press ↵ to open this folder's tests first.":                   testFolder(t, goodManifest),
		"There is no test folder yet. ofga model test init makes one.": t.TempDir(),
	} {
		t.Chdir(dir)
		m := press(t, onTests(t, 141, 38), "a")
		assert.Equal(t, want, m.status)
		assert.Contains(t, spoken(plainView(m)), strings.Join(strings.Fields(want)[:3], " "))
	}
}

func TestAnOpenFolderWithoutTestFilesSaysSo(t *testing.T) {
	dir := testFolder(t, "version: 1\nmodel: model.fga\ntests: []\n")
	require.NoError(t, os.Remove(filepath.Join(dir, "docs.test.yaml")))
	t.Chdir(dir)
	for _, size := range [][2]int{{141, 38}, {80, 24}, {60, 16}} {
		m := press(t, onTests(t, size[0], size[1]), "enter")
		require.NotNil(t, m.wb.workspace)
		view := plainView(m)
		assert.Contains(t, view, "This folder has no test files yet.", "%v", size)
		assert.Contains(t, view, "a adds one.", "%v", size)
		assert.NotContains(t, view, "ofga model test", "%v", size)
	}
}

// A run the button started that failed leaves nothing to jump to later.
func TestAFailedFirstRunDoesNotMoveALaterSelection(t *testing.T) {
	t.Chdir(testFolder(t, goodManifest))
	m := press(t, onTests(t, 141, 38), "enter")
	m = feed(t, m, testsRanMsg{gen: m.wb.runGen, err: errors.New("no answer")})
	m = opened(t, m, "t")
	_, test := m.selectedTest()
	assert.Empty(t, test, "the file stays selected")
}

func TestTheServersTimeIsShownAsItWasSent(t *testing.T) {
	for sent, want := range map[string]string{
		"0": "server <1ms", "3": "server 3ms", "999": "server 999ms", "1000": "server 1.0s", "1234": "server 1.2s",
	} {
		e := request("GET", "/stores", 200)
		e.Elapsed, e.ServerQueryDuration = time.Millisecond, sent
		assert.Contains(t, ansi.Strip(apiLogStatusLine(e)), want, sent)
	}
}

func TestEveryRequestTabHasItsOwnName(t *testing.T) {
	for w, want := range map[int][]string{
		33: {"Sent head", "Sent", "Got head", "Got"},
		36: {"Sent head", "Sent", "Got head", "Got"},
		39: {"Sent head", "Sent", "Got head", "Got"},
		40: {"Req hdr", "Req body", "Resp hdr", "Resp body"},
		42: {"Req head", "Req body", "Resp head", "Resp body"},
	} {
		got := ansi.Strip(apiLogTabStrip(3, w))
		assert.NotContains(t, got, "\n", "width %d", w)
		assert.Equal(t, strings.Fields(strings.Join(want, " ")), strings.Fields(got), "width %d", w)
	}
}

// Looking at the editor while the write is on its way must not put the old
// model back over what was sent.
func TestEditingDuringAWriteKeepsWhatWasSent(t *testing.T) {
	for name, typed := range map[string]string{"nothing typed since": "", "typed since": " "} {
		m := editorOn(t, goodModel, 150, 42)
		m.modelDSL, m.modelIsLatest = goodModel, true
		m.editor.SetValue(goodModel + "\n    define editor: [user]")
		sent := m.editor.Value()
		m = feed(t, m, key("ctrl+s"))
		if m.review != nil {
			m = press(t, m, "enter")
		}
		require.True(t, m.modelApplying, name)
		m = keysIn(t, m, typed)
		closed, _ := m.closeEditor(true)
		m = press(t, closed.(Model), "e")
		require.True(t, m.editorOpen, name)
		assert.Equal(t, sent, m.editor.Value(), name)

		origin := m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen)
		failed := feed(t, m, modelAppliedMsg{origin: origin, err: errors.New("refused by the server")})
		assert.Equal(t, sent, failed.editor.Value(), name)
		assert.Contains(t, seen(failed), "refused by the server", name)

		// Written, the editor closes as it would have.
		written := feed(t, m, modelAppliedMsg{origin: origin, modelID: "model-2"})
		assert.False(t, written.editorOpen, name)
	}
}
