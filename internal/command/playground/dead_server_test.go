package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
)

// deadStart is a start against a server that does not answer, with no store
// named by the profile.
func deadStart(t *testing.T, w, h int) Model {
	t.Helper()
	m := playground(t, w, h)
	m.storeID, m.stores, m.answered = "", nil, false
	m.storesList.SetItems(nil)
	m.tuples, m.changes = nil, nil
	m.tuplesList.SetItems(nil)
	m.changesList.SetItems(nil)
	return m
}

func unanswered(t *testing.T, m Model) Model {
	t.Helper()
	return feed(t, m, storesLoadedMsg{gen: m.storesGen, err: unreachable()})
}

// oneLine is the screen on one line, so that wrapping does not split a sentence.
func oneLine(m Model) string { return strings.Join(strings.Fields(seen(m)), " ") }

func TestEverySectionShowsADeadServerTheSameWay(t *testing.T) {
	for k, what := range map[string]string{"2": "stores", "3": "model", "4": "tuples", "5": "changes", "6": "stores", "7": "assertions"} {
		t.Run(k, func(t *testing.T) {
			m := keyed(t, unanswered(t, deadStart(t, 141, 38)), k)
			body := bodyText(m)
			for _, want := range []string{"The " + what + " could not be read", "Can't reach http://localhost:8080", "r tries again", "1, then e"} {
				assert.Contains(t, body, want)
			}
		})
	}
}

// The words under the icon are still a button for r.
func TestTheRetryLineOfADeadServerIsPressable(t *testing.T) {
	m := keyed(t, unanswered(t, deadStart(t, 141, 38)), "4")
	gen := m.storesGen
	assert.NotEqual(t, gen, clickID(t, m, "key:r").storesGen, "not read again:\n%s", seen(m))
}

func TestAFailureTheScreenExplainsBringsNoToast(t *testing.T) {
	for _, k := range []string{"2", "3", "4", "5", "6", "7"} {
		t.Run(k, func(t *testing.T) {
			m := unanswered(t, keyed(t, deadStart(t, 141, 38), k))
			assert.NotContains(t, oneLine(m), "Could not load")
		})
	}
}

// The store list fails while the section's own load is on its way: the toast
// goes once the section says the same.
func TestAToastGoesWhenTheSectionComesToExplainIt(t *testing.T) {
	m := playground(t, 141, 38)
	m.tuples = nil
	m.tuplesList.SetItems(nil)
	m = keyed(t, m, "4")
	m.beginLoad()
	m.beginLoad()
	m.storesGen++
	m.markLoading(secTuples)
	m = unanswered(t, m)
	require.Contains(t, oneLine(m), "Could not load the stores")
	m = feed(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, err: unreachable()})
	assert.Contains(t, oneLine(m), "The tuples could not be read")
	assert.NotContains(t, oneLine(m), "Could not load")
}

// Rows that are still on screen say nothing of the reload that failed.
func TestAFailureBehindRowsStillToasts(t *testing.T) {
	m := playground(t, 141, 38)
	m = keyed(t, m, "2")
	require.NotEmpty(t, m.stores)
	assert.Contains(t, oneLine(unanswered(t, m)), "Could not load the stores")
}

func TestTheProfilePanelSaysTheServerDidNotAnswer(t *testing.T) {
	m := unanswered(t, keyed(t, deadStart(t, 141, 38), "1"))
	got := oneLine(m)
	assert.Contains(t, got, "The server did not answer.")
	assert.Contains(t, got, "r tries again")
	assert.NotContains(t, got, "Could not load")

	gen := m.storesGen
	assert.NotEqual(t, gen, keyed(t, m, "r").storesGen, "r did not try again")

	m = feed(t, m, storesLoadedMsg{gen: m.storesGen, stores: []openfga.Store{{ID: "s1", Name: "github"}}})
	assert.NotContains(t, oneLine(m), "did not answer")
}

// Another profile's card is not the one that was asked.
func TestOnlyTheProfileInUseSaysItGotNoAnswer(t *testing.T) {
	m := deadStart(t, 141, 38)
	m.cli.Config.Set("other", config.Profile{APIURL: "http://localhost:9999"})
	m.profile = "gone"
	m = unanswered(t, keyed(t, m, "1"))
	assert.NotContains(t, oneLine(m), "did not answer")
	assert.Contains(t, oneLine(m), "Could not load the stores")
}

// Without a panel on screen the toast is the only word.
func TestANarrowProfilesScreenKeepsTheToast(t *testing.T) {
	m := unanswered(t, keyed(t, deadStart(t, 60, 16), "1"))
	assert.Contains(t, oneLine(m), "Could not load")
}

func TestAToastDoesNotFollowToASectionThatExplainsTheFailure(t *testing.T) {
	m := unanswered(t, keyed(t, deadStart(t, 80, 24), "1"))
	require.Contains(t, oneLine(m), "Could not load the stores")
	got := oneLine(keyed(t, m, "3"))
	assert.Contains(t, got, "The model could not be read")
	assert.NotContains(t, got, "Could not load")
}

// The filter dialog opens on User, so the key it names has to send from there.
func TestTheFilterDialogNamesAKeyThatSendsAgain(t *testing.T) {
	m := rejectedFilterModel(t, nil, errUnreachable)
	m = feed(t, m, key("f"))
	require.Equal(t, formTupleFilter, m.formKind)
	// Two rows of the dialog, with its border between them on one line.
	require.Contains(t, oneLine(m), "The last read never reached the server.")
	require.Contains(t, oneLine(m), "ctrl+s tries again.")
	gen := m.tuplesGen
	tm, cmd := m.Update(key("ctrl+s"))
	assert.NotEqual(t, gen, tm.(Model).tuplesGen, "no read sent:\n%s", seen(tm.(Model)))
	assert.NotNil(t, cmd)
}
