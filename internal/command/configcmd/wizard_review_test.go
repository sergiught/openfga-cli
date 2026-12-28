package configcmd

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// openRow moves the Review cursor to row and presses Enter.
func openRow(t *testing.T, m *wizardModel, row int) tea.Cmd {
	t.Helper()
	if m.step != stepReview {
		t.Fatalf("not on review, step %d", m.step)
	}
	for range rowCount {
		if m.row == row {
			_, cmd := m.Update(key("enter"))
			return cmd
		}
		send(m, key("down"))
	}
	t.Fatalf("no row %d", row)
	return nil
}

func TestWizardExistingProfileOpensOnReview(t *testing.T) {
	for name, auth := range signIns() {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(auth))
			before := saved(t)
			m, seen, _ := existingWizard(t, c)
			m.seed.overwrite = true // as init sets it without --force
			m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
			if m.step != stepReview || m.row != rowSave || m.Init() != nil {
				t.Fatalf("step=%d row=%d", m.step, m.row)
			}
			view := ansi.Strip(m.viewString())
			for _, want := range []string{"❯ Save", "This updates the existing", "2 kept", "01S2", "01M2", "esc cancel", "↵ save"} {
				if !strings.Contains(view, want) {
					t.Errorf("no %q:\n%s", want, view)
				}
			}
			for _, secret := range []string{"old-token", "old-secret", "old-pem"} {
				if strings.Contains(view, secret) {
					t.Errorf("secret drawn:\n%s", view)
				}
			}
			send(m, key("enter"))
			if !m.done || len(*seen) != 0 {
				t.Fatalf("done=%v probes=%+v", m.done, *seen)
			}
			saveKeeps(t, c, m.values, before, auth)

			// And again after a trip through the Store row.
			m, _, fake := existingWizard(t, c)
			send(m, reply(t, openRow(t, m, rowStore)))
			enterToReview(t, m, fake)
			saveKeeps(t, c, m.values, before, auth)
		})
	}
}

// saveKeeps saves v and checks that the profile is as it was and that its
// secrets can still be read: the file holds only markers, so it would not show a
// deleted keyring entry.
func saveKeeps(t *testing.T, c *cli.CLI, v wizardValues, before config.Profile, auth config.Auth) {
	t.Helper()
	if err := saveInit(&cobra.Command{}, c, "prod", v); err != nil {
		t.Fatal(err)
	}
	if after := saved(t); !reflect.DeepEqual(after, before) {
		t.Fatalf("saved %+v, want %+v", after, before)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Resolve(config.Overrides{Profile: "prod"})
	got := r.Auth
	if err != nil || got.Token != auth.Token || got.ClientSecret != auth.ClientSecret || got.PrivateKey != auth.PrivateKey {
		t.Fatalf("resolved %+v, err %v", got, err)
	}
}

func TestWizardExistingReviewEscCancels(t *testing.T) {
	m, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	send(m, key("esc"))
	if !m.cancelled || m.done {
		t.Fatalf("cancelled=%v done=%v", m.cancelled, m.done)
	}
}

func TestWizardReviewRowsOpenTheirStep(t *testing.T) {
	for name, tc := range map[string]struct {
		row   int
		step  step
		check func(m *wizardModel) bool
	}{
		"API URL": {rowURL, stepConnection, func(m *wizardModel) bool { return m.connForm.Values()[0] == serverA }},
		"Sign-in": {rowSignIn, stepAuthMethod, func(m *wizardModel) bool {
			return m.authPick.Selected().Value == config.AuthClientCredentials
		}},
		"Store": {rowStore, stepStore, func(m *wizardModel) bool { return m.storePick.Selected().Value == "01S2" }},
		"Model": {rowModel, stepModel, func(m *wizardModel) bool { return m.modelPick.Selected().Value == "01M2" }},
	} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(signIns()["client credentials"]))
			before := saved(t)
			m, _, fake := existingWizard(t, c)
			open := func() {
				cmd := openRow(t, m, tc.row)
				if tc.row == rowStore || tc.row == rowModel {
					_, next := m.Update(reply(t, cmd))
					if tc.row == rowModel {
						send(m, reply(t, next))
					}
				}
				if m.step != tc.step || !tc.check(m) {
					t.Fatalf("step=%d:\n%s", m.step, m.viewString())
				}
			}
			values := m.values

			open()
			send(m, key("esc"))
			if m.step != stepReview || m.row != tc.row || !reflect.DeepEqual(m.values, values) {
				t.Fatalf("esc: step=%d row=%d values=%+v", m.step, m.row, m.values)
			}

			open()
			enterToReview(t, m, fake)
			if m.row != rowSave || !reflect.DeepEqual(m.values.auth, before.Auth) || m.values.storeID != "01S2" || m.values.modelID != "01M2" {
				t.Fatalf("forward: row=%d values=%+v", m.row, m.values)
			}
		})
	}
}

// Esc on a later step goes one step back; on the first one it undoes the trip.
func TestWizardReviewEscUndoesTheWholeTrip(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	m, _, fake := existingWizard(t, c)
	values := m.values
	openRow(t, m, rowURL)
	m.connForm.SetValues([]string{serverB})
	send(m, key("enter"))
	send(m, key("enter")) // API token
	send(m, key("t"))
	_, cmd := m.Update(key("enter"))
	send(m, reply(t, cmd))
	send(m, key("enter")) // -> store
	send(m, key("esc"))
	if m.step != stepProbe {
		t.Fatalf("step = %d, want the probe", m.step)
	}
	escTo(t, m, stepConnection)
	send(m, key("esc"))
	if m.step != stepReview || !reflect.DeepEqual(m.values, values) || m.stores != nil {
		t.Fatalf("step=%d values=%+v stores=%v", m.step, m.values, m.stores)
	}
	openRow(t, m, rowURL)
	if got := m.connForm.Values()[0]; got != serverA {
		t.Fatalf("url = %q", got)
	}
	enterToReview(t, m, fake)
	if !reflect.DeepEqual(m.values, values) {
		t.Fatalf("values = %+v", m.values)
	}
}

func TestWizardReviewNewServerKeepsNothing(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["client credentials"]))
	m, seen, _ := existingWizard(t, c)
	openRow(t, m, rowURL)
	m.connForm.SetValues([]string{serverB})
	send(m, key("enter"))
	m.authPick.SetCursor(3) // None
	_, cmd := m.Update(key("enter"))
	send(m, reply(t, cmd))
	send(m, key("enter")) // -> store picker
	send(m, key("up"))    // the last row: skip
	send(m, key("enter"))
	if m.step != stepReview {
		t.Fatalf("step = %d", m.step)
	}
	for _, p := range *seen {
		if !reflect.DeepEqual(p, probeSeen{url: serverB}) {
			t.Fatalf("probed %+v", p)
		}
	}
	send(m, key("enter"))
	if err := saveInit(&cobra.Command{}, c, "prod", m.values); err != nil {
		t.Fatal(err)
	}
	if p := saved(t); !reflect.DeepEqual(p, config.Profile{APIURL: serverB}) {
		t.Fatalf("saved %+v", p)
	}
}

// A sign-in entered on one trip is today's: the next one starts from it.
func TestWizardReviewStartsFromTodaysSignIn(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["client credentials"]))
	m, seen, fake := existingWizard(t, c)
	m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
	openRow(t, m, rowSignIn)
	send(m, key("up")) // API token
	send(m, key("enter"))
	send(m, key("n"))
	send(m, key("enter"))
	enterToReview(t, m, fake)

	openRow(t, m, rowSignIn)
	if m.authPick.Selected().Value != config.AuthAPIToken {
		t.Fatalf("method = %q", m.authPick.Selected().Value)
	}
	send(m, key("enter"))
	if strings.Contains(strings.Join(m.authForm.Values(), ""), "n") {
		t.Fatalf("secret in a field: %q", m.authForm.Values())
	}
	if view := ansi.Strip(m.viewString()); !strings.Contains(view, "blank keeps the entered one") {
		t.Fatalf("no hint:\n%s", view)
	}
	send(m, key("enter"))
	if m.values.auth.Token != "n" || (*seen)[len(*seen)-1].auth.Token != "n" {
		t.Fatalf("auth = %+v", m.values.auth)
	}
}

func TestWizardReviewStoreRowProbesFirst(t *testing.T) {
	for name, tc := range map[string]struct {
		store string
		row   int
		err   error
		want  step
		// probes is every connection asked for on the way.
		probes int
	}{
		"store":             {"01S2", rowStore, nil, stepStore, 1},
		"model":             {"01S2", rowModel, nil, stepModel, 2},
		"model, no store":   {"", rowModel, nil, stepStore, 1},
		"store, no answer":  {"01S2", rowStore, errors.New("refused"), stepStore, 2},
		"model, no answer":  {"01S2", rowModel, errors.New("refused"), stepModel, 2},
		"nobody has a list": {"", rowStore, errors.New("refused"), stepStore, 2},
	} {
		t.Run(name, func(t *testing.T) {
			p := oldProfile(config.Auth{})
			if p.StoreID = tc.store; tc.store == "" {
				p.ModelID = ""
			}
			m, seen, fake := existingWizard(t, profileCLI(t, p))
			fake.storesErr = tc.err
			m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
			cmd := openRow(t, m, tc.row)
			if m.step != stepProbe {
				t.Fatalf("step = %d, want the probe", m.step)
			}
			msg := reply(t, cmd)
			send(m, msg)
			if tc.err != nil {
				if m.step != stepProbe || !strings.Contains(m.viewString(), "refused") {
					t.Fatalf("step=%d:\n%s", m.step, m.viewString())
				}
				send(m, key("esc"))
				if m.step != stepReview {
					t.Fatalf("esc: step = %d", m.step)
				}
				send(m, reply(t, openRow(t, m, tc.row)))
				goOn(m)
			}
			if m.step != tc.want {
				t.Fatalf("step = %d, want %d", m.step, tc.want)
			}
			if len(*seen) != tc.probes {
				t.Fatalf("probes = %d, want %d", len(*seen), tc.probes)
			}
			send(m, key("esc"))
			if m.step != stepReview {
				t.Fatalf("esc: step = %d", m.step)
			}
		})
	}
}

// A model row with no store goes through the store; back from the model step is
// one step, then Review.
func TestWizardReviewModelRowWithoutAStore(t *testing.T) {
	p := oldProfile(config.Auth{})
	p.StoreID, p.ModelID = "", ""
	m, _, _ := existingWizard(t, profileCLI(t, p))
	send(m, reply(t, openRow(t, m, rowModel)))
	send(m, key("up"))
	send(m, key("up"))
	send(m, key("up")) // beta
	send(m, key("enter"))
	if m.step != stepModel {
		t.Fatalf("step = %d", m.step)
	}
	send(m, key("esc"))
	if m.step != stepStore {
		t.Fatalf("step = %d", m.step)
	}
	send(m, key("esc"))
	if m.step != stepReview || m.values.storeID != "" {
		t.Fatalf("step=%d store=%q", m.step, m.values.storeID)
	}
}

// Skipping again a store the profile never had keeps the model it holds.
func TestWizardReviewKeepsAModelWithoutAStore(t *testing.T) {
	p := oldProfile(config.Auth{})
	p.StoreID = ""
	m, _, fake := existingWizard(t, profileCLI(t, p))
	openRow(t, m, rowSignIn)
	enterToReview(t, m, fake)
	if m.values.storeID != "" || m.values.modelID != "01M2" {
		t.Fatalf("values = %+v", m.values)
	}
}

func TestWizardNewProfileStillStartsAtWelcome(t *testing.T) {
	fake := &fakeProber{storeList: nil}
	m := newTestWizard(fake)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if m.step != stepWelcome {
		t.Fatalf("step = %d", m.step)
	}
	send(m, key("enter"))
	send(m, key("enter"))
	m.authPick.SetCursor(3) // None
	enterToReview(t, m, fake)
	if m.row != rowSave || !strings.Contains(ansi.Strip(m.viewString()), "esc back") {
		t.Fatalf("row=%d:\n%s", m.row, m.viewString())
	}
	send(m, key("esc"))
	if m.step != stepStore || m.cancelled {
		t.Fatalf("step = %d", m.step)
	}
}

// A new profile's review is the same list: a row and back again keeps what was
// typed.
func TestWizardNewProfileReviewRows(t *testing.T) {
	fake := &fakeProber{}
	m := newTestWizard(fake)
	send(m, key("enter"))
	send(m, key("enter"))
	send(m, key("enter")) // API token
	send(m, key("t"))
	send(m, key("enter"))
	enterToReview(t, m, fake)
	values := m.values

	openRow(t, m, rowSignIn)
	send(m, key("enter"))
	enterToReview(t, m, fake)
	if !reflect.DeepEqual(m.values, values) {
		t.Fatalf("values = %+v, want %+v", m.values, values)
	}
}

// On another server nothing carries over, the sign-in included, so Enter must
// not save before it has been looked at.
func TestWizardExistingProfileOnAnotherServerStartsOnSignIn(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	m := newWizard(t.Context(), 0, seedFor(c, "prod", serverB, "", ""))
	if m.step != stepReview || m.row != rowSignIn {
		t.Fatalf("step=%d row=%d", m.step, m.row)
	}
	send(m, key("enter"))
	if m.done || m.step != stepAuthMethod {
		t.Fatalf("done=%v step=%d", m.done, m.step)
	}
}

// An existing profile does not walk the phases, so dots would claim some done
// that never ran.
func TestWizardExistingProfileShowsThePhaseNameWithoutDots(t *testing.T) {
	for _, sz := range [][2]int{{44, 16}, {90, 30}} {
		m, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		check := func(phase string) {
			t.Helper()
			view := ansi.Strip(m.viewString())
			var footer string
			for _, l := range strings.Split(view, "\n") {
				if strings.Contains(l, "esc ") {
					footer = l
				}
			}
			if strings.ContainsAny(view, "●○") || strings.Contains(view, " of 6") ||
				// Narrow, the name gives way to the key hints, as dots do.
				(sz[0] > 44 && phase != "" && !strings.HasPrefix(strings.TrimSpace(footer), phase+" ")) {
				t.Errorf("%v: want %q without dots:\n%s", sz, phase, view)
			}
			if got := len(strings.Split(view, "\n")); got != sz[1] {
				t.Errorf("%v: %d rows", sz, got)
			}
		}
		check("") // Review's heading says it
		openRow(t, m, rowStore)
		check("Test")
	}
}

func TestWizardReviewFitsShortTerminals(t *testing.T) {
	for name, url := range map[string]string{"same server": serverA, "new server": serverB} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(signIns()["client credentials"]))
			m := newWizard(t.Context(), 0, seedFor(c, "prod", url, "", ""))
			m.seed.overwrite = true
			m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
			for range rowCount {
				view := ansi.Strip(m.viewString())
				lines := strings.Split(view, "\n")
				if len(lines) != 16 {
					t.Fatalf("%d rows:\n%s", len(lines), view)
				}
				for _, l := range lines {
					if ansi.StringWidth(l) > 44 {
						t.Fatalf("wide row %q", l)
					}
				}
				cursor := "❯ " // on the button
				if m.row != rowSave {
					cursor = "▎ " + []string{"API URL", "Sign-in", "Store", "Model"}[m.row]
				}
				for _, want := range []string{cursor, "⚠", "esc cancel"} {
					if !strings.Contains(view, want) {
						t.Fatalf("no %q:\n%s", want, view)
					}
				}
				send(m, key("down"))
			}
		})
	}
}

// commandsSignIn is what a command run on the saved prod profile signs in with.
func commandsSignIn(t *testing.T) config.Auth {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Resolve(config.Overrides{Profile: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	return r.Auth
}

// The test must sign in as the commands will: the environment's key file and
// its whole OAuth grant win over the profile's, and neither is saved.
func TestWizardProbesAsTheCommandsWould(t *testing.T) {
	grant := map[string]string{
		"FGA_CLIENT_ID": "env-id", "FGA_CLIENT_SECRET": "env-secret",
		"FGA_TOKEN_URL": "https://env.example/token",
	}
	for name, tc := range map[string]struct {
		auth string
		env  map[string]string
	}{
		"key file":                    {"key file", map[string]string{"FGA_KEY_FILE": "/env/key.pem"}},
		"grant":                       {"client credentials", grant},
		"grant with its own audience": {"client credentials", map[string]string{"FGA_CLIENT_ID": "env-id", "FGA_CLIENT_SECRET": "env-secret", "FGA_TOKEN_URL": "https://env.example/token", "FGA_API_AUDIENCE": "env-aud", "FGA_SCOPES": "env-scope"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(signIns()[tc.auth]))
			before := saved(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			m, seen, fake := existingWizard(t, c)
			openRow(t, m, rowURL)
			enterToReview(t, m, fake)
			want := commandsSignIn(t)
			if got := (*seen)[0].auth; !reflect.DeepEqual(got, want) {
				t.Errorf("probed with %+v, commands use %+v", got, want)
			}
			if !reflect.DeepEqual(m.values.auth, before.Auth) {
				t.Errorf("would save %+v, want %+v", m.values.auth, before.Auth)
			}
		})
	}
}

// Whatever part of a sign-in the environment brings, and whatever was typed, the
// test signs in as the commands will with the profile saved like that. Anything
// else could send the environment's secret to a token URL they never use.
func TestWizardProbesAnySignInAsTheCommandsWould(t *testing.T) {
	vars := [][2]string{
		{"FGA_CLIENT_ID", "env-id"},
		{"FGA_CLIENT_SECRET", "env-secret"},
		{"FGA_TOKEN_URL", "https://env.example/token"},
		{"FGA_API_AUDIENCE", "env-aud"},
		{"FGA_SCOPES", "env-scope"},
		{"FGA_KEY_FILE", "/env/key.pem"},
		{"OPENFGA_API_TOKEN", "env-token"},
	}
	typed := map[string]func(*config.Auth){
		"as stored":     func(*config.Auth) {},
		"new token URL": func(a *config.Auth) { a.TokenURL = "https://typed.example/token" },
		"new secrets": func(a *config.Auth) {
			switch a.Method {
			case config.AuthAPIToken:
				a.Token = "typed-token"
			case config.AuthClientCredentials:
				a.ClientID, a.ClientSecret = "typed-id", "typed-secret"
			case config.AuthPrivateKeyJWT:
				a.KeyFile, a.PrivateKey = "/typed/key.pem", ""
			}
		},
	}
	for method, auth := range signIns() {
		for change, apply := range typed {
			t.Run(method+", "+change, func(t *testing.T) {
				c := profileCLI(t, oldProfile(auth))
				for set := range 1 << len(vars) {
					var names []string
					for i, v := range vars {
						value := ""
						if set&(1<<i) != 0 {
							value = v[1]
							names = append(names, v[0])
						}
						t.Setenv(v[0], value)
					}
					m, seen, _ := existingWizard(t, c)
					m.values.auth = m.seed.auth
					apply(&m.values.auth)
					m.prober()

					cfg, err := config.Load()
					if err != nil {
						t.Fatal(err)
					}
					cfg.Profiles["prod"] = oldProfile(m.values.auth)
					want, err := cfg.Resolve(config.Overrides{Profile: "prod"})
					if err != nil {
						t.Fatal(err)
					}
					if got := (*seen)[0].auth; !reflect.DeepEqual(got, want.Auth) {
						t.Errorf("with %v:\nprobed with  %+v\ncommands use %+v", names, got, want.Auth)
					}
				}
			})
		}
	}
}

// A secret passed for this run stands in for the stored one, as it does for any
// command, even when the keyring is out of reach.
func TestWizardProbesWithTheSecretPassedForThisRun(t *testing.T) {
	for name, tc := range map[string]struct {
		pass func(*config.Overrides)
		got  func(config.Auth) string
	}{
		"api token":          {func(o *config.Overrides) { o.APIToken = "passed" }, func(a config.Auth) string { return a.Token }},
		"client credentials": {func(o *config.Overrides) { o.ClientSecret = "passed" }, func(a config.Auth) string { return a.ClientSecret }},
		"key file":           {func(o *config.Overrides) { o.PrivateKey = "passed" }, func(a config.Auth) string { return a.PrivateKey + a.KeyFile }},
		"inline key":         {func(o *config.Overrides) { o.PrivateKey = "passed" }, func(a config.Auth) string { return a.PrivateKey + a.KeyFile }},
	} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(signIns()[name]))
			keyring.MockInitWithError(io.ErrClosedPipe)
			for _, v := range []string{"OPENFGA_API_TOKEN", "FGA_CLIENT_SECRET", "FGA_KEY_FILE"} {
				t.Setenv(v, "from-env")
			}
			tc.pass(&c.Overrides)
			m, seen, _ := existingWizard(t, c)
			m.values.auth = m.seed.auth
			m.prober()
			if len(*seen) != 1 || tc.got((*seen)[0].auth) != "passed" {
				t.Fatalf("probed %+v", *seen)
			}
		})
	}
}

// A secret passed for another kind of sign-in must not stop the test of one that
// was typed.
func TestWizardProbesATypedTokenDespiteAnUnrelatedSecret(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	c.Overrides.ClientSecret = "passed"
	m, seen, _ := existingWizard(t, c)
	m.values.auth = config.Auth{Method: config.AuthAPIToken, Token: "typed"}
	m.prober()
	if len(*seen) != 1 || (*seen)[0].auth.Token != "typed" {
		t.Fatalf("probed %+v", *seen)
	}
}

// With None chosen, the environment's sign-in is the one that is tested, and the
// wizard says so. A refusal is then about those credentials.
func TestWizardSaysTheEnvironmentSignsInInsteadOfNone(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"token": {"OPENFGA_API_TOKEN": "t"},
		"grant": {"OPENFGA_CLIENT_ID": "i", "OPENFGA_CLIENT_SECRET": "s", "OPENFGA_TOKEN_URL": "https://idp.example/token"},
		"none":  {},
	} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(config.Auth{Method: config.AuthNone}))
			for k, v := range env {
				t.Setenv(k, v)
			}
			m, seen, _ := existingWizard(t, c)
			m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			openRow(t, m, rowSignIn)
			send(m, key("enter")) // None
			if m.step != stepProbe || len(*seen) == 0 {
				t.Fatalf("step = %d, probed %+v", m.step, *seen)
			}
			signsIn := cmp.Or((*seen)[0].auth.Method, config.AuthNone) != config.AuthNone
			send(m, storesMsg{attempt: m.attempt, err: &openfga.ErrorResponse{Response: &http.Response{StatusCode: 401}}})
			view := flat(m)
			if signsIn != (len(env) > 0) || strings.Contains(view, "commands use it instead of None.") != signsIn {
				t.Errorf("signs in %v:\n%s", signsIn, drawn(m))
			}
			if got := m.testResult(); got != map[bool]testResult{true: testRefused, false: testNoSignIn}[signsIn] {
				t.Errorf("result = %d:\n%s", got, drawn(m))
			}
			if m.values.auth.Method != "" && m.values.auth.Method != config.AuthNone {
				t.Errorf("would save %q", m.values.auth.Method)
			}
		})
	}
}

// The note about the environment's sign-in is about the last test alone: it goes
// when that test is undone, and when the next one cannot start.
func TestWizardForgetsTheEnvironmentSignInOfAnOldTest(t *testing.T) {
	probeNone := func(t *testing.T) *wizardModel {
		c := profileCLI(t, oldProfile(signIns()["api token"]))
		t.Setenv("OPENFGA_API_TOKEN", "t")
		m, _, _ := existingWizard(t, c)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		openRow(t, m, rowSignIn)
		m.values.auth = config.Auth{Method: config.AuthNone}
		m.enter(stepProbe)
		if !strings.Contains(flat(m), "instead of None.") {
			t.Fatalf("no note:\n%s", drawn(m))
		}
		return m
	}
	t.Run("undone", func(t *testing.T) {
		m := probeNone(t)
		m.warnings = []string{"a warning of that test"}
		m.undoTrip()
		if view := flat(m); m.step != stepReview || strings.Contains(view, "instead of None.") ||
			strings.Contains(view, "of that test") {
			t.Errorf("step %d:\n%s", m.step, drawn(m))
		}
	})
	t.Run("not started", func(t *testing.T) {
		m := probeNone(t)
		locked := errors.New("the keyring is locked")
		m.values.auth, m.seed.liveErr = m.seed.auth, locked
		m.seed.resolve = func() (config.Auth, config.Overrides, error) { return config.Auth{}, config.Overrides{}, locked }
		m.enter(stepProbe)
		if pr, ok := m.prober().(failedProber); !ok || !errors.Is(pr.err, locked) {
			t.Fatalf("prober = %#v", pr)
		}
		if strings.Contains(flat(m), "instead of None.") {
			t.Errorf("the note stayed:\n%s", drawn(m))
		}
	})
}

// On a new server the environment's grant still replaces what is typed, as it
// will for every command, so its secret never goes to the typed token URL.
func TestWizardProbesANewSignInWithTheEnvironmentGrant(t *testing.T) {
	configtest.Isolate(t)
	t.Setenv("FGA_CLIENT_ID", "env-id")
	t.Setenv("FGA_CLIENT_SECRET", "env-secret")
	t.Setenv("FGA_TOKEN_URL", "https://env.example/token")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := newWizard(t.Context(), 0, seedFor(cli.New(log.New(io.Discard), cfg, "test"), "prod", "", "", ""))
	var got config.Auth
	m.newProber = func(_ string, auth config.Auth, _ []string, _ time.Duration) prober {
		got = auth
		return &fakeProber{}
	}
	m.values.auth = config.Auth{
		Method: config.AuthClientCredentials, ClientID: "typed-id", ClientSecret: "typed-secret",
		TokenURL: "https://typed.example/token", Audience: "typed-aud",
	}
	m.prober()
	want := config.Auth{
		Method: config.AuthClientCredentials, ClientID: "env-id", ClientSecret: "env-secret",
		TokenURL: "https://env.example/token", Audience: "typed-aud",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("probed with %+v", got)
	}
}

// The footer of the Review must say what saving on another server drops.
func TestWizardReviewWarnsBeforeOverwritingOnAnotherServer(t *testing.T) {
	c := profileCLI(t, oldProfile(signIns()["api token"]))
	m, _, _ := existingWizard(t, c)
	m.seed.overwrite = true // as init sets it for a profile on disk
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m.values.apiURL = serverB
	for m.row != rowSave {
		send(m, key("down"))
	}
	view := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(m.viewString()), "│", "")), " ")
	for _, want := range []string{`New API URL: nothing is carried over from the old "prod" profile.`, "↵ overwrite"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, view)
		}
	}
}

// An ID from the config file must not reach the terminal as it stands.
func TestWizardReviewCleansIDs(t *testing.T) {
	p := oldProfile(config.Auth{})
	p.StoreID, p.ModelID = "01S\x1b]0;x\a\u202eZ", "01M\x1b[2J\u202eZ"
	m, _, _ := existingWizard(t, profileCLI(t, p))
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	view := m.viewString()
	for _, bad := range []string{"\x1b]0;", "\x1b[2J", "\u202e"} {
		if strings.Contains(view, bad) {
			t.Errorf("%q drawn", bad)
		}
	}
	if m.values.storeID != p.StoreID || m.values.modelID != p.ModelID {
		t.Errorf("values changed: %+v", m.values)
	}
}

// The wizard shows a server's address and its errors, never a password in the
// address or control codes in an error.
func TestWizardDrawsNoPasswordOrControlCodes(t *testing.T) {
	const address = "http://ann:s3cret@fga.example:8080"
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m.values.apiURL = address
	m.step = stepProbe
	if got := ansi.Strip(m.viewString()); strings.Contains(got, "s3cret") || strings.Contains(got, "ann") || !strings.Contains(got, "xxxxx@fga.example") {
		t.Errorf("connecting:\n%s", got)
	}
	m.probed, m.connErr = true, errors.New("bad gateway\x1b[2J\x1b]0;owned\a\nsecond line\u202e")
	got := m.viewString()
	if strings.ContainsAny(got, "\a\u202e") || strings.Contains(got, "\x1b[2J") || strings.Contains(got, "owned") {
		t.Errorf("control codes drawn: %q", got)
	}
	if plain := ansi.Strip(got); !strings.Contains(plain, "bad gateway ") || !strings.Contains(plain, "second line<U+202E> ") {
		t.Errorf("the reason is not all there:\n%s", plain)
	}
	m.step = stepReview
	if got := ansi.Strip(m.viewString()); strings.Contains(got, "s3cret") || strings.Contains(got, "ann") || !strings.Contains(got, "xxxxx@fga.example") {
		t.Errorf("review:\n%s", got)
	}
}

// A reply's own error text starts with the address it came from, which can hold
// a password and pushes the reason out of a narrow card.
func TestWizardShowsOnlyTheReasonOfARefusal(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://ann:s3cret@fga.example/stores", nil)
	refusal := func(code int, message string) error {
		return &openfga.ErrorResponse{Response: &http.Response{StatusCode: code, Request: req}, Message: message}
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{refusal(http.StatusForbidden, "not allowed"), "403 not allowed"},
		{refusal(http.StatusBadGateway, ""), "502 Bad Gateway"},
	} {
		m := newTestWizard(&fakeProber{})
		m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
		m.step, m.probed, m.connErr = stepProbe, true, tc.err
		if got := ansi.Strip(m.viewString()); !strings.Contains(got, tc.want) || strings.Contains(got, "GET ") {
			t.Errorf("want only %q:\n%s", tc.want, got)
		}
		m.step, m.connErr, m.modelErr = stepModel, nil, tc.err
		m.buildModelPicker()
		if got := ansi.Strip(m.viewString()); !strings.Contains(got, "Couldn't list models: "+tc.want) {
			t.Errorf("want %q:\n%s", tc.want, got)
		}
	}
}

// Models that could not be listed are not "no models".
func TestWizardSaysWhyModelsAreMissing(t *testing.T) {
	for _, tc := range []struct {
		err          error
		want, wantNo string
	}{
		{nil, "This store has no models yet.", "Couldn't list"},
		{errors.New("not allowed to read models"), "Couldn't list models: not allowed to read models", "no models yet"},
	} {
		c := profileCLI(t, oldProfile(signIns()["none"]))
		m, _, _ := existingWizard(t, c)
		m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
		m.step = stepModel
		m.Update(modelsMsg{attempt: m.attempt, err: tc.err})
		got := ansi.Strip(m.viewString())
		if !strings.Contains(got, tc.want) || strings.Contains(got, tc.wantNo) {
			t.Errorf("err %v: want %q, not %q, in:\n%s", tc.err, tc.want, tc.wantNo, got)
		}
	}
}
