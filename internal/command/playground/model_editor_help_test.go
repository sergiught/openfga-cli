package playground

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

const brokenModel = `model
  schema 1.1

type user

type doc
  relations
    define viewer: [user] or`

const goodModel = `model
  schema 1.1

type user

type doc
  relations
    define owner: [user]
    define viewer: [user] or owner`

// settled feeds the keys of s and runs the check of the text they leave.
func settled(t *testing.T, m Model, s string) Model {
	t.Helper()
	m = keysIn(t, m, s)
	next, cmd := m.Update(editorDiagMsg{rev: m.editor.Revision()})
	if cmd != nil {
		next, _ = next.Update(cmd())
	}
	return next.(Model)
}

func TestTheEditorSaysAParserErrorPlainly(t *testing.T) {
	m := editorOn(t, brokenModel, 150, 42)
	assert.Contains(t, seen(m), `error line 8, col 29: A relation is missing after "or".`)
}

func TestTheErrorLineGoesWhenTheTextIsRightAgain(t *testing.T) {
	m := editorOn(t, goodModel, 150, 42)
	m.editor.SetCursor(vimedit.Pos{Row: 8, Col: 0})
	// What a refusal leaves under the editor.
	next, _ := m.Update(modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), err: errors.New("refused by the server")})
	m = next.(Model)
	assert.Contains(t, seen(m), "error: refused by the server")
	m = settled(t, m, " ")
	assert.NotContains(t, seen(m), "refused by the server")
}

func TestApplyingABrokenModelGoesToTheError(t *testing.T) {
	for name, apply := range map[string]func(Model) Model{
		"ctrl+s": func(m Model) Model { return feed(t, m, key("ctrl+s")) },
		":w":     func(m Model) Model { return keysIn(t, m, ":w\r") },
		"button": func(m Model) Model { return clickText(t, m, "Apply") },
	} {
		m := editorOn(t, goodModel, 150, 42)
		m.modelIsLatest = true
		// Broken and applied before the check of the text has run.
		m.editor.SetCursor(vimedit.Pos{Row: 8, Col: 99})
		m = keysIn(t, m, " or")
		m.editor.SetCursor(vimedit.Pos{})
		if name == ":w" {
			m = normalMode(t, m)
			m = feed(t, keysIn(t, m, ":w"), key("enter"))
		} else {
			m = apply(m)
		}
		assert.False(t, m.modelApplying, name)
		assert.True(t, m.editorOpen, name)
		assert.Equal(t, 8, m.editor.Cursor().Row, name)
		assert.Contains(t, seen(m), "Line 9 needs fixing first", name)
	}
}

func TestAnUnknownRelationIsNamedOnceItIsTyped(t *testing.T) {
	const unknown = "doc has no relation own, it has: owner, viewer"
	m := editorOn(t, strings.Replace(goodModel, " or owner", "", 1), 150, 42)
	m.editor.SetCursor(vimedit.Pos{Row: 8, Col: 99})
	m.editor.HandleKey(vimedit.Key{Name: "right"})
	m = settled(t, m, " or own")
	assert.NotContains(t, seen(m), "no relation", "the word is still being typed")
	assert.NotContains(t, seen(m), "▸9")
	m = settled(t, m, " ")
	assert.Contains(t, seen(m), unknown)
	m = settled(t, feed(t, m, key("backspace")), "")
	assert.NotContains(t, seen(m), "no relation", "back on the word")
	m = normalMode(t, m)
	assert.Contains(t, seen(m), unknown, "normal mode types nothing")
}

func TestApplyShowsTheNameUnderTheCursor(t *testing.T) {
	m := editorOn(t, strings.Replace(goodModel, " or owner", "", 1), 150, 42)
	m.editor.SetCursor(vimedit.Pos{Row: 8, Col: 99})
	m.editor.HandleKey(vimedit.Key{Name: "right"})
	m = keysIn(t, m, " or own")
	m = feed(t, m, key("ctrl+s"))
	assert.Contains(t, seen(m), "doc has no relation own, it has: owner, viewer")
}

func TestTheFooterSaysHowToGetBackInNormalMode(t *testing.T) {
	// The footer parts its hints by space.
	const want = "NORMAL: i to type u undo ctrl+s apply esc close"
	foot := func(m Model) string {
		lines := strings.Split(seen(m), "\n")
		return strings.Join(strings.Fields(lines[len(lines)-1]), " ")
	}
	m := editorOn(t, goodModel, 150, 42)
	m = keysIn(t, m, "x")
	m = normalMode(t, m)
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m = sized(t, m, size[0], size[1])
		assert.Contains(t, foot(m), want, "at %v", size)
	}
	// Half a command: esc drops it and closes nothing.
	m = keysIn(t, m, "d")
	assert.Contains(t, foot(m), "esc cancel")
	assert.NotContains(t, foot(m), "esc close")
}

// The rule a card cuts is read in full in the panel under the diagram.
func TestALongRuleWrapsInThePanel(t *testing.T) {
	m := openWithDefinition(t, "github", 80, 24).(Model)
	for m.graphSel != "repo" {
		m = press(t, m, "tab")
	}
	lines := m.graphDetail(60)
	for _, l := range lines {
		assert.LessOrEqual(t, ansi.StringWidth(l), 60, "%q", ansi.Strip(l))
	}
	assert.Contains(t, words(strings.Join(lines, "\n")),
		"define reader: [user, team#member] or triager or repo_reader from owner")
}

// The line under the editor names one error: pressing it goes to that one.
func TestPressingTheErrorLineGoesToTheErrorItShows(t *testing.T) {
	m := editorOn(t, goodModel+"\n    define editor: [user] or chief", 150, 42)
	m.editor.SetCursor(vimedit.Pos{Row: 8, Col: 99})
	m.editor.HandleKey(vimedit.Key{Name: "right"})
	m = settled(t, m, " or bos")
	require.Contains(t, seen(m), "error line 10", "the name being typed is held back")
	m = clickID(t, m, "do:editor-error")
	assert.Equal(t, 9, m.editor.Cursor().Row)
}

func TestAnUnknownTypeIsNamedOnceItIsTyped(t *testing.T) {
	const unknown = `undefined type "tea"`
	m := editorOn(t, goodModel, 150, 42)
	// Between the "r" of user and the "]" of the last rule.
	m.editor.SetCursor(vimedit.Pos{Row: 8, Col: len("    define viewer: [user")})
	m = settled(t, m, ", tea")
	assert.NotContains(t, seen(m), "undefined type", "the word is still being typed")
	m = normalMode(t, m)
	assert.Contains(t, seen(m), unknown)
}

// A narrow footer gives up undo before apply.
func TestANarrowFooterKeepsApply(t *testing.T) {
	m := editorOn(t, goodModel, 150, 42)
	m = normalMode(t, keysIn(t, m, "x"))
	m = sized(t, m, 48, 16)
	lines := strings.Split(seen(m), "\n")
	foot := strings.Join(strings.Fields(lines[len(lines)-1]), " ")
	assert.Contains(t, foot, "NORMAL: i to type ctrl+s apply")
	assert.NotContains(t, foot, "u undo")
}
