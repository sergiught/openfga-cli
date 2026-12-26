package field

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

// ‹ goes back and › on, as the arrow keys beside them do.
func TestASelectsArrowsGoTheirOwnWay(t *testing.T) {
	f := named(NewSelect("Method", []string{"one", "two", "three"}, 0))
	for _, step := range []struct{ arrow, want string }{
		{"‹", "three"}, {"‹", "two"}, {"›", "three"}, {"›", "one"},
	} {
		x, y := cellOf(t, f, step.arrow)
		press(t, f, x, y)
		assert.Equal(t, step.want, f.Values()[0], "after %s", step.arrow)
	}
	x, y := cellOf(t, f, "one")
	press(t, f, x, y)
	assert.Equal(t, "two", f.Values()[0], "a press on the choice moves on, as space does")
}

// A type put into a field gives way to one typed or pasted after it, so that
// the field never holds two.
func TestATypeTypedAfterATakenOneReplacesIt(t *testing.T) {
	form := func() *Form {
		f := named(NewSuggested("User", ""), New("Other", ""))
		f.SetSuggestions(0, []string{"organization:", "user:"})
		return f
	}
	typed := func(f *Form, s string) string {
		for _, r := range s {
			f.Update(key(string(r)))
		}
		return f.Values()[0]
	}
	// take clicks the name under the field, shown once something is typed or
	// stepped to.
	take := func(f *Form) {
		f.Update(key("ctrl+n"))
		x, y := cellOf(t, f, "organization:  user:")
		press(t, f, x, y)
		assert.Equal(t, "organization:", f.Values()[0])
	}

	f := form()
	take(f)
	assert.Equal(t, "user:beth", typed(f, "user:beth"))

	f = form()
	take(f)
	assert.Equal(t, "organization:acme", typed(f, "acme"), "a bare id keeps the type")

	f = form()
	take(f)
	f.Update(tea.PasteMsg{Content: "user:beth"})
	assert.Equal(t, "user:beth", f.Values()[0])

	f = form()
	typed(f, "org")
	f.Update(key("right"))
	assert.Equal(t, "organization:", f.Values()[0])
	assert.Equal(t, "user:beth", typed(f, "user:beth"), "taken by key")

	f = form()
	assert.Equal(t, "user:a:b", typed(f, "user:a:b"), "what was typed by hand stays")
}

// Only what is typed right behind a taken type replaces it: after any other
// change of the value, a ":" is the user's own.
func TestAChangeElsewhereEndsATakenType(t *testing.T) {
	f := named(NewSuggested("User", ""), New("Other", ""))
	f.SetSuggestions(0, []string{"organization:", "user:"})
	for _, k := range []string{"o", "r", "g", "right", "a", "c", "m", "e", "left", "left", ":"} {
		f.Update(key(k))
	}
	assert.Equal(t, "organization:ac:me", f.Values()[0])
}

// A loaded or cleared value holds no taken type.
func TestALoadedValueHoldsNoTakenType(t *testing.T) {
	form := func() *Form {
		f := named(NewSuggested("User", ""), New("Other", ""))
		f.SetSuggestions(0, []string{"organization:", "user:"})
		for _, k := range []string{"o", "r", "g", "right"} {
			f.Update(key(k))
		}
		assert.Equal(t, "organization:", f.Values()[0])
		return f
	}
	f := form()
	f.SetValues([]string{"organization:", ""})
	f.Update(key("right"))
	for _, r := range "user:x" {
		f.Update(key(string(r)))
	}
	assert.Equal(t, "organization:user:x", f.Values()[0])

	f = form()
	f.Reset()
	assert.Empty(t, f.fields[0].taken)
}

// A type completed by key is taken too when only its ":" was missing.
func TestATypeCompletedByOneLetterIsTaken(t *testing.T) {
	f := named(NewSuggested("User", ""), New("Other", ""))
	f.SetSuggestions(0, []string{"organization:", "user:"})
	for _, k := range []string{"u", "s", "e", "r", "right", "g", "r", "o", "u", "p", ":", "x"} {
		f.Update(key(k))
	}
	assert.Equal(t, "group:x", f.Values()[0])
}
