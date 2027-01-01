package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const firstMessage = "This is a sandbox with sample data. Press 3 to see a model, 6 to ask a question, ? for help."

func TestFirstMessageWords(t *testing.T) {
	assert.Equal(t, firstMessage, chipWords(t, hinted(t, 141, 38, SandboxOptions{}, samples)))
	// A kept sandbox may hold only stores of the person's own, or none: it does
	// not say there is sample data then.
	said := chipWords(t, hinted(t, 141, 38, SandboxOptions{}, storesCalled("mine")))
	assert.Equal(t, "This is a sandbox. Press 3 to see a model, 6 to ask a question, ? for help.", said)
	// With no store there is nothing to see or ask, so adding one comes first.
	said = chipWords(t, hinted(t, 141, 38, SandboxOptions{}, storesCalled()))
	assert.Equal(t, "This is a sandbox with no stores. Press 2 to add one, ? for help.", said)
}

// What the message stands on is empty, so it hides nothing to read.
func TestFirstMessageCoversNoText(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}, {141, 38}, {200, 49}} {
		m := hinted(t, size[0], size[1], SandboxOptions{}, samples)
		// The panel beside the list, as full as a sample store makes it.
		ov := &storeOverview{types: 3, relations: 12, tuples: 9, byType: []typeCount{{"repo", 4}, {"team", 3}, {"organization", 2}}}
		for _, user := range []string{"anne", "beth", "charles", "diane", "erik"} {
			ov.feed.changes = append(ov.feed.changes, openfga.TupleChange{TupleKey: openfga.TupleKey{
				User: "user:" + user, Relation: "member", Object: "team:openfga/backend",
			}})
		}
		tm, _ := m.Update(overviewLoadedMsg{storeID: "s0", ov: ov})
		m = tm.(Model)
		require.True(t, m.toasts.Active())
		with := strings.Split(plainView(m), "\n")
		m.toasts.Drop(hintToast)
		without := strings.Split(plainView(m), "\n")

		require.Len(t, with, len(without))
		for y := range with {
			a, b := []rune(with[y]), []rune(without[y])
			for x, r := range b {
				if r != ' ' && (x >= len(a) || a[x] != r) {
					t.Errorf("%v: row %d is covered: %q over %q", size, y, with[y], without[y])
					break
				}
			}
		}
	}
}
