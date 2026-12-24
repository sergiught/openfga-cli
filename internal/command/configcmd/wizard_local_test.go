package configcmd

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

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
