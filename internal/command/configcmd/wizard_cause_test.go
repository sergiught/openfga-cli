package configcmd

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/config"
)

func answering(t *testing.T, code int, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// probed runs the real connection test and returns the wizard showing it.
func probed(t *testing.T, apiURL string, auth config.Auth) *wizardModel {
	t.Helper()
	m := newTestWizard(&fakeProber{})
	m.newProber, m.timeout = newClientProber, time.Second
	m.values.apiURL, m.values.auth = apiURL, auth
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(reply(t, m.enter(stepProbe)))
	return m
}

func flat(m *wizardModel) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(drawn(m), "│", "")), " ")
}

func TestWizardNamesWhyTheConnectionTestFailed(t *testing.T) {
	t.Parallel()
	// Not the port of a closed server: a test running beside this one can get it.
	const closed = "http://127.0.0.1:1"
	ok := answering(t, 200, `{"stores":[]}`)
	oauth := func(tokenURL string) config.Auth {
		return config.Auth{Method: config.AuthClientCredentials, ClientID: "cid", ClientSecret: "s", TokenURL: tokenURL}
	}
	for name, tc := range map[string]struct {
		url   string
		auth  config.Auth
		wants []string
	}{
		"refused":                {closed, config.Auth{}, []string{"✗ Connection refused", "Nothing accepted the connection"}},
		"token endpoint refused": {ok, oauth(closed + "/token"), []string{"✗ Connection refused", "at the token endpoint"}},
		"sign-in": {answering(t, 401, `{"code":"unauthenticated","message":"bad token"}`),
			config.Auth{Method: config.AuthAPIToken, Token: "x"},
			[]string{"✗ Sign-in refused", "The server did not accept your credentials."}},
		"no sign-in": {answering(t, 401, `{}`), config.Auth{}, []string{"✗ Sign-in needed", "The server asks you to sign in."}},
		"token rejected": {ok, oauth(answering(t, 401, `{"error":"invalid_client"}`) + "/token"),
			[]string{"✗ Sign-in refused", "The token endpoint did not accept your credentials."}},
		"no sign-in, forbidden": {answering(t, 403, `{}`), config.Auth{}, []string{"✗ Sign-in needed", "The server asks you to sign in."}},
		"client refused": {ok, oauth(answering(t, 400, `{"error":"invalid_client"}`) + "/token"),
			[]string{"✗ Sign-in refused", "The token endpoint did not accept your credentials."}},
		"wrong token URL": {ok, oauth(answering(t, 404, "404 page not found") + "/token"),
			[]string{"✗ Sign-in failed", "The token endpoint answered 404 Not Found, so check the token URL."}},
		"token endpoint fault": {ok, oauth(answering(t, 500, "boom") + "/token"),
			[]string{"✗ Sign-in failed", "The token endpoint answered with an error: 500 Internal Server Error."}},
		"not found":  {answering(t, 404, "404 page not found"), config.Auth{}, []string{"✗ Not an OpenFGA API"}},
		"a web page": {answering(t, 200, "<!doctype html>"), config.Auth{}, []string{"✗ Not an OpenFGA API"}},
		"other JSON": {answering(t, 200, `{"status":"ok"}`), config.Auth{},
			[]string{"✗ Not an OpenFGA API", "Something answered, but not as an OpenFGA server does."}},
		"key file": {ok, config.Auth{
			Method: config.AuthPrivateKeyJWT, ClientID: "cid", TokenURL: ok + "/token",
			KeyFile: filepath.Join(t.TempDir(), "absent.pem"),
		}, []string{"✗ Can't read the key file"}},
		"server fault": {answering(t, 500, `{"code":"internal","message":"boom"}`), config.Auth{}, []string{"✗ Couldn't connect", "500 boom"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // most of it is the wait before a request is sent again
			m := probed(t, tc.url, tc.auth)
			view := flat(m)
			for _, want := range append(tc.wants, "Retry", "↵ retry", "finish setup") {
				if !strings.Contains(view, want) {
					t.Errorf("no %q:\n%s", want, drawn(m))
				}
			}
		})
	}
}

func TestWizardNamesAnAddressThatDoesNotResolve(t *testing.T) {
	for cause, err := range map[string]error{
		"✗ Unknown address":   &net.DNSError{Err: "no such host", Name: "fga.invalid", IsNotFound: true},
		"✗ No answer in time": &net.DNSError{Err: "i/o timeout", Name: "fga.invalid", IsTimeout: true},
	} {
		m := newTestWizard(&fakeProber{storesErr: &url.Error{Op: "Get", URL: "http://fga.invalid/stores", Err: err}})
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.Update(reply(t, m.enter(stepProbe)))
		if !strings.Contains(flat(m), cause) {
			t.Errorf("no %q:\n%s", cause, drawn(m))
		}
	}
}

func TestWizardRetriesTheConnectionTest(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"r", "button"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			m := probed(t, "http://127.0.0.1:1", config.Auth{})
			var cmd tea.Cmd
			if how == "r" {
				_, cmd = m.Update(key("r"))
			} else {
				cmd = press(t, m, "key:r")
			}
			if m.probed || !strings.Contains(drawn(m), "Connecting to") {
				t.Fatalf("did not test again:\n%s", drawn(m))
			}
			m.Update(reply(t, cmd))
			if !strings.Contains(drawn(m), "Connection refused") {
				t.Fatalf("not refused again:\n%s", drawn(m))
			}
		})
	}
}

// The cause and the way on stay on the smallest card.
func TestWizardFailedTestFitsTheSmallestTerminal(t *testing.T) {
	t.Parallel()
	m := probed(t, "http://127.0.0.1:1", config.Auth{})
	m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
	view := drawn(m)
	if n := len(strings.Split(view, "\n")); n != 16 {
		t.Fatalf("%d rows:\n%s", n, view)
	}
	for _, want := range []string{"Connection refused", "finish setup", "Retry", "Next"} {
		if !strings.Contains(flat(m), want) {
			t.Errorf("no %q:\n%s", want, view)
		}
	}
}

// The cause's sentence and ErrNotOpenFGA say the same thing.
func TestNotAnOpenFGAServerIsSaidOnce(t *testing.T) {
	m := probed(t, answering(t, 200, `{"status":"ok"}`), config.Auth{})
	if view := flat(m); strings.Contains(view, "not like an OpenFGA server") {
		t.Errorf("said twice:\n%s", view)
	}
}
