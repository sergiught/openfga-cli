package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

// unwrapped is text with its wrapping undone.
func unwrapped(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), " ") }

// ? says what the view in front is for before it lists a key.
func TestHelpOpensWithTheIdeaOfTheView(t *testing.T) {
	states := walkStates(t)
	for state, want := range map[string]string{
		"Profiles":            "A profile is a saved connection",
		"Stores":              "A store is one application's own space",
		"Model":               "The model is the rules",
		"weighted graph":      "The cost view marks",
		"review":              "The optimizer suggests rewrites",
		"benchmark result":    "The benchmark measures",
		"Tuples":              "A tuple is one fact",
		"Changes":             "This is the history of the store's tuples",
		"Tuple Queries":       "Here you ask the model and the tuples a question",
		"query tree":          "This shows why the check was answered",
		"Assertions":          "An assertion is a check with the answer you expect",
		"Tests":               "A test file holds its own tuples",
		"tests coverage":      "Coverage shows",
		"API Logs":            "the requests this program sent",
		"editor":              "This is the model written as text",
		"sidebar focus Model": "The model is the rules",
	} {
		for _, size := range [][2]int{{150, 42}, {40, 12}} {
			m := states[state](t, size[0], size[1])
			m.helpOpen = true
			body := unwrapped(m.helpBody())
			at := strings.Index(body, want)
			if assert.GreaterOrEqual(t, at, 0, "%s at %v:\n%s", state, size, body) {
				// Only the name of the view may stand before it.
				assert.Less(t, at, 40, "%s at %v: not first:\n%s", state, size, body)
			}
		}
	}
}
