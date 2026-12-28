package playground

import (
	"fmt"
	"regexp"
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

// ? says what the view in front is for, under its own heading after the keys.
func TestHelpTellsTheIdeaOfTheViewAfterItsKeys(t *testing.T) {
	t.Parallel()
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
			_, about, _ := strings.Cut(body, "ABOUT ")
			at := strings.Index(about, want)
			if assert.GreaterOrEqual(t, at, 0, "%s at %v:\n%s", state, size, body) {
				assert.Less(t, at, 40, "%s at %v: the prose does not start with it:\n%s", state, size, body)
			}
		}
	}
}

// The idea is told in three sentences at most.
func TestHelpIdeaIsShort(t *testing.T) {
	onEveryScreen(t, func(t *testing.T, name string, m Model) {
		idea := m.helpIdea()
		ends := len(sentenceEnd.FindAllString(idea, -1))
		assert.Truef(t, ends >= 1 && ends <= 3, "%s: %d sentences: %s", name, ends, idea)
	})
}

var sentenceEnd = regexp.MustCompile(`[.?!]( |$)`)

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

// fieldText is what stands in the fields that a letter can land in.
func fieldText(m Model) string {
	var out []string
	if m.qform != nil {
		out = append(out, m.qform.Values()...)
	}
	if m.form != nil {
		out = append(out, m.form.Values()...)
	}
	if lst := m.activeList(); lst != nil {
		out = append(out, lst.Model.FilterValue())
	}
	return strings.Join(append(out, m.wb.newPromptInput), "\x00")
}

// typedIn is whether all that k did to the fields is to be typed into one.
func typedIn(before, after, k string) bool {
	return len([]rune(k)) == 1 && len(after) == len(before)+len(k) && strings.Count(after, k) == strings.Count(before, k)+1
}

// answers is whether cmd has more to say than that time passes.
func answers(cmd tea.Cmd) bool {
	var queue []tea.Msg
	collectCmd(cmd, &queue)
	return slices.ContainsFunc(queue, func(msg tea.Msg) bool {
		kind := strings.ToLower(fmt.Sprintf("%T", msg))
		return !strings.Contains(kind, "cursor.") && !strings.Contains(kind, "blink") && !strings.Contains(kind, "tick")
	})
}

// changes is whether pressing k on the state open builds does what row says,
// there or after first moving away from the end that k leads to. A letter that
// only lands in a field is not what a command key does.
func changes(t *testing.T, open walkState, size [2]int, first []string, row [2]string, k string) bool {
	t.Helper()
	for _, before := range [][]string{nil, {"down"}, {"up"}, {"pgdown"}, {"end"}, {"right"}, {"down", "down"}} {
		m := open(t, size[0], size[1])
		for _, p := range first {
			m = press(t, m, p)
		}
		focus, sec := m.focus, m.section
		for _, p := range before {
			m.View() // what scrolls is found on the frame
			m = press(t, m, p)
		}
		// Moving first must not lead to a view where other keys are listed.
		m.View()
		section, global := m.helpRows()
		if before != nil && (m.focus != focus || m.section != sec || !slices.Contains(append(section, global...), row)) {
			continue
		}
		screen, was, typed, editing := m.View().Content, state(m), fieldText(m), m.editing
		var msg tea.Msg = key(k)
		if k == "wheel" {
			x := size[0] / 2
			if before != nil {
				x = size[0] / 3 // over the list, where a detail stands beside it
			}
			msg = tea.MouseWheelMsg{X: x, Y: size[1] / 2, Button: tea.MouseWheelDown}
		}
		loading := m.sectionLoading(sec)
		nm, cmd := m.Update(msg)
		m = nm.(Model)
		// Only the rows about the fields put the keys into them; opening the
		// form's section does too.
		if row[0] != "letters" && !strings.Contains(row[1], "fields and buttons") && !strings.Contains(row[1], "edit query") && !strings.HasPrefix(row[1], "open the section") &&
			(typedIn(typed, fieldText(m), k) || !editing && m.editing && k != "ctrl+s") {
			continue
		}
		if m.View().Content != screen || state(m) != was || m.sectionLoading(sec) != loading || answers(cmd) {
			return true
		}
	}
	return false
}

// dead are the keys ? lists in the state open builds that do nothing there.
func dead(t *testing.T, open walkState, size [2]int) []string {
	t.Helper()
	m := open(t, size[0], size[1])
	m.View() // what is listed goes by the frame the person sees
	section, global := m.helpRows()
	var out []string
	for _, row := range append(section, global...) {
		var first []string
		if strings.Contains(row[1], "while editing") && !strings.Contains(row[1], "not while editing") &&
			!strings.Contains(row[1], "too)") {
			first = []string{"enter"} // the key of the fields, not of the answer
		}
		// ? also opens over a question nobody has typed in, and lists what
		// works once the fields are left.
		if m.typingInQuery() && first == nil {
			first = []string{"esc"}
		}
		if strings.Contains(row[1], "suggested") {
			first = []string{"enter", "ctrl+u"} // something to complete
		}
		if strings.Contains(row[1], "empty the field") {
			first = []string{"enter", "u"} // something to empty
		}
		for _, k := range helpKeys(row[0]) {
			if unseen[k] != "" || k == fmt.Sprint(m.section+1) {
				continue
			}
			typed := first
			if strings.Contains(row[1], "suggested") && k == "right" {
				typed = append(slices.Clone(first), "u") // one to accept
			}
			if !changes(t, open, size, typed, row, k) {
				out = append(out, fmt.Sprintf("%q (%s)", k, row[1]))
			}
		}
	}
	return out
}

// onOnePage are movement keys that stay listed over rows that all fit: they
// move about the list, which has nowhere to go here.
var onOnePage = map[string]struct {
	size [2]int
	keys []string
}{
	"empty Profiles":  {[2]int{40, 12}, []string{`"up" (move)`, `"down" (move)`, `"ctrl+d" (half a page in a list)`, `"ctrl+u" (half a page in a list)`}},
	"API Logs":        {[2]int{150, 42}, []string{`"wheel" (scroll list or body)`}},
	"detail API Logs": {[2]int{40, 12}, []string{`"wheel" (scroll list or body)`}},
	// The model graph opens at its right end here: pan is listed, for the way
	// back, and there is nothing further right.
	"Model": {[2]int{40, 12}, []string{`"right" (pan)`, `"l" (pan)`}},
	// It opens the question with the keys in its fields, which counts as typing.
	"definition open": {[2]int{40, 12}, []string{`"c" (check the open relation)`}},
	"benchmark idle":  {[2]int{40, 12}, []string{`"right" (pan)`, `"l" (pan)`}},
}

// stillDead are the dead keys of a state, without the movement keys of a page.
func stillDead(t *testing.T, name string, open walkState, size [2]int) []string {
	t.Helper()
	fits := onOnePage[name]
	return slices.DeleteFunc(dead(t, open, size), func(k string) bool {
		return fits.size == size && slices.Contains(fits.keys, k)
	})
}

// withLongLists adds the questions whose answer or history runs off.
func withLongLists(states map[string]walkState) map[string]walkState {
	rest := states["Tuple Queries"]
	long := func(then func(t *testing.T, m Model) Model) walkState {
		return func(t *testing.T, w, h int) Model { return then(t, rest(t, w, h)) }
	}
	var found []string
	for i := range 40 {
		found = append(found, fmt.Sprintf("document:%02d", i))
	}
	states["long answer"] = long(answeredAs(1, "user:anne", "viewer", "document", found...))
	states["long history"] = long(func(_ *testing.T, m Model) Model {
		m.history = recentChecks(40)
		return m
	})
	return states
}

// Every key ? lists does something where the person is.
func TestEveryKeyTheHelpListsWorksThere(t *testing.T) {
	if underRace {
		t.Skip("ten times slower under the race detector, which make test and CI run it without")
	}
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	states := withLongLists(walkStates(t))
	size := [2]int{40, 12} // small, so there is something to scroll
	// Each section with something in it, with nothing in it, with the keys in
	// the sidebar and with its detail open, then the views that take its keys.
	// The editor has a test of its own.
	var names []string
	for _, sec := range sectionNames {
		names = append(names, sec, "empty "+sec, "sidebar focus "+sec, "detail "+sec, "panel toggled "+sec)
	}
	names = append(names, "weighted graph", "definition open", "card expanded", "review", "review accepted",
		"benchmark idle", "benchmark running", "benchmark result", "changes entry open", "query allowed",
		"query denied", "query listed", "query users", "query relations", "query recent", "query tree",
		"tests with results", "tests expanded", "tests coverage", "tuples capped", "server filter",
		"long answer", "long history")
	for _, name := range names {
		if !press(t, states[name](t, size[0], size[1]), "?").helpOpen {
			continue // ? is typed, or belongs to a picker or a dialog
		}
		assert.Empty(t, stillDead(t, name, states[name], size), "%s: ? lists keys that do nothing", name)
	}
}

// Beside the list, where there is room for both, the same holds.
func TestEveryKeyTheHelpListsWorksBesideThePanel(t *testing.T) {
	if underRace {
		t.Skip("ten times slower under the race detector, which make test and CI run it without")
	}
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	states := walkStates(t)
	for _, name := range []string{
		"Profiles", "Stores", "Tuples", "Changes", "Assertions", "Tests", "API Logs",
		"empty Stores", "empty Tuples", "empty Changes", "empty Assertions", "sidebar focus Tuples",
	} {
		assert.Empty(t, stillDead(t, name, states[name], [2]int{150, 42}), "%s: ? lists keys that do nothing", name)
	}
}

// editorKeys are presses that try each of the editor's rows, one by one.
var editorKeys = map[string][][]string{
	"i a o I A O":           {{"i"}, {"a"}, {"o"}, {"I"}, {"A"}, {"O"}},
	"v V":                   {{"v"}, {"V"}},
	"hjkl w b e 0 $ gg G %": {{"h"}, {"j"}, {"k"}, {"l"}, {"w"}, {"b"}, {"e"}, {"0"}, {"$"}, {"g", "g"}, {"G"}, {"%"}},
	"d c y > < + motion":    {{"d", "w"}, {"c", "w"}, {"y", "w", "p"}, {">", "j"}, {">", "j", "<", "j"}},
	"dd yy p u ctrl+r .":    {{"d", "d"}, {"y", "y", "p"}, {"d", "d", "u"}, {"d", "d", "u", "ctrl+r"}, {"d", "d", "."}},
	"/ ? n N * #":           {{"/", "u", "s", "e", "r", "enter"}, {"?", "t", "y", "p", "e", "enter"}, {"*"}, {"#"}, {"*", "n"}, {"*", "N"}},
	":%s/a/b/g  :q  :q!":    {{":", "%", "s", "/", "e", "/", "x", "/", "g", "enter"}, {":", "q", "enter"}, {":", "q", "!", "enter"}},
	":help":                 {{":", "h", "e", "l", "p", "enter"}},
	"ctrl+s / :w":           {{"ctrl+s"}, {":", "w", "enter"}},
	"esc":                   {{"esc"}},
	"ctrl+l":                {{"ctrl+l"}},
	"ctrl+g":                {{"ctrl+g"}},
}

// Every key of the editor's help does something in the editor. Only the last
// press of a sequence is looked at.
func TestEveryKeyOfTheEditorsHelpWorks(t *testing.T) {
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	open := walkStates(t)["editor"]
	rows, global := open(t, 150, 42).helpRows()
	for _, row := range append(rows, global...) {
		if row[0] == "ctrl+c" {
			continue // unseen
		}
		tries := editorKeys[row[0]]
		assert.NotEmpty(t, tries, "no presses to try %q (%s) with", row[0], row[1])
		for _, seq := range tries {
			m := open(t, 150, 42)
			// A place with something on every side.
			for _, k := range []string{"j", "j", "j", "j", "w"} {
				m = press(t, m, k)
			}
			if seq[0] == "%" {
				for _, k := range []string{"/", "[", "enter"} {
					m = press(t, m, k)
				}
			}
			for _, k := range seq[:len(seq)-1] {
				m = press(t, m, k)
			}
			screen, text := m.View().Content, m.editor.Value()
			nm, cmd := m.Update(key(seq[len(seq)-1]))
			m = nm.(Model)
			assert.True(t, m.View().Content != screen || m.editor.Value() != text || answers(cmd), "%v (%s) does nothing", seq, row[1])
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
		"review":           {"MODEL · OPTIMIZE", []string{"accept a rewrite", "back to the model"}, []string{"edit DSL", "switch model", "insert → normal", "substitute"}},
		"benchmark result": {"MODEL · BENCHMARK", []string{"run the benchmark again", "back to the model"}, []string{"edit DSL", "accept a rewrite", "substitute"}},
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
	assert.True(t, strings.HasPrefix(help, "MODEL · EDIT DSL (vim keys) "), help)
	assert.Contains(t, help, "ABOUT This is the model written as text")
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
