package configcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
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
	m.newProber = func(string, config.Auth, []string, time.Duration) prober { return fake }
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
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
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
	m.authPick.SetCursor(3) // None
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
	m.authPick.SetCursor(3) // None
	send(m, key("enter"))   // -> probe

	send(m, storesMsg{attempt: m.attempt, err: errors.New("connection refused")})
	if m.connErr == nil {
		t.Fatal("expected a connection error")
	}
	goOn(m) // continue despite failure -> store step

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

	send(m, key("enter"))   // -> connection
	send(m, key("enter"))   // -> auth method
	m.authPick.SetCursor(3) // None
	send(m, key("enter"))   // None -> probe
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
	m.authPick.SetCursor(0)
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
			send(m, key("enter"))   // welcome -> connection
			send(m, key("enter"))   // -> auth method
			m.authPick.SetCursor(3) // None
			send(m, key("enter"))   // None -> probe
			msg.attempt = m.attempt
			send(m, msg)
			goOn(m) // -> store step
			if msg.err == nil {
				send(m, key("down"))  // without stores, going on comes first
				send(m, key("enter")) // -> manual entry
				send(m, key("esc"))   // back to the list
				send(m, key("enter")) // the cursor is still on manual entry
			}
			if m.step != stepStore || !m.storeManual {
				t.Fatalf("setup: step=%d manual=%v", m.step, m.storeManual)
			}
			send(m, key("esc"))
			if msg.err == nil {
				send(m, key("esc")) // manual entry backs out to the list first
			}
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
	m.authPick.SetCursor(0)
	send(m, key("enter")) // first method: API token
}

func TestWizardBackToServerKeepsTheURLEditable(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	send(m, key("enter"))
	send(m, key("enter"))
	send(m, key("esc"))
	send(m, key("x"))
	if m.step != stepConnection {
		t.Fatalf("step = %d, want stepConnection", m.step)
	}
	if got := m.connForm.Values()[0]; got != "x" {
		t.Fatalf("url = %q, want x", got)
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
		m.authPick.SetCursor(3) // None
		send(m, key("enter"))   // None -> probe
		send(m, storesMsg{attempt: m.attempt})
		send(m, key("enter")) // -> store step
		send(m, key("down"))  // without stores, going on comes first
		send(m, key("enter")) // -> manual entry
		send(m, key("a"))
		send(m, key("enter")) // -> model step (offline: manual model)
		send(m, key("esc"))   // back to the list
		send(m, key("down"))
		send(m, key("enter")) // -> manual entry again
		send(m, key("x"))
		if m.step != stepStore || !strings.HasSuffix(typed(m.storeForm.Values), "x") {
			t.Fatalf("step = %d, values = %q", m.step, m.storeForm.Values())
		}
	})
	t.Run("model manual", func(t *testing.T) {
		m := newTestWizard(&fakeProber{})
		send(m, key("enter"))
		send(m, key("enter"))
		m.authPick.SetCursor(3) // None
		send(m, key("enter"))
		send(m, storesMsg{attempt: m.attempt, err: errors.New("down")})
		goOn(m)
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

func TestWizardDownKeepsTheTokenError(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	toAuthDetails(m)
	send(m, key("enter")) // empty token -> inline error
	if !strings.Contains(m.viewString(), "Enter the API token.") {
		t.Fatalf("setup: no error shown:\n%s", m.viewString())
	}
	send(m, key("down"))
	if !strings.Contains(m.viewString(), "Enter the API token.") {
		t.Fatalf("down cleared the error:\n%s", m.viewString())
	}
}

func TestAuthFormRequiredChecksRunOnSubmitNotOnTab(t *testing.T) {
	for _, method := range []string{config.AuthAPIToken, config.AuthClientCredentials, config.AuthPrivateKeyJWT} {
		t.Run(method, func(t *testing.T) {
			f := buildAuthForm(method, "")
			f.Init()
			f.Update(key("tab"))
			if e := f.View(); strings.Contains(e, "Enter the") {
				t.Fatalf("tabbing past an empty field nagged:\n%s", e)
			}
			f.FocusIndex(0)
			for i := 0; i < 6 && !strings.Contains(f.FocusedError(), "Enter the"); i++ {
				f.Update(key("enter"))
			}
			if !strings.Contains(f.FocusedError(), "Enter the") {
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
	m.newProber = func(apiURL string, _ config.Auth, _ []string, _ time.Duration) prober { return servers[apiURL] }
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
			goOn(m) // -> manual store entry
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
	goOn(m) // -> manual store entry
	send(m, key("s"))
	send(m, key("enter")) // -> manual model entry
	send(m, key("x"))
	send(m, key("enter"))
	if m.step != stepReview || m.values.modelID != "x" {
		t.Fatalf("step=%d loading=%v model=%q, want a review with the typed model", m.step, m.modelLoading, m.values.modelID)
	}
}

// probeSeen is one connection the wizard asked for.
type probeSeen struct {
	url     string
	auth    config.Auth
	headers []string
}

// existingWizard is the wizard init would open on the prod profile, with every
// connection it asks for recorded.
func existingWizard(t *testing.T, c *cli.CLI) (*wizardModel, *[]probeSeen, *fakeProber) {
	t.Helper()
	m := newWizard(context.Background(), time.Second, seedFor(c, "prod", "", "", ""))
	seen := &[]probeSeen{}
	fake := &fakeProber{
		storeList: []openfga.Store{{ID: "01S1", Name: "alpha"}, {ID: "01S2", Name: "beta"}},
		modelList: []openfga.AuthorizationModel{{ID: "01M1"}, {ID: "01M2"}},
	}
	m.newProber = func(url string, auth config.Auth, headers []string, _ time.Duration) prober {
		*seen = append(*seen, probeSeen{url, auth, headers})
		return fake
	}
	return m, seen, fake
}

// enterToReview presses Enter on every screen, changing nothing.
func enterToReview(t *testing.T, m *wizardModel, fake *fakeProber) {
	t.Helper()
	for range 30 {
		switch {
		case m.step == stepReview:
			return
		case m.step == stepProbe && !m.probed:
			send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
		case m.step == stepModel && m.modelLoading:
			send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
		case m.step == stepProbe:
			goOn(m)
		default:
			send(m, key("enter"))
		}
	}
	t.Fatalf("stuck on step %d:\n%s", m.step, m.viewString())
}

func TestWizardKeepsTheSignIn(t *testing.T) {
	for name, auth := range signIns() {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(auth))
			before := saved(t)
			m, seen, fake := existingWizard(t, c)
			m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
			openRow(t, m, rowURL)
			enterToReview(t, m, fake)

			if !reflect.DeepEqual(m.values.auth, before.Auth) {
				t.Errorf("auth = %+v, want %+v", m.values.auth, before.Auth)
			}
			if m.values.apiURL != serverA || m.values.storeID != "01S2" || m.values.modelID != "01M2" {
				t.Errorf("values = %+v", m.values)
			}
			// The probe needs the real secrets, not what the file says.
			for _, p := range *seen {
				if !reflect.DeepEqual(p.auth, commandsSignIn(t)) || !reflect.DeepEqual(p.headers, before.Headers) {
					t.Errorf("probed with %+v %q", p.auth, p.headers)
				}
			}
			if len(*seen) != 2 {
				t.Errorf("probes = %d, want 2", len(*seen))
			}
			review := ansi.Strip(m.viewString())
			if !strings.Contains(review, "2 kept") || strings.Contains(review, "replaces") {
				t.Errorf("review:\n%s", review)
			}
		})
	}
}

// toNewServer submits another API URL on the connection step.
func toNewServer(t *testing.T, m *wizardModel, url string) {
	t.Helper()
	openRow(t, m, rowURL)
	m.connForm.SetValues([]string{url})
	send(m, key("enter"))
}

func TestWizardOnAnotherServerDropsTheSignIn(t *testing.T) {
	for name, auth := range signIns() {
		if auth.Method == "" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(auth))
			m, seen, _ := existingWizard(t, c)
			toNewServer(t, m, serverB)
			m.authPick.SetCursor(map[string]int{config.AuthClientCredentials: 1, config.AuthPrivateKeyJWT: 2}[auth.Method])
			send(m, key("enter"))
			for _, v := range m.authForm.Values() {
				if v != "" {
					t.Fatalf("form holds %q", m.authForm.Values())
				}
			}
			// The secret is required again.
			for range 8 {
				send(m, key("enter"))
			}
			if m.step != stepAuthDetails {
				t.Fatalf("blank sign-in was accepted, step %d", m.step)
			}
			send(m, key("esc"))
			m.authPick.SetCursor(3) // None
			send(m, key("enter"))
			if len(*seen) != 1 || !reflect.DeepEqual((*seen)[0], probeSeen{url: serverB}) {
				t.Fatalf("probed %+v", *seen)
			}
		})
	}
}

// A user can look at another server and come back.
func TestWizardBackOnTheFirstServerKeepsAgain(t *testing.T) {
	auth := signIns()["client credentials"]
	c := profileCLI(t, oldProfile(auth))
	m, seen, fake := existingWizard(t, c)
	toNewServer(t, m, serverB)
	send(m, key("enter")) // API token, the default on an unknown server
	send(m, key("t"))
	send(m, key("enter"))
	send(m, storesMsg{attempt: m.attempt, stores: fake.storeList})
	escTo(t, m, stepConnection)
	m.connForm.SetValues([]string{serverA + "/"})
	enterToReview(t, m, fake)
	if !reflect.DeepEqual(m.values.auth, saved(t).Auth) || m.values.storeID != "01S2" || m.values.modelID != "01M2" {
		t.Fatalf("values = %+v", m.values)
	}
	for _, p := range *seen {
		if p.url == serverB && (p.auth.Token != "t" || p.headers != nil) {
			t.Fatalf("probed %+v", p)
		}
	}
}

// Going back over the sign-in must not put the profile's values back over the
// ones just typed.
func TestWizardEscKeepsTheEditedSignIn(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["client credentials"]))
	m, _, _ := existingWizard(t, c)
	openRow(t, m, rowSignIn)
	send(m, key("enter")) // the profile's method
	send(m, key("2"))     // client id
	for range 5 {
		send(m, key("enter"))
	}
	send(m, key("esc"))
	if got := m.authForm.Values()[0]; got != "cid2" {
		t.Fatalf("client id = %q", got)
	}
}

func TestWizardChangedSecretIsTheOneSent(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	m, seen, _ := existingWizard(t, c)
	openRow(t, m, rowSignIn)
	send(m, key("enter"))
	send(m, key("n"))
	send(m, key("enter"))
	if m.values.auth.Token != "n" || (*seen)[0].auth.Token != "n" {
		t.Fatalf("saved %q, probed %q", m.values.auth.Token, (*seen)[0].auth.Token)
	}
}

func TestWizardNewKeyFileDropsTheInlineKey(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["inline key"]))
	m, seen, _ := existingWizard(t, c)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	openRow(t, m, rowSignIn)
	send(m, key("enter"))
	if !strings.Contains(ansi.Strip(m.viewString()), "Key file") {
		t.Fatal("no key file field")
	}
	m.authForm.SetValues([]string{"cid", "https://issuer.example/token", "/new.pem", ""})
	for range 4 {
		send(m, key("enter"))
	}
	if m.values.auth.PrivateKey != "" || m.values.auth.KeyFile != "/new.pem" || (*seen)[0].auth.PrivateKey != "" {
		t.Fatalf("auth = %+v", m.values.auth)
	}
}

func TestWizardBlankSecretHintFits(t *testing.T) {
	for name, auth := range signIns() {
		if auth.Method == "" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(auth))
			m, _, _ := existingWizard(t, c)
			m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
			openRow(t, m, rowSignIn)
			send(m, key("enter"))
			want := map[string]string{"inline key": "blank keeps the stored key", "key file": ""}
			hint, ok := want[name]
			if !ok {
				hint = "blank keeps the stored one"
			}
			// Walk the fields until the secret one is on screen.
			for i := 0; i < 5; i++ {
				if strings.Contains(ansi.Strip(m.viewString()), hint) {
					return
				}
				send(m, key("tab"))
			}
			t.Fatalf("no %q:\n%s", hint, ansi.Strip(m.viewString()))
		})
	}
}

// What the server does not list must still be what Enter keeps.
func TestWizardKeepsAStoreAndModelTheServerDoesNotList(t *testing.T) {
	p := oldProfile(config.Auth{})
	p.StoreID, p.ModelID = "01GONE", "01OLDMODEL"
	m, _, fake := existingWizard(t, profileCLI(t, p))
	openRow(t, m, rowURL)
	enterToReview(t, m, fake)
	if m.values.storeID != "01GONE" || m.values.modelID != "01OLDMODEL" {
		t.Fatalf("values = %+v", m.values)
	}
}

func TestWizardKeepsNoStore(t *testing.T) {
	p := oldProfile(config.Auth{})
	p.StoreID, p.ModelID = "", ""
	m, _, fake := existingWizard(t, profileCLI(t, p))
	openRow(t, m, rowURL)
	enterToReview(t, m, fake)
	if m.values.storeID != "" {
		t.Fatalf("store = %q, want none", m.values.storeID)
	}
}

func TestWizardAnotherStoreDropsTheModel(t *testing.T) {
	m, _, fake := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	send(m, reply(t, openRow(t, m, rowStore)))
	send(m, key("up")) // alpha
	send(m, key("enter"))
	send(m, modelsMsg{attempt: m.attempt, models: fake.modelList})
	send(m, key("enter"))
	if m.values.storeID != "01S1" || m.values.modelID != "" {
		t.Fatalf("values = %+v", m.values)
	}
}

func TestProberSendsHeaders(t *testing.T) {
	configtest.Isolate(t)
	got := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Gateway-Key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stores":[],"continuation_token":""}`))
	}))
	defer srv.Close()
	pr := newClientProber(srv.URL, config.Auth{}, []string{keptHeader}, time.Second)
	if _, err := pr.stores(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got != "abc123" {
		t.Fatalf("header = %q", got)
	}
}

// A secret the environment supplies stays there: it is sent, not saved.
func TestWizardLeavesAnEnvironmentSecretInTheEnvironment(t *testing.T) {
	auth := signIns()["client credentials"]
	auth.ClientSecret = ""
	c := profileCLI(t, oldProfile(auth))
	t.Setenv("FGA_CLIENT_SECRET", "from-env")
	m, seen, fake := existingWizard(t, c)
	openRow(t, m, rowURL)
	enterToReview(t, m, fake)
	if m.values.auth.ClientSecret != "" || (*seen)[0].auth.ClientSecret != "from-env" {
		t.Fatalf("saved %q, probed %q", m.values.auth.ClientSecret, (*seen)[0].auth.ClientSecret)
	}
}

// With the keyring out of reach the marker must not be sent as if it were the
// secret, and saving unchanged still keeps it.
func TestWizardUnreadableKeyringSaysSo(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	keyring.MockInitWithError(io.ErrClosedPipe)
	m, seen, _ := existingWizard(t, c)
	openRow(t, m, rowSignIn)
	send(m, key("enter"))
	_, cmd := m.Update(key("enter"))
	send(m, reply(t, cmd))
	if len(*seen) != 0 || m.connErr == nil || !strings.Contains(m.connErr.Error(), "keyring") {
		t.Fatalf("probed %+v, err %v", *seen, m.connErr)
	}
	if m.values.auth.Token != saved(t).Auth.Token {
		t.Fatalf("token = %q", m.values.auth.Token)
	}
}

// Unlocking the keyring while the wizard is open is enough for Retry.
func TestWizardRetryReadsTheKeyringAgain(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	keyring.MockInitWithError(io.ErrClosedPipe)
	t.Cleanup(keyring.MockInit)
	m, seen, _ := existingWizard(t, c)
	openRow(t, m, rowSignIn)
	send(m, key("enter"))
	_, cmd := m.Update(key("enter"))
	send(m, reply(t, cmd))
	if len(*seen) != 0 || m.connErr == nil {
		t.Fatalf("probed %+v, err %v", *seen, m.connErr)
	}

	keyring.MockInit()
	other, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := other.Get("prod")
	marker := p.Auth.Token
	p.Auth.Token = "readable"
	other.Set("prod", p)
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	_, cmd = m.Update(key("r"))
	send(m, reply(t, cmd))
	if len(*seen) != 1 || (*seen)[0].auth.Token != "readable" || m.connErr != nil {
		t.Fatalf("probed %+v, err %v", *seen, m.connErr)
	}
	if m.values.auth.Token != marker {
		t.Fatalf("the secret would be saved: %q", m.values.auth.Token)
	}
}

// toStoreList walks a new profile, without sign-in, to the store list.
func toStoreList(t *testing.T, fake *fakeProber, w, h int) *wizardModel {
	t.Helper()
	m := newTestWizard(fake)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	send(m, key("enter"))
	send(m, key("enter"))
	m.authPick.SetCursor(3) // None
	_, cmd := m.Update(key("enter"))
	send(m, reply(t, cmd))
	send(m, key("enter"))
	if m.step != stepStore || m.storeManual {
		t.Fatalf("step = %d", m.step)
	}
	return m
}

func typeText(m *wizardModel, s string) {
	for _, r := range s {
		send(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// hundredStores is a full probe: alpha-* and "Jack K" among many others.
func hundredStores() *fakeProber {
	fake := &fakeProber{modelList: []openfga.AuthorizationModel{{ID: "01MAAA"}, {ID: "01MBBB"}, {ID: "01MBCC"}}}
	for i := range 97 {
		fake.storeList = append(fake.storeList, openfga.Store{ID: fmt.Sprintf("01S%03d", i), Name: fmt.Sprintf("team-%d", i)})
	}
	fake.storeList = append(fake.storeList,
		openfga.Store{ID: "01XA", Name: "Alpha-one"},
		openfga.Store{ID: "01XB", Name: "alpha-two"},
		openfga.Store{ID: "01XC", Name: "Jack K"},
	)
	return fake
}

func TestWizardFilter(t *testing.T) {
	const manual, skip = "Enter a store ID manually", "Skip — no store yet"
	view := func(m *wizardModel) string { return ansi.Strip(m.viewString()) }
	wantView := func(t *testing.T, m *wizardModel, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(view(m), w) {
				t.Fatalf("no %q:\n%s", w, view(m))
			}
		}
	}

	t.Run("matches name or ID, any case", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		wantView(t, m, "100 stores available", "/ filter")
		send(m, key("/"))
		typeText(m, "ALPHA")
		wantView(t, m, "2 of 100 stores", "Alpha-one", "alpha-two", manual, skip)
		if m.storePick.Len() != 4 || m.storePick.Selected().Value != "01XA" {
			t.Fatalf("len=%d selected=%+v", m.storePick.Len(), m.storePick.Selected())
		}
		send(m, key("down"))
		send(m, key("enter"))
		if m.step != stepModel || m.values.storeID != "01XB" {
			t.Fatalf("step=%d store=%q", m.step, m.values.storeID)
		}
	})

	t.Run("letters and space are text", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("/"))
		typeText(m, "jack k")
		if m.query != "jack k" || m.storePick.Selected().Value != "01XC" {
			t.Fatalf("query=%q selected=%+v", m.query, m.storePick.Selected())
		}
		send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		if m.query != "jack " || m.step != stepStore {
			t.Fatalf("query=%q step=%d", m.query, m.step)
		}
	})

	t.Run("cursor keeps its item while it matches", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("/"))
		typeText(m, "alpha")
		send(m, key("down")) // alpha-two
		typeText(m, "-")
		if m.storePick.Selected().Value != "01XB" {
			t.Fatalf("selected=%+v", m.storePick.Selected())
		}
		send(m, key("esc"))
		if m.query != "" || m.step != stepStore || m.storePick.Len() != 102 || m.storePick.Selected().Value != "01XB" {
			t.Fatalf("query=%q step=%d selected=%+v", m.query, m.step, m.storePick.Selected())
		}
		send(m, key("esc"))
		if m.step != stepProbe {
			t.Fatalf("second esc: step = %d", m.step)
		}
	})

	t.Run("no match saves nothing on one Enter", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("/"))
		typeText(m, "zzz")
		wantView(t, m, "no match", "0 of 100 stores", manual, skip)
		if m.storePick.Selected().Value != valManual {
			t.Fatalf("selected=%+v", m.storePick.Selected())
		}
		send(m, key("enter"))
		if m.step != stepStore || m.storeManual || m.done {
			t.Fatalf("step=%d manual=%v", m.step, m.storeManual)
		}
		wantView(t, m, "no match", "esc clear", "/ filter")
		send(m, key("j")) // typing is over, so this moves
		if m.query != "zzz" || m.storePick.Selected().Value != valNone {
			t.Fatalf("query=%q selected=%+v", m.query, m.storePick.Selected())
		}
		send(m, key("k"))
		send(m, key("enter"))
		if !m.storeManual {
			t.Fatal("second Enter did not run the action row")
		}
		// The list is whole again on the way back.
		send(m, key("esc"))
		if m.storeManual || m.query != "" || m.storePick.Len() != 102 {
			t.Fatalf("manual=%v query=%q len=%d", m.storeManual, m.query, m.storePick.Len())
		}
	})

	t.Run("pasted ID", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("/"))
		send(m, tea.PasteMsg{Content: "01S042\n"})
		wantView(t, m, "1 of 100 stores", "team-42")
		send(m, key("enter"))
		if m.values.storeID != "01S042" {
			t.Fatalf("store = %q", m.values.storeID)
		}
	})

	t.Run("pasted lines", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("/"))
		send(m, tea.PasteMsg{Content: "team\r\n\t42\n"})
		if m.query != "team 42" {
			t.Fatalf("query = %q", m.query)
		}
	})

	t.Run("a list cut at its cap says so", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 44, 16)
		m.capped = true
		send(m, key("/"))
		typeText(m, "alpha")
		wantView(t, m, "/ alpha_", "2 of first 100")
	})

	t.Run("models", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		_, cmd := m.Update(key("enter"))
		send(m, reply(t, cmd))
		wantView(t, m, "/ filter", "Pick an authorization model")
		send(m, key("/"))
		typeText(m, "mb")
		wantView(t, m, "2 of 3 models", "01MBBB", "01MBCC", "Always use the latest model", "Enter a model ID manually")
		if strings.Contains(view(m), "01MAAA") || m.modelPick.Selected().Value != "01MBBB" {
			t.Fatalf("selected=%+v:\n%s", m.modelPick.Selected(), view(m))
		}
		send(m, key("enter"))
		if m.step != stepReview || m.values.modelID != "01MBBB" {
			t.Fatalf("step=%d model=%q", m.step, m.values.modelID)
		}
	})

	t.Run("the card keeps its height", func(t *testing.T) {
		for _, sz := range [][2]int{{44, 16}, {60, 20}, {90, 30}, {90, 60}} {
			for _, list := range []string{"stores", "few stores", "models"} {
				fake := hundredStores()
				if list == "few stores" {
					fake.storeList = fake.storeList[:3]
				}
				m := toStoreList(t, fake, sz[0], sz[1])
				if list == "models" {
					_, cmd := m.Update(key("enter"))
					send(m, reply(t, cmd))
				}
				// The top and bottom of the card, and the footer.
				frame := func() (top, bottom int) {
					lines := strings.Split(view(m), "\n")
					if len(lines) != sz[1] {
						t.Fatalf("%s %v: %d rows:\n%s", list, sz, len(lines), view(m))
					}
					for i, l := range lines {
						if ansi.StringWidth(l) > sz[0] {
							t.Fatalf("%s %v: wide row %q", list, sz, l)
						}
						if strings.Contains(l, "╭") {
							top = i
						}
						if strings.Contains(l, "╰") {
							bottom = i
						}
					}
					return top, bottom
				}
				top, bottom := frame()
				send(m, key("/"))
				for _, r := range "team-9zzzzzzzzzzzzzzzzzzzzzzzz" {
					typeText(m, string(r))
					if a, b := frame(); a != top || b != bottom {
						t.Fatalf("%s %v %q: card %d..%d, want %d..%d\n%s", list, sz, m.query, a, b, top, bottom, view(m))
					}
				}
				wantView(t, m, "zzz", "of ", "esc clear")
			}
		}
	})

	t.Run("unlisted store and names from the server", func(t *testing.T) {
		p := oldProfile(config.Auth{})
		p.StoreID = "01GONE"
		m, _, fake := existingWizard(t, profileCLI(t, p))
		fake.storeList = []openfga.Store{{ID: "01S1", Name: "evil\x1b]0;owned\x07name"}}
		m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
		send(m, reply(t, openRow(t, m, rowStore)))
		if raw := m.viewString(); strings.Contains(raw, "\x1b]0;") {
			t.Fatalf("escape drawn: %q", raw)
		}
		send(m, key("/"))
		typeText(m, "gone")
		wantView(t, m, "Unlisted store", "01GONE", "1 of 2 stores")
		// On a trip esc clears the filter first, then goes back to Review.
		send(m, key("esc"))
		if m.step != stepStore || m.query != "" {
			t.Fatalf("step=%d query=%q", m.step, m.query)
		}
		send(m, key("esc"))
		if m.step != stepReview {
			t.Fatalf("step = %d", m.step)
		}
	})

	t.Run("no filter without a list", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("up"))
		send(m, key("up"))
		send(m, key("enter")) // manual entry
		send(m, key("/"))
		if m.typing || m.storeForm.Values()[0] != "/" || strings.Contains(view(m), "/ filter") {
			t.Fatalf("typing=%v value=%q:\n%s", m.typing, m.storeForm.Values(), view(m))
		}
	})
}

func TestWizardFilterIsGoneAfterBack(t *testing.T) {
	m := toStoreList(t, hundredStores(), 90, 40)
	send(m, key("/"))
	typeText(m, "alpha")
	_, cmd := m.Update(key("enter"))
	send(m, reply(t, cmd))
	send(m, key("/"))
	typeText(m, "mbc")
	send(m, key("enter")) // pick -> review
	send(m, key("esc"))   // -> the model step again
	send(m, modelsMsg{attempt: m.attempt, models: hundredStores().modelList})
	if m.typing || m.query != "" || m.modelPick.Len() != 5 {
		t.Fatalf("models: typing=%v query=%q len=%d", m.typing, m.query, m.modelPick.Len())
	}
	send(m, key("esc"))
	if m.step != stepStore || m.typing || m.query != "" || m.storePick.Len() != 102 {
		t.Fatalf("stores: step=%d query=%q len=%d", m.step, m.query, m.storePick.Len())
	}
}

// A mistyped letter must not move the choice: the next Enter would act on
// whatever row the cursor was left on.
func TestWizardFilterKeepsTheChosenItem(t *testing.T) {
	selected := func(t *testing.T, m *wizardModel, want string) {
		t.Helper()
		if got := m.list().Selected().Value; got != want {
			t.Fatalf("cursor on %q, want %q (query %q)", got, want, m.query)
		}
	}
	// toAlphaTwo leaves the cursor on the last store of the whole list.
	toAlphaTwo := func(t *testing.T) *wizardModel {
		t.Helper()
		m := toStoreList(t, hundredStores(), 90, 40)
		m.storePick.SetCursor(98)
		selected(t, m, "01XB")
		send(m, key("/"))
		typeText(m, "q")
		selected(t, m, valManual)
		return m
	}

	t.Run("esc", func(t *testing.T) {
		m := toAlphaTwo(t)
		send(m, key("esc"))
		selected(t, m, "01XB")
	})
	t.Run("erased", func(t *testing.T) {
		m := toAlphaTwo(t)
		typeText(m, "q")
		send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		selected(t, m, "01XB")
	})
	t.Run("changed", func(t *testing.T) {
		m := toAlphaTwo(t)
		send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		typeText(m, "alpha")
		selected(t, m, "01XB")
	})
	t.Run("an action row moved to by hand stays", func(t *testing.T) {
		m := toAlphaTwo(t)
		send(m, key("down"))
		selected(t, m, valNone)
		send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		selected(t, m, valNone)
		typeText(m, "alpha")
		selected(t, m, valNone)
		send(m, key("esc"))
		selected(t, m, valNone)
	})
	t.Run("an action row held before", func(t *testing.T) {
		m := toStoreList(t, hundredStores(), 90, 40)
		send(m, key("up")) // the last row: skip
		send(m, key("/"))
		typeText(m, "q")
		send(m, key("esc"))
		selected(t, m, valNone)
	})
}

func TestWizardReviewSanitizesTheStoreName(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.stores = []openfga.Store{{ID: "01S1", Name: "ev\x1b]0;owned\x07il\u202e"}}
	m.values.storeID = "01S1"
	if got := m.storeLabel(); got != "evil<U+202E> · 01S1" {
		t.Fatalf("label = %q", got)
	}
}

// Each step is a card like the dialogs': its border unbroken at every size, the
// title followed by slashes, and the buttons at the right with room beneath.
func TestTheWizardIsACard(t *testing.T) {
	for _, size := range [][2]int{{44, 16}, {60, 20}, {90, 30}, {150, 42}} {
		m := newTestWizard(&fakeProber{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		rows := strings.Split(ansi.Strip(m.viewString()), "\n")
		top := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "╭") })
		foot := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "╰") })
		require.Truef(t, top >= 0 && foot > top, "%v: no card", size)
		left := ansi.StringWidth(rows[top][:strings.Index(rows[top], "╭")])
		right := ansi.StringWidth(rows[top][:strings.Index(rows[top], "╮")])
		assert.Equalf(t, m.contentWidth()+3, right-left, "%v: width", size)
		buttons := -1
		for y := top + 1; y < foot; y++ {
			assert.Equalf(t, "│", ansi.Cut(rows[y], left, left+1), "%v: row %d", size, y)
			assert.Equalf(t, "│", ansi.Cut(rows[y], right, right+1), "%v: row %d", size, y)
			if strings.Contains(rows[y], "  Begin  ") {
				buttons = y
			}
		}
		assert.Containsf(t, strings.Join(rows[top:foot], "\n"), " ╱╱╱", "%v: title", size)
		require.Positivef(t, buttons, "%v: buttons", size)
		end := strings.TrimRight(ansi.Cut(rows[buttons], left+1, right), " ")
		assert.Truef(t, strings.HasSuffix(end, "Cancel"), "%v: %q", size, end)
		if size[1] >= 30 {
			assert.Emptyf(t, strings.Trim(ansi.Cut(rows[foot-1], left+1, right), " "), "%v: no room under the buttons", size)
		}
	}
}
