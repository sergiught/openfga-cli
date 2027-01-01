package configcmd

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// cursorOn is the sign-in the method list has its cursor on.
func cursorOn(t *testing.T, m *wizardModel, want string) {
	t.Helper()
	if m.step != stepAuthMethod {
		t.Fatalf("step = %d", m.step)
	}
	if got := m.authPick.Selected().Value; got != want {
		t.Fatalf("cursor on %q, want %q (URL %q)", got, want, m.values.apiURL)
	}
}

// enterURL replaces the URL on the server step and goes on.
func enterURL(m *wizardModel, url string) {
	m.connForm.SetValues([]string{url})
	send(m, key("enter"))
}

func TestWizardPreselectsNoneForALocalServer(t *testing.T) {
	const first, none = config.AuthAPIToken, config.AuthNone
	atServer := func(t *testing.T) *wizardModel {
		t.Helper()
		configtest.Isolate(t)
		m := newTestWizard(&fakeProber{})
		send(m, key("enter"))
		return m
	}

	t.Run("the default URL", func(t *testing.T) {
		m := atServer(t)
		send(m, key("enter"))
		cursorOn(t, m, none)
	})
	for url, want := range map[string]string{
		"http://localhost:8080":        none,
		"https://LocalHost":            none,
		"https://127.0.0.1":            none,
		"http://[::1]:8080":            none,
		"https://api.example.com":      first,
		"http://localhost.example.com": first,
	} {
		t.Run(url, func(t *testing.T) {
			m := atServer(t)
			enterURL(m, url)
			cursorOn(t, m, want)
		})
	}

	t.Run("a changed URL sets it again", func(t *testing.T) {
		m := atServer(t)
		for _, c := range []struct{ url, want string }{
			{"http://localhost:8080", none},
			{"https://api.example.com", first},
			{"http://localhost:8080", none},
		} {
			enterURL(m, c.url)
			cursorOn(t, m, c.want)
			send(m, key("esc"))
		}
	})

	t.Run("a choice by hand is kept", func(t *testing.T) {
		m := atServer(t)
		send(m, key("enter"))
		send(m, key("up")) // private-key JWT
		send(m, key("esc"))
		send(m, key("enter"))
		cursorOn(t, m, config.AuthPrivateKeyJWT)
		send(m, key("enter"))
		send(m, key("esc"))
		cursorOn(t, m, config.AuthPrivateKeyJWT)
	})

	t.Run("back from a failed test", func(t *testing.T) {
		m := atServer(t)
		send(m, key("enter"))
		send(m, key("enter")) // None
		send(m, storesMsg{attempt: m.attempt, err: errors.New("401")})
		send(m, key("esc"))
		cursorOn(t, m, none)
	})

	for name, env := range map[string]map[string]string{
		"a token in the environment": {"FGA_API_TOKEN": "t"},
		"client credentials in the environment": {
			"OPENFGA_CLIENT_ID": "i", "OPENFGA_CLIENT_SECRET": "s", "OPENFGA_TOKEN_URL": "https://idp.example/token",
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(config.Auth{})) // isolates, so set the environment after
			for k, v := range env {
				t.Setenv(k, v)
			}
			m := newWizard(t.Context(), 0, seedFor(c, "new", "", "", ""))
			send(m, key("enter"))
			send(m, key("enter"))
			cursorOn(t, m, first)
		})
	}

	t.Run("seeded new profile without one", func(t *testing.T) {
		configtest.Isolate(t)
		m := newWizard(t.Context(), 0, seedFor(profileCLI(t, oldProfile(config.Auth{})), "new", "", "", ""))
		send(m, key("enter"))
		send(m, key("enter"))
		cursorOn(t, m, none)
	})

	t.Run("an existing profile", func(t *testing.T) {
		configtest.Isolate(t)
		p := oldProfile(config.Auth{Method: config.AuthClientCredentials, ClientID: "id", TokenURL: "https://idp.example/oauth/token"})
		m, _, _ := existingWizard(t, profileCLI(t, p))
		m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
		openRow(t, m, rowSignIn)
		cursorOn(t, m, config.AuthClientCredentials)
		send(m, key("esc"))
		openRow(t, m, rowURL)
		enterURL(m, "http://localhost:9999")
		cursorOn(t, m, none)
	})
}

func TestWizardKeepsTheSignInChosenByHandAfterARow(t *testing.T) {
	configtest.Isolate(t)
	const local = "http://localhost:8080"
	fake := &fakeProber{
		storeList: []openfga.Store{{ID: "01S1", Name: "alpha"}},
		modelList: []openfga.AuthorizationModel{{ID: "01M1", SchemaVersion: "1.1"}},
	}
	// A new profile on a local server, signing in with a token picked by hand.
	toReview := func(t *testing.T) *wizardModel {
		t.Helper()
		m := newTestWizard(fake)
		send(m, key("enter"))
		send(m, key("enter"))
		send(m, key("down")) // from None round to API token
		cursorOn(t, m, config.AuthAPIToken)
		send(m, key("enter"))
		typeText(m, "tok")
		enterToReview(t, m, fake)
		return m
	}
	// keeps walks back from Review to the server step and on again.
	keeps := func(t *testing.T, m *wizardModel) {
		t.Helper()
		escTo(t, m, stepConnection)
		send(m, key("enter"))
		cursorOn(t, m, config.AuthAPIToken)
		if m.values.auth.Token != "tok" {
			t.Fatalf("token = %q", m.values.auth.Token)
		}
	}
	for name, row := range map[string]int{"URL": rowURL, "store": rowStore, "model": rowModel} {
		t.Run(name+" row abandoned", func(t *testing.T) {
			m := toReview(t)
			authForm := m.authForm
			openRow(t, m, row)
			send(m, key("esc"))
			if m.step != stepReview || m.authForm != authForm {
				t.Errorf("step = %d, sign-in form replaced: %v", m.step, m.authForm != authForm)
			}
			keeps(t, m)
		})
		t.Run(name+" row completed", func(t *testing.T) {
			m := toReview(t)
			openRow(t, m, row)
			enterToReview(t, m, fake)
			keeps(t, m)
		})
	}

	for url, want := range map[string]string{
		"http://localhost:9999":   config.AuthNone,
		"https://api.example.com": config.AuthAPIToken,
	} {
		t.Run("URL changed to "+url, func(t *testing.T) {
			m := toReview(t)
			if want == config.AuthAPIToken {
				m.authPick.SetCursor(3) // so that a fresh preselection shows
			}
			openRow(t, m, rowURL)
			enterURL(m, url)
			cursorOn(t, m, want)
			escTo(t, m, stepConnection)
			send(m, key("esc")) // abandon
			if m.step != stepReview || m.values.apiURL != local {
				t.Fatalf("step = %d, URL = %q", m.step, m.values.apiURL)
			}
		})
	}
}

func TestWizardPreselectionAndSignInsFromOutsideTheProfile(t *testing.T) {
	// cursorFor is where a new profile's cursor starts.
	cursorFor := func(t *testing.T, want string, set func(c *cli.CLI)) {
		t.Helper()
		c := profileCLI(t, oldProfile(config.Auth{})) // isolates, so set up after
		set(c)
		m := newWizard(t.Context(), 0, seedFor(c, "new", "", "", ""))
		send(m, key("enter"))
		send(m, key("enter"))
		cursorOn(t, m, want)
	}
	t.Run("a token passed for this run", func(t *testing.T) {
		cursorFor(t, config.AuthAPIToken, func(c *cli.CLI) { c.Overrides.APIToken = "t" })
	})
	t.Run("part of a client credentials grant", func(t *testing.T) {
		cursorFor(t, config.AuthNone, func(*cli.CLI) {
			t.Setenv("OPENFGA_CLIENT_ID", "i")
			t.Setenv("OPENFGA_CLIENT_SECRET", "s")
		})
	})
}

func TestWizardKeepsTheTypedSignInOnTheWayBack(t *testing.T) {
	configtest.Isolate(t)
	fake := &fakeProber{
		storeList: []openfga.Store{{ID: "01S1", Name: "alpha"}},
		modelList: []openfga.AuthorizationModel{{ID: "01M1", SchemaVersion: "1.1"}},
	}
	toReview := func(t *testing.T) *wizardModel {
		t.Helper()
		m := newTestWizard(fake)
		send(m, key("enter"))
		send(m, key("enter"))
		m.authPick.SetCursor(0) // API token
		send(m, key("enter"))
		typeText(m, "tok")
		enterToReview(t, m, fake)
		return m
	}
	// goesOn walks back to the sign-in details and submits them untouched.
	goesOn := func(t *testing.T, m *wizardModel, want string) {
		t.Helper()
		escTo(t, m, stepAuthDetails)
		send(m, key("enter"))
		if m.step != stepProbe || m.values.auth.Token != want {
			t.Fatalf("step = %d, token = %q, want %q\n%s", m.step, m.values.auth.Token, want, m.viewString())
		}
	}
	// signInRow takes the sign-in row's trip, typing over the token.
	signInRow := func(t *testing.T, m *wizardModel, typed string) {
		t.Helper()
		openRow(t, m, rowSignIn)
		send(m, key("enter"))
		typeText(m, typed)
		enterToReview(t, m, fake)
	}

	t.Run("straight back", func(t *testing.T) {
		goesOn(t, toReview(t), "tok")
	})
	for name, row := range map[string]int{"URL": rowURL, "store": rowStore, "model": rowModel, "sign-in": rowSignIn} {
		t.Run("after the "+name+" row", func(t *testing.T) {
			m := toReview(t)
			openRow(t, m, row)
			enterToReview(t, m, fake)
			goesOn(t, m, "tok")
		})
	}
	t.Run("after a new token on the sign-in row", func(t *testing.T) {
		m := toReview(t)
		signInRow(t, m, "new")
		openRow(t, m, rowStore)
		enterToReview(t, m, fake)
		goesOn(t, m, "new")
	})

	blank := func(t *testing.T, m *wizardModel) {
		t.Helper()
		if m.step != stepAuthDetails || strings.Join(m.authForm.Values(), "") != "" {
			t.Fatalf("step = %d, values = %q", m.step, m.authForm.Values())
		}
		send(m, key("enter"))
		if m.step != stepAuthDetails {
			t.Fatalf("a blank form went on to step %d", m.step)
		}
	}
	t.Run("another method", func(t *testing.T) {
		m := toReview(t)
		escTo(t, m, stepAuthMethod)
		m.authPick.SetCursor(2) // private-key JWT
		send(m, key("enter"))
		blank(t, m)
	})
	t.Run("another URL", func(t *testing.T) {
		m := toReview(t)
		openRow(t, m, rowSignIn) // leaves a form that may stay blank
		enterToReview(t, m, fake)
		escTo(t, m, stepConnection)
		enterURL(m, "http://localhost:9999")
		m.authPick.SetCursor(0)
		send(m, key("enter"))
		blank(t, m)
	})

	// None leaves nothing that a blank field could keep.
	t.Run("None on the way back", func(t *testing.T) {
		m := toReview(t)
		openRow(t, m, rowSignIn) // leaves a form that may stay blank
		enterToReview(t, m, fake)
		escTo(t, m, stepAuthMethod)
		m.authPick.SetCursor(3)
		send(m, key("enter"))
		if m.values.auth.Method != "" {
			t.Fatalf("method = %q", m.values.auth.Method)
		}
		escTo(t, m, stepAuthMethod)
		m.authPick.SetCursor(0)
		send(m, key("enter"))
		blank(t, m)
	})
	t.Run("None on the sign-in row", func(t *testing.T) {
		m := toReview(t)
		openRow(t, m, rowSignIn)
		send(m, key("enter"))
		escTo(t, m, stepAuthMethod)
		m.authPick.SetCursor(3)
		send(m, key("enter"))
		enterToReview(t, m, fake)
		if m.values.auth.Method != "" {
			t.Fatalf("method = %q", m.values.auth.Method)
		}
		escTo(t, m, stepAuthMethod)
		m.authPick.SetCursor(0)
		send(m, key("enter"))
		blank(t, m)
	})

	t.Run("an existing profile keeps a new token", func(t *testing.T) {
		p := oldProfile(config.Auth{Method: config.AuthAPIToken, Token: "stored"})
		m, _, existing := existingWizard(t, profileCLI(t, p))
		openRow(t, m, rowSignIn)
		send(m, key("enter"))
		typeText(m, "new")
		enterToReview(t, m, existing)
		openRow(t, m, rowStore)
		enterToReview(t, m, existing)
		signInRow(t, m, "")
		if m.values.auth.Token != "new" {
			t.Fatalf("token = %q", m.values.auth.Token)
		}
		send(m, key("esc")) // there is no way back from Review but the rows
		send(m, key("y"))   // the new token is not saved: that is asked first
		if !m.cancelled {
			t.Fatal("esc on Review did not cancel")
		}
	})
}
