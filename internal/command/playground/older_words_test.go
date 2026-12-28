package playground

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/modeldiff"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func TestASmallReviewCountsTheThingsThatWillBeGone(t *testing.T) {
	one := applyReview{gone: []string{"type billing"}, assertionsRead: true}
	two := applyReview{gone: []string{"type billing", "type folder"}, assertionsRead: true}

	assert.Equal(t, "1 thing will be gone", one.counts())
	assert.Equal(t, "2 things will be gone", two.counts())
}

// Neither "older" nor "newest" was learned of the open version, and the newest
// is not read either: the title claims neither.
func TestTheTitleDoesNotCallAVersionOlderWithoutKnowing(t *testing.T) {
	down := &atomic.Bool{}
	down.Store(true)
	m, _ := olderEditing(t, 120, 36, reviewNewest, down)
	m.modelIsOlder = false

	m, cmd := save(t, m, added)
	assert.Contains(t, seen(m), "Apply this model?", "while the newest is read")

	m = newestAnswered(t, m, cmd)
	assert.Contains(t, seen(m), "Apply this model?", "after the read failed")
	assert.NotContains(t, seen(m), "older model")
	assert.NotContains(t, seen(m), "older version")
	assert.Contains(t, seen(m), "Changes from the version you opened")
	assert.Equal(t, "Apply [Cancel]", buttons(m))
	assert.Contains(t, oneLine(m), "r tries again.")

	down.Store(false)
	m, cmd = send(t, m, key("r"))
	assert.Contains(t, seen(m), "Apply this model?", "while it is read again")
	m = newestAnswered(t, m, cmd)
	assert.Contains(t, seen(m), "Write an older model as the newest?")
}

// A note under one version says nothing about where the others are.
func TestPickerKeepsTheNoteOnlyUnderTwoVersions(t *testing.T) {
	t.Parallel()
	noteSeen := false
	for h := 12; h <= 38; h++ {
		m := picking(t, 60, h, "v2", false, nil, threeVersions(t)...)
		rows := boxText(m)
		box := strings.Join(rows, "\n")
		i := -1
		for n, r := range rows {
			if strings.Contains(r, "Since the version before:") {
				i = n
			}
		}
		if i < 0 {
			continue
		}
		noteSeen = true
		assert.Contains(t, box, "v3", "height %d", h)
		assert.Contains(t, box, "v2", "height %d", h)
		// One blank row over the note, right under a version's second row.
		assert.Empty(t, rows[i-1], "height %d:\n%s", h, box)
		assert.Contains(t, rows[i-2], "schema", "height %d:\n%s", h, box)
	}
	assert.True(t, noteSeen)

	m := picking(t, 60, 15, "v2", false, nil, threeVersions(t)...)
	assert.NotContains(t, plainView(m), "Since the version before:")
}

func TestPickerNoteIsPlainASCIIWithGlyphsOff(t *testing.T) {
	before := icons.Current()
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(before) })

	row := ansi.Strip(changesRow([]versionChange{
		{sign: "~", name: "schema version 1.1 → 1.2"},
		{sign: "−", name: "folder#owner", removes: true},
	}, 80))
	assert.Equal(t, "~ schema version 1.1 -> 1.2  - folder#owner", row)

	cut := ansi.Strip(changesRow([]versionChange{{sign: "−", name: "folder#owner"}}, 8))
	assert.Equal(t, "- fol...", cut)
}

func TestPickerNamesEachChangedThingOnce(t *testing.T) {
	got := versionChanges([]modeldiff.Entry{
		{Kind: modeldiff.SchemaVersionChanged, Detail: "schema version 1.1 → 1.2"},
		{Kind: modeldiff.ConditionRemoved, Condition: "old"},
		{Kind: modeldiff.ConditionExpressionChanged, Condition: "kept"},
		{Kind: modeldiff.ConditionParamAdded, Condition: "kept"},
		{Kind: modeldiff.DirectTypeRemoved, Type: "document", Relation: "viewer"},
		{Kind: modeldiff.DirectTypeAdded, Type: "document", Relation: "viewer"},
		{Kind: modeldiff.ConditionAdded, Condition: "new"},
	})

	assert.Equal(t, []versionChange{
		{sign: "+", name: "condition new"},
		{sign: "~", name: "schema version 1.1 → 1.2"},
		{sign: "~", name: "condition kept"},
		{sign: "~", name: "document#viewer", removes: true},
		{sign: "−", name: "condition old", removes: true},
	}, got)
}

func TestPickerDrawsWhatIsRemovedInRed(t *testing.T) {
	row := changesRow([]versionChange{{sign: "+", name: "type a"}, {sign: "−", name: "type b", removes: true}}, 80)

	assert.Contains(t, row, viz.Fg(style.Fg, "+ type a"))
	assert.Contains(t, row, viz.Fg(style.Red, "− type b"))
}

func TestPickerCutsAChangeThatDoesNotFitAlone(t *testing.T) {
	row := changesRow([]versionChange{{sign: "+", name: "type organisation"}, {sign: "+", name: "type b"}}, 16)

	assert.Equal(t, "+ type…  +1 more", ansi.Strip(row))
}
