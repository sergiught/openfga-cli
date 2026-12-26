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
