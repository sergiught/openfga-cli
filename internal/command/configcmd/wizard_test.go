package configcmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/config"
)

// fakeProber stands in for a live openfga client so wizard flow can be driven
// without a server.
type fakeProber struct {
	storeList  []openfga.Store
	modelList  []openfga.AuthorizationModel
	storesErr  error
	modelsErr  error
	gotStoreID string
}

func (f *fakeProber) stores(context.Context) ([]openfga.Store, error) {
	return f.storeList, f.storesErr
}

func (f *fakeProber) models(_ context.Context, storeID string) ([]openfga.AuthorizationModel, error) {
	f.gotStoreID = storeID
	return f.modelList, f.modelsErr
}

func newTestWizard(fake *fakeProber) *wizardModel {
	m := newWizard(context.Background(), time.Second, wizardSeed{profile: "default"})
	m.newProber = func(string, config.Auth, time.Duration) prober { return fake }
	return m
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	default:
		return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
}

func send(m *wizardModel, msg tea.Msg) { m.Update(msg) }

func TestWizardHappyPath(t *testing.T) {
	fake := &fakeProber{
		storeList: []openfga.Store{
			{ID: "01S1", Name: "alpha"},
			{ID: "01S2", Name: "beta"},
		},
		modelList: []openfga.AuthorizationModel{{ID: "01M1", SchemaVersion: "1.1"}},
	}
	m := newTestWizard(fake)

	send(m, key("enter")) // welcome -> connection
	if m.step != stepConnection {
		t.Fatalf("expected connection step, got %d", m.step)
	}
	send(m, key("enter")) // submit default API URL -> auth method
	if m.step != stepAuthMethod {
		t.Fatalf("expected auth-method step, got %d", m.step)
	}

	// Choose "None" (4th option) so the flow skips the details step.
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("enter"))
	if m.step != stepProbe {
		t.Fatalf("expected probe step, got %d", m.step)
	}
	if m.values.auth.Method != "" {
		t.Fatalf("expected no auth, got %q", m.values.auth.Method)
	}

	// Simulate the async store probe completing successfully.
	send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
	if !m.probed || m.connErr != nil {
		t.Fatalf("probe should have succeeded: probed=%v err=%v", m.probed, m.connErr)
	}
	send(m, key("enter")) // continue -> store picker
	if m.step != stepStore || m.storeManual {
		t.Fatalf("expected store picker, got step=%d manual=%v", m.step, m.storeManual)
	}

	send(m, key("enter")) // pick first store (alpha)
	if m.values.storeID != "01S1" {
		t.Fatalf("store = %q, want 01S1", m.values.storeID)
	}
	if m.step != stepModel {
		t.Fatalf("expected model step, got %d", m.step)
	}

	send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
	if m.modelLoading {
		t.Fatal("models should have loaded")
	}

	send(m, key("enter")) // pick "always latest" (default cursor)
	if m.values.modelID != "" {
		t.Fatalf("model = %q, want empty (latest)", m.values.modelID)
	}
	if m.step != stepReview {
		t.Fatalf("expected review step, got %d", m.step)
	}

	_, cmd := m.Update(key("enter")) // save
	if !m.done {
		t.Fatal("expected done after save")
	}
	if cmd == nil {
		t.Fatal("save should return a quit command")
	}
}

func TestWizardProbeFailureFallsBackToManual(t *testing.T) {
	m := newTestWizard(&fakeProber{})

	send(m, key("enter")) // welcome -> connection
	send(m, key("enter")) // -> auth method
	// Pick None.
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("enter")) // -> probe

	send(m, storesMsg{attempt: m.attempt, err: errors.New("connection refused")})
	if m.connErr == nil {
		t.Fatal("expected a connection error")
	}
	send(m, key("enter")) // continue despite failure -> store step

	if m.step != stepStore || !m.storeManual {
		t.Fatalf("expected manual store entry, got step=%d manual=%v", m.step, m.storeManual)
	}
	m.storeForm.SetValues([]string{"01MANUAL"})
	send(m, key("enter")) // submit manual store

	if m.values.storeID != "01MANUAL" {
		t.Fatalf("store = %q, want 01MANUAL", m.values.storeID)
	}
	// No connection: the model step must go straight to manual entry too.
	if m.step != stepModel || !m.modelManual {
		t.Fatalf("expected manual model entry, got step=%d manual=%v", m.step, m.modelManual)
	}
	send(m, key("enter")) // blank model -> review
	if m.step != stepReview {
		t.Fatalf("expected review step, got %d", m.step)
	}
}

func TestWizardCancelOnWelcome(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	_, cmd := m.Update(key("esc"))
	if !m.cancelled {
		t.Fatal("esc on welcome should cancel")
	}
	if cmd == nil {
		t.Fatal("cancel should return a quit command")
	}
}

func TestWizardSkipStoreGoesToReview(t *testing.T) {
	fake := &fakeProber{storeList: []openfga.Store{{ID: "01S1", Name: "alpha"}}}
	m := newTestWizard(fake)

	send(m, key("enter")) // -> connection
	send(m, key("enter")) // -> auth method
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("enter")) // None -> probe
	send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
	send(m, key("enter")) // -> store picker

	// Picker items: alpha, "Enter manually", "Skip". Move to Skip (index 2).
	send(m, key("down")) // manual
	send(m, key("down")) // skip
	send(m, key("enter"))

	if m.values.storeID != "" {
		t.Fatalf("store should be empty when skipped, got %q", m.values.storeID)
	}
	if m.step != stepReview {
		t.Fatalf("skipping the store should jump to review, got step %d", m.step)
	}
}

func TestAssembleAuth(t *testing.T) {
	cc := assembleAuth(config.AuthClientCredentials, []string{"id", "secret", "https://issuer/token", "aud", "read write"})
	if cc.Method != config.AuthClientCredentials || cc.ClientID != "id" || cc.ClientSecret != "secret" ||
		cc.TokenURL != "https://issuer/token" || cc.Audience != "aud" || len(cc.Scopes) != 2 {
		t.Fatalf("client_credentials assembled wrong: %+v", cc)
	}
	if err := cc.Validate(); err != nil {
		t.Fatalf("assembled client_credentials should validate: %v", err)
	}

	jwt := assembleAuth(config.AuthPrivateKeyJWT, []string{"id", "https://issuer/token", "/key.pem", ""})
	if jwt.Method != config.AuthPrivateKeyJWT || jwt.KeyFile != "/key.pem" || jwt.ClientID != "id" {
		t.Fatalf("private_key_jwt assembled wrong: %+v", jwt)
	}
	if err := jwt.Validate(); err != nil {
		t.Fatalf("assembled private_key_jwt should validate: %v", err)
	}
}

// TestProberCommands runs the async command builders and confirms they invoke
// the prober and marshal its results into the right messages.
func TestProberCommands(t *testing.T) {
	fake := &fakeProber{
		storeList: []openfga.Store{{ID: "01S1", Name: "alpha"}},
		modelList: []openfga.AuthorizationModel{{ID: "01M1"}},
	}
	m := newTestWizard(fake)
	m.values.storeID = "01S1"

	sm, ok := m.probeStores()().(storesMsg)
	if !ok || sm.err != nil || len(sm.stores) != 1 {
		t.Fatalf("probeStores returned %+v (ok=%v)", sm, ok)
	}

	mm, ok := m.probeModels("01S1")().(modelsMsg)
	if !ok || mm.err != nil || len(mm.models) != 1 {
		t.Fatalf("probeModels returned %+v (ok=%v)", mm, ok)
	}
	if fake.gotStoreID != "01S1" {
		t.Fatalf("prober saw store %q, want 01S1", fake.gotStoreID)
	}
}

// TestWizardRenderSmoke walks the tour and renders each step, asserting the
// frame is produced without panicking and carries the step's title. Set -v to
// eyeball the frames.
func TestWizardRenderSmoke(t *testing.T) {
	fake := &fakeProber{
		storeList: []openfga.Store{{ID: "01HZ1", Name: "docs-app"}, {ID: "01HZ2", Name: "ci"}},
		modelList: []openfga.AuthorizationModel{{ID: "01MODEL1", SchemaVersion: "1.1"}},
	}
	m := newTestWizard(fake)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})

	frame := func(label string) {
		out := m.viewString()
		if out == "" {
			t.Fatalf("%s: empty frame", label)
		}
		t.Logf("\n===== %s =====\n%s", label, out)
	}

	frame("welcome")
	send(m, key("enter")) // connection
	frame("connection")
	send(m, key("enter")) // auth method
	frame("auth-method")
	send(m, key("enter")) // pick API token -> details
	frame("auth-details (api token)")
	m.authForm.SetValues([]string{"secret-token"})
	send(m, key("enter")) // -> probe (loading)
	frame("probe (connecting)")
	send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
	frame("probe (connected)")
	send(m, key("enter")) // store picker
	frame("store picker")
	send(m, key("enter")) // pick docs-app -> model
	send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
	frame("model picker")
	send(m, key("enter")) // latest -> review
	frame("review")
}

func TestValidateURL(t *testing.T) {
	for _, ok := range []string{"http://localhost:8080", "https://fga.example.com"} {
		if err := validateURL(ok); err != nil {
			t.Errorf("%q should be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ftp://x", "not a url", "localhost:8080"} {
		if err := validateURL(bad); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

// The card must fit the terminal: on a short one the logo gives way to a
// one-line name, so the card (and its footer) is not clipped.
func TestWizardCardFitsShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{70, 20}, {70, 24}, {70, 29}, {90, 30}, {90, 40}} {
		m := newTestWizard(&fakeProber{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		out := ansi.Strip(m.viewString())
		if h := lipgloss.Height(out); h != size[1] {
			t.Errorf("%dx%d: frame is %d rows\n%s", size[0], size[1], h, out)
		}
		if !strings.Contains(out, "╰") || !strings.Contains(out, "↵ begin") {
			t.Errorf("%dx%d: card clipped\n%s", size[0], size[1], out)
		}
	}
}

// The welcome copy wraps to the card's interior, so no word is orphaned on a
// line of its own by a second wrap.
func TestWizardWelcomeCopyWrapsOnce(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 40})
	for _, l := range strings.Split(ansi.Strip(m.viewString()), "\n") {
		if w := strings.TrimSpace(strings.Trim(l, "│ ")); w == "and" || w == "optional" || w == "model." {
			t.Errorf("orphaned word line %q", l)
		}
	}
}

func TestWizardEscFromManualStoreGoesBackToProbe(t *testing.T) {
	for name, msg := range map[string]storesMsg{
		"zero stores": {},
		"error":       {err: errors.New("connection refused")},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestWizard(&fakeProber{})
			send(m, key("enter")) // welcome -> connection
			send(m, key("enter")) // -> auth method
			send(m, key("down"))
			send(m, key("down"))
			send(m, key("down"))
			send(m, key("enter")) // None -> probe
			msg.attempt = m.attempt
			send(m, msg)
			send(m, key("enter")) // -> store step
			if m.step != stepStore || !m.storeManual {
				t.Fatalf("setup: step=%d manual=%v", m.step, m.storeManual)
			}
			send(m, key("esc"))
			if m.step != stepProbe {
				t.Fatalf("step = %d, want stepProbe", m.step)
			}
			if m.viewString() == "" {
				t.Fatal("empty view")
			}
		})
	}
}

// toAuthDetails walks to the API token step (welcome, server, auth method).
func toAuthDetails(m *wizardModel) {
	send(m, key("enter"))
	send(m, key("enter"))
	send(m, key("enter")) // first method: API token
}

func TestWizardBackToServerKeepsTheURLEditable(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	send(m, key("enter"))
	send(m, key("enter"))
	send(m, key("esc"))
	send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.step != stepConnection {
		t.Fatalf("step = %d, want stepConnection", m.step)
	}
	if got, want := m.connForm.Values()[0], config.DefaultAPIURL[:len(config.DefaultAPIURL)-1]; got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}

func TestWizardBackToEveryFormStepIsEditable(t *testing.T) {
	typed := func(f func() []string) string { v := f(); return v[len(v)-1] }
	t.Run("auth details", func(t *testing.T) {
		m := newTestWizard(&fakeProber{})
		toAuthDetails(m)
		send(m, key("t"))
		send(m, key("enter")) // token -> probe
		send(m, key("esc"))   // back to auth details
		send(m, key("x"))
		if m.step != stepAuthDetails || !strings.HasSuffix(typed(m.authForm.Values), "x") {
			t.Fatalf("step = %d, values = %q", m.step, m.authForm.Values())
		}
	})
	t.Run("store manual", func(t *testing.T) {
		m := newTestWizard(&fakeProber{})
		send(m, key("enter"))
		send(m, key("enter"))
		send(m, key("down"))
		send(m, key("down"))
		send(m, key("down"))
		send(m, key("enter")) // None -> probe
		send(m, storesMsg{attempt: m.attempt})
		send(m, key("enter")) // -> manual store step
		send(m, key("a"))
		send(m, key("enter")) // -> model step (offline: manual model)
		send(m, key("esc"))   // back to store
		send(m, key("x"))
		if m.step != stepStore || !strings.HasSuffix(typed(m.storeForm.Values), "x") {
			t.Fatalf("step = %d, values = %q", m.step, m.storeForm.Values())
		}
	})
	t.Run("model manual", func(t *testing.T) {
		m := newTestWizard(&fakeProber{})
		send(m, key("enter"))
		send(m, key("enter"))
		send(m, key("down"))
		send(m, key("down"))
		send(m, key("down"))
		send(m, key("enter"))
		send(m, storesMsg{attempt: m.attempt, err: errors.New("down")})
		send(m, key("enter"))
		send(m, key("a"))
		send(m, key("enter")) // -> manual model
		send(m, key("b"))
		send(m, key("enter")) // -> review
		send(m, key("esc"))   // back to model
		send(m, key("x"))
		if m.step != stepModel || !strings.HasSuffix(typed(m.modelForm.Values), "x") {
			t.Fatalf("step = %d, values = %q", m.step, m.modelForm.Values())
		}
	})
}

func TestWizardAcceptsPaste(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	send(m, key("enter"))
	m.connForm.SetValues([]string{""})
	send(m, tea.PasteMsg{Content: "https://pasted.example"})
	if got := m.connForm.Values()[0]; !strings.Contains(got, "https://pasted.example") {
		t.Fatalf("url = %q", got)
	}
}

func TestWizardTypingAfterTheDefaultURLAppends(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	send(m, key("enter"))
	for _, c := range "abc" {
		send(m, key(string(c)))
	}
	if got, want := m.connForm.Values()[0], config.DefaultAPIURL+"abc"; got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}

func TestWizardDownKeepsTheTokenError(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	toAuthDetails(m)
	send(m, key("enter")) // empty token -> inline error
	if !strings.Contains(m.viewString(), "enter an API token") {
		t.Fatalf("setup: no error shown:\n%s", m.viewString())
	}
	send(m, key("down"))
	if !strings.Contains(m.viewString(), "enter an API token") {
		t.Fatalf("down cleared the error:\n%s", m.viewString())
	}
}

func TestAuthFormRequiredChecksRunOnSubmitNotOnTab(t *testing.T) {
	for _, method := range []string{config.AuthAPIToken, config.AuthClientCredentials, config.AuthPrivateKeyJWT} {
		t.Run(method, func(t *testing.T) {
			f := buildAuthForm(method)
			f.Init()
			f.Update(key("tab"))
			if e := f.View(); strings.Contains(e, "enter a") || strings.Contains(e, "enter an") {
				t.Fatalf("tabbing past an empty field nagged:\n%s", e)
			}
			f.FocusIndex(0)
			for i := 0; i < 6 && !strings.Contains(f.FocusedError(), "enter a"); i++ {
				f.Update(key("enter"))
			}
			if !strings.Contains(f.FocusedError(), "enter a") {
				t.Fatalf("submit must flag the empty required field, got %q", f.FocusedError())
			}
		})
	}
}

const (
	serverA = "http://a.example"
	serverB = "http://b.example"
)

// newServersWizard answers each API URL with its own fake, on the welcome screen.
func newServersWizard(servers map[string]*fakeProber) *wizardModel {
	m := newTestWizard(&fakeProber{})
	m.newProber = func(apiURL string, _ config.Auth, _ time.Duration) prober { return servers[apiURL] }
	send(m, key("enter"))
	return m
}

// connect submits apiURL with no auth and returns the probe's reply without
// delivering it, so a test chooses when it arrives.
func connect(t *testing.T, m *wizardModel, apiURL string) tea.Msg {
	t.Helper()
	m.connForm.SetValues([]string{apiURL})
	send(m, key("enter"))
	m.authPick.SetCursor(3) // None
	_, cmd := m.Update(key("enter"))
	return reply(t, cmd)
}

// reply runs a batched command and returns the answer it carries.
func reply(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd != nil {
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				switch msg := c().(type) {
				case storesMsg, modelsMsg:
					return msg
				}
			}
		}
	}
	t.Fatal("no request was started")
	return nil
}

func escTo(t *testing.T, m *wizardModel, s step) {
	t.Helper()
	for range 8 {
		if m.step == s {
			return
		}
		send(m, key("esc"))
	}
	t.Fatalf("esc never reached step %d, at %d", s, m.step)
}

func TestWizardIgnoresAnEarlierProbe(t *testing.T) {
	servers := map[string]*fakeProber{
		serverA: {storeList: []openfga.Store{{ID: "01A", Name: "from-a"}}, storesErr: errors.New("a says 500")},
		serverB: {storeList: []openfga.Store{{ID: "01B", Name: "from-b"}}},
	}
	onlyB := func(t *testing.T, m *wizardModel) {
		t.Helper()
		if !m.probed || m.connErr != nil || len(m.stores) != 1 || m.stores[0].ID != "01B" {
			t.Fatalf("probed=%v err=%v stores=%+v, want only B's", m.probed, m.connErr, m.stores)
		}
	}

	t.Run("before the new reply", func(t *testing.T) {
		m := newServersWizard(servers)
		a := connect(t, m, serverA)
		escTo(t, m, stepConnection)
		b := connect(t, m, serverB)
		send(m, a)
		if m.probed || m.connErr != nil || m.stores != nil {
			t.Fatalf("A's reply was taken: probed=%v err=%v stores=%+v", m.probed, m.connErr, m.stores)
		}
		send(m, b)
		onlyB(t, m)
	})
	t.Run("after the new reply", func(t *testing.T) {
		m := newServersWizard(servers)
		a := connect(t, m, serverA)
		escTo(t, m, stepConnection)
		send(m, connect(t, m, serverB))
		send(m, a)
		onlyB(t, m)
	})
	t.Run("after stepping back, before a new probe", func(t *testing.T) {
		m := newServersWizard(servers)
		a := connect(t, m, serverA)
		send(m, key("esc"))
		send(m, a)
		if m.probed || m.connErr != nil || m.stores != nil {
			t.Fatalf("A's reply was taken: probed=%v err=%v stores=%+v", m.probed, m.connErr, m.stores)
		}
	})
}

func TestWizardIgnoresAnEarlierModelLoad(t *testing.T) {
	// The same store ID on both servers, so the ID alone cannot tell them apart.
	stores := []openfga.Store{{ID: "01S1", Name: "alpha"}}
	servers := map[string]*fakeProber{
		serverA: {storeList: stores, modelList: []openfga.AuthorizationModel{{ID: "01MA"}}},
		serverB: {storeList: stores, modelList: []openfga.AuthorizationModel{{ID: "01MB"}}},
	}
	pickStore := func(t *testing.T, m *wizardModel) tea.Msg {
		t.Helper()
		send(m, key("enter")) // probe -> store picker
		_, cmd := m.Update(key("enter"))
		return reply(t, cmd)
	}

	t.Run("after stepping back", func(t *testing.T) {
		m := newServersWizard(servers)
		send(m, connect(t, m, serverA))
		a := pickStore(t, m)
		send(m, key("esc"))
		send(m, a)
		if !m.modelLoading || m.models != nil {
			t.Fatalf("A's reply was taken: loading=%v models=%+v", m.modelLoading, m.models)
		}
	})
	t.Run("on another server", func(t *testing.T) {
		m := newServersWizard(servers)
		send(m, connect(t, m, serverA))
		a := pickStore(t, m)
		escTo(t, m, stepConnection)
		send(m, connect(t, m, serverB))
		b := pickStore(t, m)
		send(m, a)
		if !m.modelLoading || m.models != nil {
			t.Fatalf("A's reply was taken: loading=%v models=%+v", m.modelLoading, m.models)
		}
		send(m, b)
		send(m, a)
		if m.modelLoading || len(m.models) != 1 || m.models[0].ID != "01MB" {
			t.Fatalf("loading=%v models=%+v, want only B's", m.modelLoading, m.models)
		}
	})
}

func TestWizardEscNeverOffersAnotherServersStores(t *testing.T) {
	for name, b := range map[string]*fakeProber{
		"failed":  {storesErr: errors.New("403")},
		"refused": {storesErr: errors.New("connection refused")},
		"empty":   {},
	} {
		t.Run(name, func(t *testing.T) {
			m := newServersWizard(map[string]*fakeProber{
				serverA: {storeList: []openfga.Store{{ID: "01A", Name: "from-a"}}},
				serverB: b,
			})
			send(m, connect(t, m, serverA))
			send(m, key("enter")) // -> A's store picker
			escTo(t, m, stepConnection)
			send(m, connect(t, m, serverB))
			send(m, key("enter")) // -> manual store entry
			send(m, key("esc"))
			if m.step != stepProbe || strings.Contains(m.viewString(), "from-a") {
				t.Fatalf("step = %d, want the probe step and none of A's stores:\n%s", m.step, m.viewString())
			}
		})
	}
}

func TestWizardNoStoreDropsTheEarlierModel(t *testing.T) {
	for name, skip := range map[string]func(*wizardModel){
		"skip": func(m *wizardModel) {
			send(m, key("down")) // manual
			send(m, key("down")) // skip
			send(m, key("enter"))
		},
		"blank ID": func(m *wizardModel) {
			send(m, key("down"))
			send(m, key("enter")) // manual
			send(m, key("enter"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newServersWizard(map[string]*fakeProber{
				serverA: {storeList: []openfga.Store{{ID: "01A"}}, modelList: []openfga.AuthorizationModel{{ID: "01MA"}}},
				serverB: {storeList: []openfga.Store{{ID: "01B"}}},
			})
			send(m, connect(t, m, serverA))
			send(m, key("enter")) // -> store picker
			_, cmd := m.Update(key("enter"))
			send(m, reply(t, cmd))
			send(m, key("down"))
			send(m, key("enter")) // pin 01MA -> review
			escTo(t, m, stepConnection)
			send(m, connect(t, m, serverB))
			send(m, key("enter")) // -> store picker
			skip(m)
			if m.step != stepReview || m.values.storeID != "" || m.values.modelID != "" {
				t.Fatalf("step=%d store=%q model=%q, want a review with neither", m.step, m.values.storeID, m.values.modelID)
			}
		})
	}
}

// A model load abandoned with esc is never answered, so the offline model step
// must not go on waiting for it.
func TestWizardOfflineModelEntryAfterAnAbandonedLoad(t *testing.T) {
	m := newServersWizard(map[string]*fakeProber{
		serverA: {storeList: []openfga.Store{{ID: "01A"}}},
		serverB: {storesErr: errors.New("connection refused")},
	})
	send(m, connect(t, m, serverA))
	send(m, key("enter")) // -> store picker
	send(m, key("enter")) // pick 01A; the model load stays unanswered
	escTo(t, m, stepConnection)
	send(m, connect(t, m, serverB))
	send(m, key("enter")) // -> manual store entry
	send(m, key("s"))
	send(m, key("enter")) // -> manual model entry
	send(m, key("x"))
	send(m, key("enter"))
	if m.step != stepReview || m.values.modelID != "x" {
		t.Fatalf("step=%d loading=%v model=%q, want a review with the typed model", m.step, m.modelLoading, m.values.modelID)
	}
}
