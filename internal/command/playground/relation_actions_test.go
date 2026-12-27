package playground

// What can be done with the open relation: its two buttons, c and w, and the
// footer and ? that name the keys.

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// readerOpen is the github sample with the panel on repo#reader.
func readerOpen(t *testing.T, w, h int) Model {
	t.Helper()
	m := pressAll(t, githubOpen(t, w, h), "enter", "down", "down", "down", "down", "down")
	require.Contains(t, seen(m), "repo#reader ╱")
	return m
}

func typeIn(t *testing.T, m Model, text string) Model {
	t.Helper()
	for _, r := range text {
		m = press(t, m, string(r))
	}
	return m
}

// rowOf is the screen row that text is first on.
func rowOf(t *testing.T, m Model, text string) int {
	t.Helper()
	i := slices.IndexFunc(strings.Split(seen(m), "\n"), func(l string) bool { return strings.Contains(l, text) })
	require.GreaterOrEqual(t, i, 0, "no %q in\n%s", text, seen(m))
	return i
}

func TestThePanelsButtonsStandAtItsFoot(t *testing.T) {
	m := readerOpen(t, 141, 38)
	assert.GreaterOrEqual(t, rowOf(t, m, "Write a tuple"), 38-4, seen(m))
	assert.Equal(t, rowOf(t, m, "Check"), rowOf(t, m, "Write a tuple"))

	short := readerOpen(t, 141, 20)
	foot := rowOf(t, short, "Write a tuple")
	require.Contains(t, seen(short), "A tuple can give it to")
	short = press(t, short, "pgdown")
	require.NotContains(t, seen(short), "A tuple can give it to", "the body did not scroll")
	assert.Equal(t, foot, rowOf(t, short, "Write a tuple"))
}

// The body scrolls to its last row above the buttons.
func TestTheWholeBodyCanBeReadAboveTheButtons(t *testing.T) {
	m := pressAll(t, readerOpen(t, 141, 20), "pgdown", "pgdown", "pgdown")
	rows := strings.Split(seen(m), "\n")
	foot := rowOf(t, m, "Write a tuple")
	assert.Contains(t, strings.Join(rows[:foot], "\n"), "organization#member")
	assert.Contains(t, rows[foot-1], "│", "the scrollbar ends above the buttons' blank row:\n"+seen(m))
}

func TestCChecksTheOpenRelation(t *testing.T) {
	for name, do := range map[string]func(Model) Model{
		"c":      func(m Model) Model { return press(t, m, "c") },
		"button": func(m Model) Model { return clickText(t, m, "Check") },
	} {
		t.Run(name, func(t *testing.T) {
			m := do(readerOpen(t, 141, 38))
			require.Equal(t, secQuery, m.section, seen(m))
			m = typeIn(t, m, "user:anne")
			assert.Equal(t, []string{"user:anne", "reader", "repo:"}, m.qform.Values()[:3])
			assert.Equal(t, "check", queryModes[m.qmode])
			assert.Zero(t, m.queryPendingGen, "nothing is asked yet")
		})
	}
}

func TestEscFromTheCheckComesBackToTheOpenRelation(t *testing.T) {
	m := pressAll(t, readerOpen(t, 141, 38), "c", "esc", "esc")
	assert.Contains(t, seen(m), "repo#reader ╱")
	assertWalkedInView(t, m)
}

func TestTheOpenRelationIsKeptBehindAnotherSection(t *testing.T) {
	m := pressAll(t, readerOpen(t, 141, 38), "4", "3")
	assert.Contains(t, seen(m), "repo#reader ╱")
	assertWalkedInView(t, m)
}

func TestWWritesATupleOnTheOpenRelation(t *testing.T) {
	for name, do := range map[string]func(Model) Model{
		"w":      func(m Model) Model { return press(t, m, "w") },
		"button": func(m Model) Model { return clickText(t, m, "Write a tuple") },
	} {
		t.Run(name, func(t *testing.T) {
			m := do(readerOpen(t, 141, 38))
			require.Equal(t, formWriteTuple, m.formKind, seen(m))
			m = typeIn(t, m, "user:anne")
			assert.Equal(t, []string{"user:anne", "reader", "repo:"}, m.form.Values()[:3])
			m = press(t, m, "enter")
			assert.Equal(t, formWriteTuple, m.formKind, "the first ↵ does not write")
			assert.False(t, m.tupleMutating)
			m = press(t, m, "esc")
			if m.formKind != formNone { // it asks before what was typed is lost
				m = press(t, m, "y")
			}
			assert.Contains(t, seen(m), "repo#reader ╱")
		})
	}
}

func TestARelationNoTupleCanNameOffersNoWrite(t *testing.T) {
	g := dslGraph(t, "type doc\n  relations\n    define editor: [user]\n    define viewer: editor\n")
	m := feed(t, playground(t, 141, 38), modelLoadedMsg{modelID: "d", graph: *g})
	m = press(t, m, "3")
	m.graphSel = "doc"
	m = press(t, m, "enter")
	require.Contains(t, seen(m), "doc#editor ╱")
	assert.Contains(t, seen(m), "Write a tuple")

	m = press(t, m, "down")
	require.Contains(t, seen(m), "doc#viewer ╱")
	assert.Contains(t, seen(m), "Check")
	assert.NotContains(t, seen(m), "Write a tuple")
	m = press(t, m, "w")
	assert.Equal(t, formNone, m.formKind)
}

func TestTheModelFooter(t *testing.T) {
	m := githubOpen(t, 141, 38)
	assert.Equal(t, "↵ open   tab next type   d definition   m versions   o optimize   v cost   ? help", statusHints(m))

	m = press(t, m, "enter")
	assert.Equal(t, "↑↓ relation   → look inside   tab next type   esc close   ? help", statusHints(m))
}

// statusHints is the status row right of the command bar's hint.
func statusHints(m Model) string {
	row := statusRow(m)
	if _, after, ok := strings.Cut(row, "ctrl+k"); ok {
		row = after
	}
	return strings.TrimSpace(row)
}

func TestTheModelFooterInSmallWindows(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		m := githubOpen(t, size[0], size[1])
		assert.Contains(t, statusRow(m), "↵ open", "%v", size)
		assert.Contains(t, statusRow(m), "tab next type", "%v", size)

		m = press(t, m, "enter")
		assert.Contains(t, statusRow(m), "↑↓ relation", "%v", size)
		assert.Contains(t, statusRow(m), "esc close", "%v", size)
		assert.Contains(t, seen(m), "Write a tuple", "%v", size)
	}
}

func TestHelpNamesTheKeysOfAnOpenRelation(t *testing.T) {
	m := press(t, readerOpen(t, 200, 49), "?")
	assert.Contains(t, seen(m), "check the open relation")
	assert.Contains(t, seen(m), "write a tuple on it")
}

func TestALongNameUnderUsedByKeepsBothEnds(t *testing.T) {
	e := fga.Explanation{Type: "doc", Relation: "viewer", UsedBy: []fga.RelationRef{
		{Type: "organization_with_a_long_name", Relation: "can_read_every_document"},
	}}
	var text []string
	for _, row := range relationRows(e, 30, 100, -1) {
		text = append(text, ansi.Strip(row.text))
	}
	all := strings.Join(text, "\n")
	assert.Contains(t, all, "organization_")
	assert.Contains(t, all, "_document")
}
