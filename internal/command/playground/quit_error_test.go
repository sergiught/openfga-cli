package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuittingFromAnErrorDialogShowsTheQuestion(t *testing.T) {
	t.Parallel()
	edited := func(t *testing.T) Model {
		m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
		m.editor.SetValue(reviewOld + "    define editor: [user]\n")
		return m
	}
	for name, start := range map[string]func(*testing.T) Model{
		"edits":   edited,
		"a write": func(t *testing.T) Model { return optimizing(t, false) },
		"rewrites": func(t *testing.T) Model {
			d, _ := writeDialog(t, referenceDSL(t), true)
			m := sized(t, d.(Model), 120, 36)
			m.opt.dialog = false
			require.Positive(t, m.unwritten())
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := start(t)
			m.setFormErr("the server said no")
			m = press(t, m, "ctrl+c")
			require.NotNil(t, m.confirm)
			assert.Contains(t, flat(m), m.confirm.title)
			assert.NotContains(t, flat(m), "the server said no")
		})
	}
}
