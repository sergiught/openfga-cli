package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestATypedTypeNeverAskedIsNotReplaced(t *testing.T) {
	for mode, label := range map[string]string{"list-users": "User type", "list-objects": "Object type"} {
		m := atRest(t, 150, 42, mode)
		at := 0
		if label == "Object type" {
			at = 2
		}
		m = press(t, m, "i")
		vals := m.qform.Values()
		vals[at] = ""
		m.qform.SetValues(vals)
		m.qform.FocusIndex(at)
		m = press(t, fieldType(t, m, "team"), "esc")
		for m.qmode != 0 {
			m = press(t, m, "[")
		}
		m.qform.SetValues([]string{"user:anne", "viewer", "document:roadmap"})
		m = press(t, m, "ctrl+s")
		require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
		m = reply(t, m, answerFor("check"))
		for queryModes[m.qmode] != mode {
			m = press(t, m, "]")
		}
		require.Equal(t, "team", m.qform.Values()[at], mode)
		assert.Contains(t, press(t, m, "u").qform.Values()[at], "team", mode)
	}
}

func TestATypeThatFollowsTheIDCountsAsAsked(t *testing.T) {
	m := press(t, atRest(t, 150, 42, "check"), "i")
	m.qform.SetValues([]string{"", "viewer", "document:roadmap"})
	m.qform.FocusIndex(0)
	m = fieldType(t, m, "user:anne")
	m = press(t, m, "ctrl+s")
	require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
	m = reply(t, m, answerFor("check"))
	for queryModes[m.qmode] != "list-users" {
		m = press(t, m, "]")
	}
	require.Equal(t, "user", m.qform.Values()[0])
	assert.Equal(t, "u", press(t, m, "u").qform.Values()[0])
}

func TestTheContextSwitchAloneLeavesTheQuestionAsked(t *testing.T) {
	for _, times := range []int{1, 2} {
		m := onSwitch(t, answeredFrom(t, "check", 2))
		for range times {
			m = press(t, m, "space")
		}
		got := fieldType(t, m, "u").qform.Values()
		assert.Equal(t, []string{"u", "viewer", "document:roadmap"}, got[:3], times)
	}

	// With text in them the switch changes what is asked, both ways.
	for _, sentOn := range []bool{true, false} {
		m := press(t, onSwitch(t, inMode(t, 150, 42, "check", buttonQueries["check"]...)), "space")
		m.qform.FocusIndex(4)
		m = fieldType(t, m, `{"a":1}`)
		m.qform.FocusIndex(3)
		if !sentOn {
			m = press(t, m, "space")
		}
		m = press(t, m, "ctrl+s")
		require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
		m = reply(t, m, answerFor("check"))
		m = press(t, onSwitch(t, m), "space")
		got := fieldType(t, m, "u").qform.Values()
		assert.Equal(t, "user:anne", got[0], sentOn)
	}
}
