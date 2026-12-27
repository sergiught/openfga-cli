package playground

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	demoStore  = openfga.Store{ID: "store-1", Name: "demo"}
	otherStore = openfga.Store{ID: "store-2", Name: "other"}
)

// askedInDemo is the test playground with a list-users question typed and run,
// context on, one recent question and both tuple filters set.
func askedInDemo(t *testing.T) Model {
	t.Helper()
	m := playground(t, 141, 38)
	m = press(t, press(t, m, "6"), "esc")
	m.setQueryMode(slices.Index(queryModes, "list-users"))
	m.qShowContext = true
	m.rebuildQueryForm()
	m.qform.SetValues([]string{"user", "owner", "document:roadmap", "true", `{"a":1}`, ""})
	m.history = []histEntry{{mode: "list-users", vals: [3]string{"user", "owner", "document:roadmap"}, found: 1}}
	m.tupleFilters.request(tupleFilter{Object: "document:roadmap"})
	m = withAnswer(m, queryResultMsg{vals: [3]string{"user", "owner", "document:roadmap"}, lines: []string{"user:anne"}})
	m.tuplesList.Model.SetFilterText("anne")
	m.tuplesList.KeepFilter()
	return m
}

func TestAStoreSwitchedBackToHasItsQuestion(t *testing.T) {
	m := askedInDemo(t)
	m.selectStore(otherStore)

	assert.Empty(t, m.history, "another store's recent questions")
	assert.Equal(t, []string{"user", "", "", "false"}, orBlank(m.qform.Values()), "another store's fields")
	assert.Zero(t, m.tupleFilters.wanted)

	m.selectStore(demoStore)

	assert.Equal(t, "list-users", queryModes[m.qmode])
	assert.Equal(t, []string{"user", "owner", "document:roadmap", "true", `{"a":1}`, ""}, m.qform.Values())
	assert.True(t, m.qShowContext)
	assert.Len(t, m.history, 1)
	assert.Equal(t, "document:roadmap", m.tupleFilters.wanted.Object)
	assert.False(t, m.hasResult, "the question is shown unrun")

	m = feed(t, m, tuplesLoadedMsg{gen: m.tuplesGen, filter: m.tupleFilters.wanted, tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}},
	}})
	assert.True(t, m.tuplesList.FilterApplied(), "the list's find is back")
	assert.Equal(t, "anne", m.tuplesList.Model.FilterValue())
}

// orBlank is a fresh list-users form's values with the type the model may fill in.
func orBlank(vals []string) []string {
	if len(vals) > 0 && vals[0] == "" {
		vals[0] = "user"
	}
	return vals
}

func TestARestoredQuestionIsNotEmptiedByTheNextLetter(t *testing.T) {
	m := askedInDemo(t)
	m.selectStore(otherStore)
	m.selectStore(demoStore)
	m = press(t, press(t, m, "6"), "esc")
	m = press(t, m, "x")

	assert.Equal(t, "user", m.qform.Values()[0])
}

func TestStoreMemoryIsPerProfile(t *testing.T) {
	m := askedInDemo(t)
	first := m.profile
	m.profile = "another"
	m.selectStore(demoStore)

	assert.Empty(t, m.history)

	m.profile = first
	m.selectStore(demoStore)

	assert.Len(t, m.history, 1)
}

func TestWhoCanAccessATuplesObject(t *testing.T) {
	m := playground(t, 141, 38)
	m = press(t, press(t, m, "4"), "C")

	require.Equal(t, secQuery, m.section)
	assert.Equal(t, "list-users", queryModes[m.qmode])
	assert.Equal(t, []string{"user", "owner", "document:roadmap"}, m.qform.Values()[:3])
	assert.NotZero(t, m.queryPendingGen, "it runs")

	m = press(t, m, "esc")
	assert.Equal(t, secTuples, m.section)
}

func TestWhoCanAccessAsksForTheTypeOfTheTuplesUser(t *testing.T) {
	for user, typ := range map[string]string{"user:*": "user", "team:x#member": "team#member"} {
		m := playground(t, 141, 38)
		m = feed(t, m, tuplesLoadedMsg{gen: m.tuplesGen, tuples: []openfga.Tuple{
			{Key: openfga.TupleKey{User: user, Relation: "owner", Object: "document:roadmap"}},
		}})
		m = press(t, press(t, m, "4"), "C")

		assert.Equal(t, typ, m.qform.Values()[0], user)
	}
}

func TestWhoCanAccessIsInThePaletteAndHelp(t *testing.T) {
	m := press(t, playground(t, 141, 38), "4")
	const name = "Who can access this object"

	assert.Contains(t, titles(press(t, m, "ctrl+k").paletteRows(), "This tuple"), name)
	assert.Contains(t, strings.ToLower(seen(press(t, m, "?"))), "who can access")
}

func TestAListUsersQuestionReadsAsASentenceInRecent(t *testing.T) {
	h := histEntry{mode: "list-users", vals: [3]string{"user", "reader", "repo:x"}, found: 3}
	assert.Equal(t, "who is reader of repo:x", histNotation(h))
	assert.Equal(t, "who is reader of repo:x", ansi.Strip(histRow(h)))

	userset := histEntry{mode: "list-users", vals: [3]string{"team#member", "reader", "repo:x"}}
	assert.Equal(t, "which team#member is reader of repo:x", histNotation(userset))

	m := playground(t, 141, 38)
	m = press(t, press(t, m, "6"), "esc")
	m.history = []histEntry{h, {mode: "check", vals: [3]string{"user:anne", "reader", "repo:x"}, ok: true}}
	body := ansi.Strip(hit.Strip(m.queryBody()))

	assert.Contains(t, body, "3 found  who is reader of repo:x")
	assert.NotContains(t, body, "user:?")
}

func TestSuggestionsKeepARowOverTheContextSwitch(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		m := playground(t, size[0], size[1])
		m = press(t, press(t, m, "6"), "esc")
		m.setQueryMode(0)
		m.qform.SetValues([]string{"user:anne", "", "document:roadmap"})
		m.enterQueryEdit()
		m.qform.FocusIndex(1)
		m.refreshQuerySuggestions()
		if size[0] < sentenceWindow {
			// The fields stack, so the row is under the field next to the switch.
			m.setQueryMode(slices.Index(queryModes, "list-objects"))
			m.qform.SetValues([]string{"user:anne", "owner", ""})
			require.Equal(t, []string{"user:anne", "owner", ""}, m.qform.Values()[:3])
			m.qform.FocusIndex(2)
			m.refreshQuerySuggestions()
		}
		rows := strings.Split(ansi.Strip(hit.Strip(m.queryBody())), "\n")
		at := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(strings.TrimSpace(r), contextToggle) })
		require.Greater(t, at, 1)
		assert.Empty(t, strings.TrimSpace(rows[at-1]), "%v: %q", size, rows[:at+1])
		if size[0] >= sentenceWindow {
			assert.NotEmpty(t, strings.TrimSpace(rows[at-2]), "%v: the suggestions: %q", size, rows[:at+1])
		}
	}
}

// The row over the switch is there with or without the caret, or the switch and
// everything under it would jump as the focus moves.
func TestTheContextSwitchKeepsItsRow(t *testing.T) {
	row := func(m Model) int {
		rows := strings.Split(ansi.Strip(hit.Strip(m.queryBody())), "\n")
		return slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(strings.TrimSpace(r), contextToggle) })
	}
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		for _, mode := range []string{"check", "list-objects", "list-users"} {
			m := playground(t, size[0], size[1])
			m = press(t, press(t, m, "6"), "esc")
			m.setQueryMode(slices.Index(queryModes, mode))
			rest := row(m)
			require.Positive(t, rest, "%v %s", size, mode)

			m.enterQueryEdit()
			// The three parts of the question, then the switch.
			for i := range 4 {
				m.qform.FocusIndex(i)
				m.refreshQuerySuggestions()
				assert.Equal(t, rest, row(m), "%v %s: field %d", size, mode, i)
			}
		}
	}
}

func TestListObjectsAsksForTheTypeFirst(t *testing.T) {
	m := playground(t, 141, 38)
	m = press(t, press(t, m, "6"), "esc")
	m.setQueryMode(slices.Index(queryModes, "list-objects"))
	m.qform.SetValues([]string{"user:anne", "owner", "document"})

	assert.Regexp(t, regexp.MustCompile(`Which +document +can +user:anne +owner +Run`), ansi.Strip(hit.Strip(m.queryBody())))

	// The caret goes the way the sentence reads, and up from its start to the modes.
	m.enterQueryEdit()
	m.qform.FocusIndex(m.firstField())
	require.Equal(t, 2, m.qform.FocusedIndex())
	for _, want := range []int{0, 1} {
		m = keys(t, m, "tab")
		assert.Equal(t, want, m.qform.FocusedIndex())
	}
	m = keys(t, m, "shift+tab", "shift+tab")
	assert.Equal(t, 2, m.qform.FocusedIndex())
	assert.Equal(t, modeRow, keys(t, m, "up").qbtn)

	// Enter goes on while a part is blank, and runs from the last one.
	m.qform.SetValues([]string{"", "owner", "document"})
	m = keys(t, m, "enter")
	assert.Equal(t, 0, m.qform.FocusedIndex())
	assert.Zero(t, m.queryPendingGen)
}

func TestAnEmptyListObjectsQuestionStartsAtTheType(t *testing.T) {
	m := playground(t, 141, 38)
	m = press(t, press(t, m, "6"), "esc")
	m.setQueryMode(slices.Index(queryModes, "list-objects"))
	m.qform.SetValues([]string{"", "", ""})

	m.startTyping()

	assert.Equal(t, 2, m.qform.FocusedIndex())
}

func TestAtMostSixHintsStandAfterAnAnswer(t *testing.T) {
	answers := map[string]Model{"allowed": loggedAnswer(t, 141, 38), "denied": deniedAnne(t, 141, 38)}
	for name, m := range answers {
		m.history = []histEntry{{mode: "check", vals: m.result.vals, ok: name == "allowed"}}
		for _, atSidebar := range []bool{false, true} {
			if atSidebar {
				m = press(t, m, "esc")
			}
			m.View()

			acts, tail := m.footerActions()
			var hints []string
			for _, a := range acts {
				hints = append(hints, a.Key+" "+a.Label)
			}
			hints = append(hints, tail...)
			assert.LessOrEqual(t, len(hints), 6, "%s: %v", name, hints)
			want := []string{"w why", "a save assertion", "y copy", "? help"}
			if !atSidebar {
				want = append(want, "m mode")
			}
			for _, want := range want {
				assert.Contains(t, hints, want, "%s: %v", name, hints)
			}
			assert.Equal(t, name == "denied", slices.Contains(hints, "t write tuple"), "%s: %v", name, hints)
		}
	}
}
