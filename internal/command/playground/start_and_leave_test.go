package playground

import (
	"context"
	"io"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// refusedAfterDiscard edits the model, sends it, discards the editor while the
// write is on its way, does meanwhile, and then has the write fail with err.
func refusedAfterDiscard(t *testing.T, err error, meanwhile ...func(Model) Model) Model {
	t.Helper()
	configtest.Isolate(t)
	m := sized(t, openEditorOn(t, "model\n  schema 1.1\ntype user\n").(Model), 141, 38)
	m = typeKeys(keyed(t, m, "esc"), "Go# mine").(Model)
	m = keyed(t, m, "ctrl+s")
	require.True(t, m.modelApplying, seen(m))
	m = keyed(t, m, "esc", "esc")
	require.NotNil(t, m.confirm, seen(m))
	m = keyed(t, m, "y")
	require.False(t, m.editorOpen, seen(m))
	for _, do := range meanwhile {
		m = do(m)
	}
	return feed(t, m, modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), err: err})
}

func TestAWriteThatFailedBehindAClosedEditorIsOpenedAgainByE(t *testing.T) {
	m := refusedAfterDiscard(t, apiErr())
	assert.Contains(t, toastText(m), "Could not apply the model. e opens it again.")

	m = keyed(t, m, "e")
	require.True(t, m.editorOpen, seen(m))
	assert.Contains(t, seen(m), "# mine", "the text that was not applied")
	assert.Contains(t, seen(m), "error: ", "and why")
}

func TestTheKeyThatOpensItAgainIsNamedFromAnotherSection(t *testing.T) {
	m := refusedAfterDiscard(t, apiErr())
	m = keyed(t, m, "esc", "4")
	m.beginLoad()
	m.modelApplying = true
	m = feed(t, m, modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), err: apiErr()})
	assert.Contains(t, toastText(m), "Could not apply the model. 3, then e opens it again.")
}

// A write nobody answered is not said to have failed.
func TestAnUnansweredWriteIsNotSaidToHaveFailed(t *testing.T) {
	m := refusedAfterDiscard(t, netErr("read"))
	assert.Contains(t, toastText(m), maybeArrived)
	assert.Contains(t, toastText(m), "e opens your text again.")
	assert.NotContains(t, toastText(m), "Could not apply")
}

// e still works while the write is on its way and opens the text that was sent,
// which is what comes back after the refusal too.
func TestOpeningTheEditorDuringTheWriteKeepsTheSentText(t *testing.T) {
	for name, meanwhile := range map[string]func(t *testing.T, m Model) Model{
		"looked and closed": func(t *testing.T, m Model) Model {
			// The text is not in the store yet, so leaving it asks again.
			return keyed(t, m, "e", "esc", "y")
		},
		"typed and discarded": func(t *testing.T, m Model) Model {
			m = typeKeys(keyed(t, m, "e"), "Go# other").(Model)
			return keyed(t, m, "esc", "esc", "y")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := refusedAfterDiscard(t, apiErr(), func(m Model) Model {
				m = meanwhile(t, m)
				require.False(t, m.editorOpen, seen(m))
				return m
			})
			assert.Contains(t, toastText(m), "Could not apply the model. e opens it again.")

			m = keyed(t, m, "e")
			require.True(t, m.editorOpen, seen(m))
			assert.Contains(t, seen(m), "# mine")
			assert.NotContains(t, seen(m), "# other")
			assert.Contains(t, seen(m), "error: ")
		})
	}
}

// Another version on screen is what e edits once the kept text has been seen.
func TestTheKeptTextComesBeforeAnotherVersion(t *testing.T) {
	m := refusedAfterDiscard(t, apiErr())
	m.modelID = "model-2"
	m = keyed(t, m, "e")
	require.True(t, m.editorOpen, seen(m))
	assert.Contains(t, seen(m), "# mine")
	m = keyed(t, m, "esc", "y", "e")
	require.True(t, m.editorOpen, seen(m))
	assert.NotContains(t, seen(m), "# mine")
}

func TestTheStoreInUseOffersItsModelNotOpen(t *testing.T) {
	m := keyed(t, playground(t, 141, 38), "2", "enter")
	m = keyed(t, m, "esc", "2", "enter")
	require.Equal(t, secModel, m.section)
	m = keyed(t, m, "esc", "2")
	screen := oneLine(m)
	assert.Contains(t, screen, "in use")
	assert.Contains(t, screen, "See model")
	assert.NotContains(t, screen, " Open ")
	assert.Equal(t, secModel, clickID(t, m, "do:action:See the store's model").section)

	m = keyed(t, m, "down")
	screen = oneLine(m)
	assert.Contains(t, screen, " Open ")
	assert.NotContains(t, screen, "See model")
}

func TestTheSandboxProfileSaysWhatItsMarkIs(t *testing.T) {
	configtest.Isolate(t)
	cl, _ := openfga.NewClient("http://127.0.0.1:1")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	m := newSandboxModel(context.Background(), a, cl, SandboxOptions{Endpoint: "http://127.0.0.1:1"})
	m = keyed(t, sized(t, m, 141, 38), "1")
	assert.Contains(t, oneLine(m), "Built-in sandbox")
}

func TestAProfilesIDsStandAlone(t *testing.T) {
	configtest.Isolate(t)
	cfg := config.New()
	cfg.Set("local", config.Profile{APIURL: "http://localhost:8080", StoreID: "01MAT8009ZS42NB40MX0HZW4Y1", ModelID: "01MAT800A1HS74D7ZGE37GFSYZ"})
	require.NoError(t, cfg.Use("local"))
	cl := offlineClient()
	a := cli.New(log.New(io.Discard), cfg, "test")
	m := sized(t, newModel(context.Background(), a, cl, "", ""), 141, 38)
	assert.Contains(t, seen(m), "01MAT800A1HS74D7ZGE37GFSYZ")
	assert.NotContains(t, seen(m), "(auto)")
}

// started is a bare `ofga playground` on a profile that names store.
func started(t *testing.T, store string) Model {
	t.Helper()
	configtest.Isolate(t)
	cl := offlineClient()
	a := cli.New(log.New(io.Discard), config.New(), "test")
	return sized(t, bareModel(context.Background(), a, cl, store, ""), 141, 38)
}

func modelAnswer(m Model, err error) tea.Msg {
	return modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "model-1", graph: sampleGraph(), err: err}
}

func TestABareStartLandsOnTheModelOnceTheServerAnswers(t *testing.T) {
	m := started(t, "store-1")
	assert.Equal(t, secProfiles, m.section, "before any answer")
	m = feed(t, m, modelAnswer(m, nil))
	assert.Equal(t, secModel, m.section, seen(m))
}

func TestABareStartStaysOnProfiles(t *testing.T) {
	for name, tc := range map[string]struct {
		store string
		keys  []string
		err   error
	}{
		"no store":                   {store: ""},
		"server does not answer":     {store: "store-1", err: unreachable()},
		"the person was there first": {store: "store-1", keys: []string{"down", "up"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := keyed(t, started(t, tc.store), tc.keys...)
			m = feed(t, m, modelAnswer(m, tc.err))
			assert.Equal(t, secProfiles, m.section, seen(m))
		})
	}
}

// pressQuits sends k and says whether the program was told to quit.
func pressQuits(t *testing.T, m Model, k string) (Model, bool) {
	t.Helper()
	nm, cmd := m.Update(keyMsg(k))
	return nm.(Model), quits(cmd)
}

const stillWriting = "A write is still on its way. ctrl+c again quits."

func TestCtrlCWarnsOnceWhileAWriteIsOnItsWay(t *testing.T) {
	for name, write := range map[string]func(m *Model){
		"tuple":        func(m *Model) { m.tupleMutating = true },
		"assertions":   func(m *Model) { m.assertionsWriting = true },
		"store create": func(m *Model) { m.storeCreating = true },
		"store delete": func(m *Model) { m.storeDeleting = true },
	} {
		for _, k := range []string{"ctrl+c", "q"} {
			t.Run(name+" "+k, func(t *testing.T) {
				m := playground(t, 141, 38)
				write(&m)
				m, quit := pressQuits(t, m, k)
				require.False(t, quit)
				assert.Contains(t, toastText(m), stillWriting)
				_, quit = pressQuits(t, m, "ctrl+c")
				assert.True(t, quit)
			})
		}
	}
}

// Leaving the store, its model or the server does not end a write: quitting
// would still cut it off.
func TestCtrlCWarnsOfAWriteThatWasLeft(t *testing.T) {
	writes := map[string]struct {
		begin func(m *Model)
		end   func(m Model) tea.Msg
	}{
		"model": {
			func(m *Model) { m.modelApplying = true },
			func(m Model) tea.Msg {
				return modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), modelID: "model-9"}
			},
		},
		"tuple": {
			func(m *Model) { m.tupleMutating = true },
			func(m Model) tea.Msg {
				return tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: ownerTuple("user:anne")}
			},
		},
		"assertions": {
			func(m *Model) { m.assertionsWriting = true },
			func(m Model) tea.Msg {
				return assertionsWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.assertionWriteGen), modelID: m.modelID}
			},
		},
		"saved check": {
			func(m *Model) { m.assertionsWriting = true },
			func(m Model) tea.Msg {
				return assertionSavedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.assertionWriteGen), modelID: m.modelID}
			},
		},
		"saved check, there already": {
			func(m *Model) { m.assertionsWriting = true },
			func(m Model) tea.Msg {
				return assertionSavedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.assertionWriteGen), modelID: m.modelID, same: true}
			},
		},
		"store create": {
			func(m *Model) { m.storeCreating = true },
			func(m Model) tea.Msg {
				return storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), store: openfga.Store{ID: "s9", Name: "nine"}}
			},
		},
		"store delete": {
			func(m *Model) { m.storeDeleting = true },
			func(m Model) tea.Msg {
				return storeDeletedMsg{origin: m.mutationOrigin("", "", m.storeDeleteGen), id: "s9"}
			},
		},
	}
	leave := map[string]func(m *Model){
		"another store": func(m *Model) { m.selectStore(openfga.Store{ID: "store-2", Name: "two"}) },
		"another model": func(m *Model) { m.clearResourcePending(); m.modelID = "model-2" },
		"store gone":    func(m *Model) { m.loseStore() },
		"store deleted": func(m *Model) { m.closeStore() },
		"another profile": func(m *Model) {
			m.activateResolved(config.Resolved{Profile: "other", APIURL: "http://other", StoreID: "store-2"}, m.client, "switched")
		},
	}
	for name, w := range writes {
		for how, away := range leave {
			t.Run(name+"/"+how, func(t *testing.T) {
				m := playground(t, 141, 38)
				m.beginLoad()
				w.begin(&m)
				end := w.end(m)
				away(&m)
				warned, quit := pressQuits(t, m, "ctrl+c")
				require.False(t, quit)
				assert.Contains(t, toastText(warned), stillWriting)
				_, quit = pressQuits(t, warned, "ctrl+c")
				assert.True(t, quit)

				m = feed(t, m, end)
				_, quit = pressQuits(t, m, "ctrl+c")
				assert.True(t, quit, "the write has ended: %s", toastText(m))
			})
		}
	}
}

// A question standing over the write does not take the warning's place.
func TestCtrlCWarnsOverAQuestionToo(t *testing.T) {
	m := keyed(t, playground(t, 141, 38), "4", "enter", "d")
	require.NotNil(t, m.confirm, seen(m))
	m.assertionsWriting = true
	m, quit := pressQuits(t, m, "ctrl+c")
	require.False(t, quit)
	assert.Contains(t, toastText(m), stillWriting)
	_, quit = pressQuits(t, m, "ctrl+c")
	assert.True(t, quit)
}

// Once the write has answered the warning is over, and the next one gets its own.
func TestTheWarningEndsWithTheWrite(t *testing.T) {
	m := playground(t, 141, 38)
	m.beginLoad()
	m.tupleMutating = true
	m, _ = pressQuits(t, m, "ctrl+c")
	m = feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen)})
	assert.NotContains(t, toastText(m), stillWriting)
	m.tupleMutating = true
	m, quit := pressQuits(t, m, "ctrl+c")
	assert.False(t, quit)
	assert.Contains(t, toastText(m), stillWriting)
}

// Seeing the model of the store in use reads nothing again.
func TestSeeingTheModelKeepsWhatWasRead(t *testing.T) {
	m := playground(t, 141, 38)
	m.history = []histEntry{{}}
	m = keyed(t, m, "2", "enter")
	assert.Equal(t, secModel, m.section)
	assert.NotEmpty(t, m.tuples)
	assert.NotEmpty(t, m.history, "the recent questions")
}

func TestHelpSaysWhatEnterDoesOnTheStoreInUse(t *testing.T) {
	m := keyed(t, playground(t, 141, 38), "2", "enter", "esc", "2", "?")
	assert.Contains(t, oneLine(m), "see the store's model")
}
