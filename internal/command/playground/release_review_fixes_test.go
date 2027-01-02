package playground

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// twoProfiles is the playground on Profiles, connected with "dev" and with
// "other", which signs in with a client secret, selected.
func twoProfiles(t *testing.T) Model {
	t.Helper()
	keyring.MockInit()
	configtest.Isolate(t)
	cfg, err := config.LoadFrom(filepath.Join(t.TempDir(), "config.toml"))
	require.NoError(t, err)
	cfg.Set("dev", config.Profile{APIURL: "https://dev.example"})
	cfg.Set("other", config.Profile{APIURL: "https://other.example", Auth: config.Auth{
		Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "hidden", TokenURL: "https://issuer.example/token",
	}})
	require.NoError(t, cfg.Use("dev"))
	m := newModel(context.Background(), cli.New(log.New(io.Discard), cfg, "test"), offlineClient(), "", "")
	m = sized(t, m, 150, 42)
	m.section, m.focus = secProfiles, shell.FocusPanel
	m.profilesList.SelectID("other")
	return m
}

func selectedProfile(t *testing.T, m Model) string {
	t.Helper()
	it, ok := m.profilesList.Selected()
	require.True(t, ok)
	return it.ID
}

func TestSavingAProfileKeepsItSelected(t *testing.T) {
	m := twoProfiles(t)
	m, _ = send(t, m, key("e"))
	require.Equal(t, "other", m.profileEditName)
	vals := m.form.Values()
	vals[1] = "store-7"
	m.form.SetValues(vals)
	m, _ = send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	require.Equal(t, formNone, m.formKind, m.formErr)
	p, _ := m.cli.Config.Get("other")
	require.Equal(t, "store-7", p.StoreID)
	assert.Equal(t, "other", selectedProfile(t, m))
}

func TestTheProfileFormSaysWhyItNeedsTheSecretAgain(t *testing.T) {
	m := twoProfiles(t)
	m, _ = send(t, m, key("e"))
	assert.Contains(t, seen(m), "leave blank to keep current")
	vals := m.form.Values()
	vals[0] = "https://new.example"
	m.form.SetValues(vals)
	m, _ = send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	assert.Contains(t, seen(m), "Client secret required: the API URL changed")

	// Another way to sign in has no secret to keep.
	m.profileAuthMethod = config.AuthAPIToken
	m.form = m.newProfileForm(false, config.AuthAPIToken, 80)
	assert.NotContains(t, seen(m), "leave blank to keep current")
}

func TestAPILogsNameTheKeyThatOpensTheDetails(t *testing.T) {
	m := newTestModel().(Model)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry())
	m.section, m.focus, m.apiLogTab = secAPILogs, shell.FocusPanel, apiLogTabReqBody
	m = sized(t, m, 150, 42)
	require.Contains(t, footerKeys(m), "↵ close details")
	m, _ = send(t, m, key("enter"))
	require.False(t, m.panelShown())
	got := footerKeys(m)
	assert.Contains(t, got, "↵ open details")
	assert.NotContains(t, got, "raw/pretty")
	m, _ = send(t, m, key("enter"))
	assert.True(t, m.panelShown())
}

// A question the server did not answer is the one r asks again.
func TestRAsksTheFailedQuestionAgain(t *testing.T) {
	m := openStore(t, secQuery)
	m = sized(t, m, 150, 42)
	vals := [3]string{"user:anne", "viewer", "document:roadmap"}
	nm, _ := m.rerunHistory(histEntry{mode: "check", vals: vals})
	m = nm.(Model)
	m = feed(t, m, queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: m.queryGen, mode: "check", vals: vals, err: io.ErrUnexpectedEOF})
	require.True(t, m.outage)
	require.Contains(t, seen(m), "r try again")
	m, cmd := send(t, m, key("r"))
	assert.NotNil(t, cmd)
	assert.NotZero(t, m.queryPendingGen, "the question is on its way again")
	assert.Equal(t, vals[:], m.qform.Values()[:3])
}

func TestAskingAboutATupleOfADroppedRelationIsNotSent(t *testing.T) {
	m := openStore(t, secTuples)
	m = sized(t, m, 150, 42)
	gone := openfga.TupleKey{User: "user:anne", Relation: "gone", Object: "document:roadmap"}
	for name, ask := range map[string]func(openfga.TupleKey) (tea.Model, tea.Cmd){"check": m.checkTuple, "who": m.whoCanAccess} {
		nm, _ := ask(gone)
		got := nm.(Model)
		assert.Zero(t, got.queryPendingGen, name)
		assert.Contains(t, got.result.err.Error(), "document has no relation gone, it has: ", name)
	}
}

func TestTheFirstModelOfAStoreLeavesNoOldOne(t *testing.T) {
	said, failed := appliedWords(modelAppliedMsg{modelID: "model-1"})
	assert.False(t, failed)
	assert.Equal(t, "Wrote the model", said)
	said, _ = appliedWords(modelAppliedMsg{modelID: "model-2", origin: mutationOrigin{modelID: "model-1"}})
	assert.Equal(t, "Wrote a new version; the old one stays (m switches)", said)
}

func TestTheVersionPickerSaysWhenItCouldNotLoad(t *testing.T) {
	m := openStore(t, secModel)
	m = sized(t, m, 150, 42)
	m.models = nil
	m.populateModels()
	m, _ = send(t, m, key("m"))
	m = feed(t, m, modelsListedMsg{storeID: m.storeID, gen: m.modelsGen, err: io.ErrUnexpectedEOF})
	require.True(t, m.modelPicking)
	assert.Contains(t, seen(m), "Could not load the versions")
	assert.NotContains(t, seen(m), "No items.")
}
