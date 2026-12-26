package playground

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// writeLog is a server that keeps the writes it is sent.
type writeLog struct {
	mu   sync.Mutex
	sent []string
}

func (l *writeLog) writes() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.sent...)
}

// recorded is a playground whose requests go to a writeLog.
func recorded(t *testing.T) (Model, *writeLog) {
	t.Helper()
	m := playground(t, 120, 36)
	l := &writeLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/read") {
			l.mu.Lock()
			l.sent = append(l.sent, r.Method+" "+r.URL.Path)
			l.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)
	m.client = cl
	return m, l
}

func storeCreated(m Model) tea.Msg {
	return storeCreatedMsg{
		origin: m.mutationOrigin("", "", m.storeCreateGen),
		store:  openfga.Store{ID: "store-new", Name: "new"},
	}
}

func openStoreDeleted(m Model) tea.Msg {
	return storeDeletedMsg{origin: m.mutationOrigin("", "", m.storeDeleteGen), id: m.storeID}
}

func otherStoreListed(m Model) tea.Msg {
	return storesLoadedMsg{gen: m.storesGen, stores: []openfga.Store{{ID: "store-2", Name: "other"}}}
}

// panelOf is m with sec's panel holding the keys.
func panelOf(m Model, sec section) Model {
	m.section, m.focus = sec, shell.FocusPanel
	return m
}

var openWrites = []struct {
	name string
	open func(t *testing.T, m Model) Model
	send string
	path string
}{
	{"tuple delete question", func(t *testing.T, m Model) Model {
		m = press(t, panelOf(m, secTuples), "d")
		require.NotNil(t, m.confirm)
		return m
	}, "y", "/write"},
	{"write tuple form", func(t *testing.T, m Model) Model {
		m = press(t, panelOf(m, secTuples), "a")
		require.Equal(t, formWriteTuple, m.formKind)
		m.form.SetValues([]string{"user:bob", "owner", "document:plan"})
		return m
	}, "ctrl+s", "/write"},
	{"assertion form", func(t *testing.T, m Model) Model {
		m = press(t, panelOf(m, secAssertions), "a")
		require.Equal(t, formWriteAssertion, m.formKind)
		m.form.SetValues([]string{"user:bob", "owner", "document:plan"})
		return m
	}, "ctrl+s", "/assertions/model-1"},
	{"model editor", func(t *testing.T, m Model) Model {
		m = press(t, panelOf(m, secModel), "e")
		require.True(t, m.editorOpen)
		m.editor.SetValue("model\n  schema 1.1\n\ntype user\n")
		// The model has assertions, so the write is asked about first.
		m = press(t, m, "ctrl+s")
		require.NotNil(t, m.review)
		return m
	}, "enter", "/authorization-models"},
}

func TestALateStoreDoesNotTakeOverWhatIsOpen(t *testing.T) {
	for _, tc := range openWrites {
		t.Run(tc.name, func(t *testing.T) {
			m, log := recorded(t)
			m = tc.open(t, m)
			m = feed(t, m, storeCreated(m))
			assert.Equal(t, "store-1", m.storeID)
			assert.Contains(t, m.status, "open it in Stores")

			pump(t, m, key(tc.send))
			// pump gives a command 40ms: on a loaded machine the write lands after it.
			require.Eventually(t, func() bool { return len(log.writes()) > 0 }, 10*time.Second, time.Millisecond)
			for _, sent := range log.writes() {
				assert.Contains(t, sent, "/stores/store-1"+tc.path)
			}
		})
	}
}

func TestNothingIsSentOnceTheOpenStoreIsGone(t *testing.T) {
	for _, tc := range openWrites {
		t.Run(tc.name, func(t *testing.T) {
			m, log := recorded(t)
			m = tc.open(t, m)
			m = feed(t, m, openStoreDeleted(m))
			m = feed(t, m, otherStoreListed(m))

			m = pump(t, m, key(tc.send)).(Model)
			assert.Empty(t, log.writes())
			if tc.send == "y" {
				assert.Nil(t, m.confirm, "what it asked about is gone")
				return
			}
			assert.Empty(t, m.storeID, "no store is taken under what is being typed")
			assert.Contains(t, strings.ToLower(seen(m)), "no store is open")
			if m.formKind != formNone {
				assert.Equal(t, "user:bob", m.form.Values()[0])
			} else {
				assert.True(t, m.editorOpen)
				assert.Contains(t, m.editor.Value(), "type user")
			}
		})
	}
}

// The open store going leaves a question about another store, and the ID typed
// in it: what follows is still text, not keys.
func TestDeletingTheOpenStoreKeepsAQuestionAboutAnother(t *testing.T) {
	m := sectionWith(t, secStores, 150, 42)
	m = press(t, m, "d")
	require.NotNil(t, m.confirm)
	m.confirm.require = "store-1234"
	m = spell(t, m, "store-1")
	require.NotEqual(t, m.storeID, m.confirm.require)
	m = feed(t, m, openStoreDeleted(m))
	require.NotNil(t, m.confirm)
	m = spell(t, m, "23")
	assert.Equal(t, "store-123", m.confirm.input)
	assert.Equal(t, secStores, m.section)
}

func TestWhatKeepsALateStoreOut(t *testing.T) {
	form := func(kind formKind) func(*testing.T, Model) Model {
		return func(t *testing.T, m Model) Model {
			nm, _ := m.enterForm(kind)
			return nm.(Model)
		}
	}
	for name, tc := range map[string]struct {
		open  func(*testing.T, Model) Model
		stays bool
	}{
		"nothing":              {func(_ *testing.T, m Model) Model { return m }, false},
		"create store form":    {form(formCreateStore), false},
		"add profile form":     {form(formAddProfile), false},
		"tuple filter form":    {form(formTupleFilter), true},
		"model picker":         {func(t *testing.T, m Model) Model { return press(t, panelOf(m, secModel), "m") }, true},
		"history picker":       {func(_ *testing.T, m Model) Model { m.historyPicking = true; return panelOf(m, secQuery) }, true},
		"command palette":      {func(_ *testing.T, m Model) Model { m.openPalette(); return m }, true},
		"optimizer":            {func(_ *testing.T, m Model) Model { m.opt.view = optReview; return panelOf(m, secModel) }, true},
		"filter being typed":   {func(t *testing.T, m Model) Model { return press(t, press(t, panelOf(m, secTuples), "/"), "a") }, true},
		"filter of the stores": {func(t *testing.T, m Model) Model { return press(t, panelOf(m, secStores), "/") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := recorded(t)
			m = tc.open(t, m)
			m = feed(t, m, storeCreated(m))
			assert.Equal(t, tc.stays, m.storeID == "store-1", "open store is %s", m.storeID)
		})
	}
}

func TestAFailedWriteLeavesTheFilterBeingTyped(t *testing.T) {
	refused := errors.New("refused by the server")
	draft := []string{"user:bob", "owner", "document:plan", "true", "false", "", ""}
	for name, tc := range map[string]struct {
		section section
		failed  func(*Model) tea.Msg
	}{
		"tuple": {secTuples, func(m *Model) tea.Msg {
			m.tupleDraft, m.tupleDraftSection, m.tupleMutating = draft[:3], secTuples, true
			return tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: refused}
		}},
		"assertion": {secAssertions, func(m *Model) tea.Msg {
			m.assertDraft, m.assertionsWriting = draft, true
			return assertionsWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.assertionWriteGen), err: refused}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := press(t, panelOf(playground(t, 120, 36), tc.section), "/")
			require.True(t, m.filterTyping())
			msg := tc.failed(&m)
			m = feed(t, m, msg)
			assert.Equal(t, formNone, m.formKind)
			assert.Empty(t, m.formErr, "no dialog takes the keys")
			assert.True(t, m.filterTyping())
			assert.Contains(t, toastWords(m), "refused by the server")
		})
	}
}

func TestPasteGoesWhereTheKeysDo(t *testing.T) {
	paste := tea.PasteMsg{Content: " store-1\n"}
	m := playground(t, 120, 36)
	m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1", input: "x"}
	assert.Equal(t, "xstore-1", feed(t, m, paste).confirm.input)

	m.confirm = &confirmAction{action: "Delete tuple", subject: "x"}
	assert.Empty(t, feed(t, m, paste).confirm.input)

	for name, cover := range map[string]func(*Model){
		"error dialog": func(m *Model) { m.formErr = "refused" },
		"help":         func(m *Model) { m.helpOpen = true },
	} {
		t.Run(name, func(t *testing.T) {
			m := press(t, panelOf(playground(t, 120, 36), secTuples), "a")
			cover(&m)
			assert.Empty(t, feed(t, m, paste).form.Values()[0])
		})
	}
}

func TestTheProfileInUseIsNotOfferedForDelete(t *testing.T) {
	m := profilesModel(t, 150, 42)
	m.section, m.focus = secProfiles, shell.FocusPanel
	offered := func(m Model) (inMenu, inHelp bool) {
		for _, c := range m.paletteCommands() {
			inMenu = inMenu || c.title == "Remove the profile"
		}
		return inMenu, strings.Contains(m.helpBody(), "delete")
	}
	for id, want := range map[string]bool{m.profile: false, "two": true} {
		m.profilesList.SelectID(id)
		inMenu, inHelp := offered(m)
		assert.Equal(t, want, inMenu, "menu on %s", id)
		assert.Equal(t, want, inHelp, "? on %s", id)
		assert.Equal(t, want, strings.Contains(seen(m), "Delete"), "button on %s:\n%s", id, seen(m))
		// The status row hints the keys only while the panel's buttons are hidden.
		hidden := press(t, m, "v")
		assert.Equal(t, want, strings.Contains(seen(hidden), "d delete"), "hint on %s", id)
	}
	m.profilesList.SelectID(m.profile)
	m = press(t, m, "d")
	assert.Nil(t, m.confirm)
	assert.Contains(t, m.status, "Can't remove the active profile")
}

func TestHidingThePanelShutsTheFullDetail(t *testing.T) {
	m := panelOf(playground(t, 80, 24), secTuples)
	m = press(t, m, "tab")
	require.True(t, m.detailFull)
	m = sized(t, m, 150, 42)
	m = press(t, m, "v")
	m = sized(t, m, 80, 24)
	assert.False(t, m.detailFull)
	assert.False(t, m.detailShown())
}
