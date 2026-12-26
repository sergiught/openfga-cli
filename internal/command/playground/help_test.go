package playground

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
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

// The words of OpenFGA are one line each, in every section, and the help says
// where to read more.
func TestHelpExplainsTheWords(t *testing.T) {
	for sec := range section(len(sectionNames)) {
		help := unwrapped(helpModel(110, 32, sec).helpBody())
		_, words, ok := strings.Cut(help, "WORDS ")
		if !assert.True(t, ok, "%s:\n%s", sectionNames[sec], help) {
			continue
		}
		words, _, _ = strings.Cut(words, "VERSIONS")
		for _, w := range []string{
			"store one application's own space",
			"model the rules",
			"type a kind of thing",
			"relation a way a user can be linked to an object",
			"tuple one fact",
			"user who has the relation",
			"object the thing",
			"userset ",
			"team:eng#member is everyone who is a member of team eng",
			"condition ",
			"assertion a check with the answer you expect",
			"ofga docs search <word>",
		} {
			assert.Contains(t, words, w, sectionNames[sec])
		}
	}
}

// helpKeys are the keys a row's key column names.
func helpKeys(column string) []string {
	var out []string
	switch column {
	case "1–9":
		return []string{"1", "9"}
	case "letters":
		return []string{"z"}
	case "[ ]  m":
		return []string{"[", "]", "m"}
	case "/":
		return []string{"/"}
	case "→ ctrl+n/p":
		return []string{"right", "ctrl+n", "ctrl+p"}
	case "ctrl+d/u", "ctrl+d / ctrl+u":
		return []string{"ctrl+d", "ctrl+u"}
	}
	names := map[string][]string{
		"↵": {"enter"}, "pgdn": {"pgdown"}, "→": {"right"}, "↑": {"up"}, "↓": {"down"},
		"↑↓": {"up", "down"}, "←→": {"left", "right"}, "↑↓←→": {"up", "down", "left", "right"},
	}
	for _, word := range strings.Fields(column) {
		for _, k := range strings.Split(word, "/") {
			switch {
			case k == "":
			case names[k] != nil:
				out = append(out, names[k]...)
			default:
				out = append(out, k)
			}
		}
	}
	return out
}

// unseen are the listed keys whose effect a test can't see.
var unseen = map[string]string{
	"ctrl+c": "it quits",
	"ctrl+w": "it asks why, which the walk's model has no server for",
}

// changes is whether pressing k on the state open builds does something, there
// or after first moving away from the end that k leads to.
func changes(t *testing.T, open walkState, size [2]int, first []string, k string) bool {
	t.Helper()
	for _, before := range [][]string{nil, {"down"}, {"pgdown"}, {"end"}, {"right"}, {"down", "down"}} {
		m := open(t, size[0], size[1])
		for _, p := range append(append([]string{}, first...), before...) {
			m = press(t, m, p)
		}
		screen, was := m.View().Content, state(m)
		if k == "wheel" {
			m.View()
			nm, cmd := m.Update(tea.MouseWheelMsg{X: size[0] / 2, Y: size[1] / 2, Button: tea.MouseWheelDown})
			if m = nm.(Model); cmd != nil || m.View().Content != screen {
				return true
			}
			continue
		}
		nm, cmd := m.Update(key(k))
		if m = nm.(Model); cmd != nil || m.View().Content != screen || state(m) != was {
			return true
		}
	}
	return false
}

// Every key ? lists does something where the person is.
func TestEveryKeyTheHelpListsWorksThere(t *testing.T) {
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	states := walkStates(t)
	size := [2]int{40, 12} // small, so there is something to scroll
	// Each section with something in it, and each view that takes its keys.
	// The editor has a test of its own.
	for _, name := range []string{
		"Profiles", "Stores", "Model", "weighted graph", "definition open", "card expanded", "review",
		"benchmark running", "benchmark result", "Tuples", "Changes", "Tuple Queries", "query listed", "query tree",
		"Assertions", "Tests", "tests coverage", "API Logs",
	} {
		m := states[name](t, size[0], size[1])
		section, global := m.helpRows()
		for _, row := range append(section, global...) {
			var first []string
			if strings.Contains(row[1], "while editing") && !strings.Contains(row[1], "not while editing") &&
				!strings.Contains(row[1], "too)") {
				first = []string{"enter"} // the key of the fields, not of the answer
			}
			if strings.Contains(row[1], "suggested") {
				first = []string{"enter", "ctrl+u"} // something to complete
			}
			for _, k := range helpKeys(row[0]) {
				if unseen[k] != "" || k == fmt.Sprint(m.section+1) {
					continue
				}
				typed := first
				if strings.Contains(row[1], "suggested") && k == "right" {
					typed = append(slices.Clone(first), "u") // one to accept
				}
				assert.True(t, changes(t, states[name], size, typed, k), "%s: ? lists %q (%s), which does nothing", name, k, row[1])
			}
		}
	}
}

// Under a view that takes over a section's keys, ? leaves the section's out.
func TestHelpOfASubViewLeavesOutTheSectionBelow(t *testing.T) {
	states := walkStates(t)
	for state, c := range map[string]struct {
		title     string
		has, lack []string
	}{
		"review":           {"MODEL · OPTIMIZE", []string{"accept a rewrite", "back to graph"}, []string{"edit DSL", "switch model", "insert → normal", "substitute"}},
		"benchmark result": {"MODEL · BENCHMARK", []string{"run the benchmark again", "back to graph"}, []string{"edit DSL", "accept a rewrite", "substitute"}},
		"query tree":       {"TUPLE QUERIES · WHY", []string{"close the tree", "granting path"}, []string{"edit query", "recent queries", "next / previous mode"}},
		"tests coverage":   {"TESTS · COVERAGE", []string{"run all tests"}, []string{"show test explanation"}},
		"Model":            {"MODEL", []string{"edit DSL", ":help"}, []string{"accept a rewrite", "substitute", "insert → normal"}},
	} {
		help := unwrapped(states[state](t, 150, 42).helpBody())
		assert.Truef(t, strings.HasPrefix(help, c.title+" "), "%s: titled %.40q, want %q", state, help, c.title)
		keys, _, _ := strings.Cut(help, "WORDS ")
		for _, w := range c.has {
			assert.Contains(t, keys, w, state)
		}
		for _, w := range c.lack {
			assert.NotContains(t, keys, w, state)
		}
	}
}

// ":help" lists the editor's keys and no others, and leaves the text as it was.
func TestTheEditorHasItsOwnHelp(t *testing.T) {
	m := walkStates(t)["editor"](t, 150, 42)
	text := m.editor.Value()
	for _, k := range []string{":", "h", "e", "l", "p", "enter"} {
		m = press(t, m, k)
	}
	require.True(t, m.helpOpen, "%s", ansi.Strip(m.View().Content))
	help := unwrapped(m.helpBody())
	assert.True(t, strings.HasPrefix(help, "MODEL · EDIT DSL (vim keys) This is the model written as text"), help)
	keys, _, _ := strings.Cut(help, "WORDS ")
	for _, w := range []string{"substitute, close, discard", "insert → normal mode", ":help", "ctrl+c"} {
		assert.Contains(t, keys, w)
	}
	for _, w := range []string{"switch model", "command palette", "jump to a section"} {
		assert.NotContains(t, keys, w)
	}
	m = press(t, m, "esc")
	assert.False(t, m.helpOpen)
	assert.True(t, m.editorOpen)
	assert.Equal(t, text, m.editor.Value())
}

// The keys of a dialog and of a picker are theirs: ? does not open over them.
func TestHelpDoesNotOpenOverAPickerOrADialog(t *testing.T) {
	states := walkStates(t)
	for _, name := range []string{"model picker", "history picker", "write dialog", "apply review"} {
		m := press(t, states[name](t, 150, 42), "?")
		assert.False(t, m.helpOpen, name)
	}
}

// The mouse is captured, and ? says how to select text all the same.
func TestHelpSaysHowToSelectText(t *testing.T) {
	for sec := range section(len(sectionNames)) {
		assert.Contains(t, unwrapped(helpModel(110, 32, sec).helpBody()),
			"MOUSE shift+drag selects text (macOS: option or fn)", sectionNames[sec])
	}
}
