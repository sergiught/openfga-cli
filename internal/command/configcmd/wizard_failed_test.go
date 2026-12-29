package configcmd

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// refusedDial is what the SDK returns when nothing listens at the address.
func refusedDial() error {
	return &url.Error{Op: "Get", URL: "http://localhost:8080/stores",
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
}

// unauthorized is the server turning the sign-in down.
func unauthorized() error {
	return &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusUnauthorized}}
}

// refusedSignIn is a tried sign-in that the server turned down.
func refusedSignIn(t *testing.T) *wizardModel {
	t.Helper()
	m := tested(t, unauthorized())
	m.values.auth.Method = config.AuthAPIToken
	return m
}

// goOn continues from the connection test. After a failure Next has to be
// given the focus first; tab does nothing after a test that passed.
func goOn(m *wizardModel) {
	send(m, tea.KeyPressMsg{Code: tea.KeyTab})
	send(m, key("enter"))
}

// tested is a tour stopped on the answer of its connection test.
func tested(t *testing.T, err error) *wizardModel {
	t.Helper()
	m := newTestWizard(&fakeProber{storesErr: err})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(reply(t, m.enter(stepProbe)))
	return m
}

func TestFailedTestSubtitleFollowsTheResult(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	cmd := m.enter(stepProbe)
	const running = "Checking we can reach the server."
	if !strings.Contains(drawn(m), running) {
		t.Fatalf("running:\n%s", drawn(m))
	}
	m.Update(reply(t, cmd))
	if view := drawn(m); !strings.Contains(view, "The server answered.") || strings.Contains(view, running) {
		t.Errorf("passed:\n%s", view)
	}
	if view := drawn(refusedSignIn(t)); !strings.Contains(view, "The sign-in was refused.") {
		t.Errorf("refused:\n%s", view)
	}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"nobody there":   {refusedDial(), "The server did not answer."},
		"no sign-in":     {unauthorized(), "The server asks you to sign in."},
		"something else": {io.ErrUnexpectedEOF, "The connection test failed."},
	} {
		view := drawn(tested(t, tc.err))
		if !strings.Contains(view, tc.want) || strings.Contains(view, running) {
			t.Errorf("%s: no %q\n%s", name, tc.want, view)
		}
		if strings.Contains(view, "was refused") || strings.Contains(view, "Sign-in refused") {
			t.Errorf("%s: nothing was refused\n%s", name, view)
		}
	}
}

func TestFailedTestRestsOnRetry(t *testing.T) {
	glyphsOff(t)
	m := tested(t, refusedDial())
	if !strings.Contains(drawn(m), "> Retry") {
		t.Fatalf("Retry has no focus:\n%s", drawn(m))
	}
	_, cmd := m.Update(key("enter"))
	if m.step != stepProbe || m.probed {
		t.Fatalf("enter did not test again:\n%s", drawn(m))
	}
	m.Update(reply(t, cmd))

	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if view := drawn(m); !strings.Contains(view, "> Next") || !strings.Contains(view, "enter continue") {
		t.Fatalf("tab did not reach Next:\n%s", view)
	}
	m.Update(key("enter"))
	if m.step != stepStore {
		t.Fatalf("step = %d\n%s", m.step, drawn(m))
	}

	m = tested(t, refusedDial())
	press(t, m, "do:next")
	if m.step != stepStore {
		t.Fatalf("a press on Next: step = %d\n%s", m.step, drawn(m))
	}

	// A test run again starts on Retry again.
	m = tested(t, refusedDial())
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	_, cmd = m.Update(key("r"))
	m.Update(reply(t, cmd))
	if !strings.Contains(drawn(m), "> Retry") {
		t.Errorf("after r:\n%s", drawn(m))
	}
}

func TestFailedTestMarksTheAddressInReview(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		marked bool
	}{
		"passed":       {nil, false},
		"nobody there": {refusedDial(), true},
		"refused":      {unauthorized(), false},
	} {
		for _, width := range []int{44, 100} {
			m := tested(t, tc.err)
			m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
			m.enter(stepReview)
			var row string
			for _, l := range strings.Split(drawn(m), "\n") {
				if strings.Contains(l, "API URL") {
					row = l
				}
			}
			if strings.Contains(row, "not reached") != tc.marked {
				t.Errorf("%s at %d: %q", name, width, row)
			}
		}
	}
}

func TestFailedTestClosingWords(t *testing.T) {
	for name, tc := range map[string]struct {
		err           error
		profile, want string
		method        string
	}{
		"nobody there": {refusedDial(), "default", "Saved profile default.\n" +
			"The server at http://localhost:8080 did not answer. Start it, then run ofga.\n" +
			"No server yet? Run ofga playground.\n", ""},
		"refused": {unauthorized(), "default",
			"Saved profile default.\nThe sign-in was refused. Run ofga init again.\n", config.AuthAPIToken},
		"refused, named": {unauthorized(), "prod",
			"Saved profile prod.\nThe sign-in was refused. Run ofga init prod again.\n", config.AuthAPIToken},
		"no sign-in": {unauthorized(), "default",
			"Saved profile default.\nThe server asks you to sign in. Run ofga init again.\n", config.AuthNone},
		"something else": {io.ErrUnexpectedEOF, "default",
			"Saved profile default.\nThe connection test failed. Run ofga init again.\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			c := cli.New(log.New(io.Discard), cfg, "test")
			was, wasTour := eligible, tour
			t.Cleanup(func() { eligible, tour = was, wasTour })
			eligible = func(*cobra.Command, *cli.CLI, bool) bool { return true }
			tour = func(_ *cobra.Command, _ *cli.CLI, s wizardSeed, save func(wizardValues) error) (*wizardModel, error) {
				m := newWizard(context.Background(), 0, s)
				m.probed, m.connErr, m.values.auth.Method = true, tc.err, tc.method
				return m, save(m.values)
			}
			var said bytes.Buffer
			cmd := NewInit(c)
			cmd.SetArgs([]string{tc.profile})
			cmd.SetIn(strings.NewReader(""))
			cmd.SetOut(io.Discard)
			cmd.SetErr(&said)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			// Each line starts with a dot.
			var got strings.Builder
			for _, l := range strings.Split(strings.TrimSpace(ansi.Strip(said.String())), "\n") {
				_, words, _ := strings.Cut(l, " ")
				got.WriteString(words + "\n")
			}
			if got.String() != tc.want {
				t.Errorf("said %q, want %q", got.String(), tc.want)
			}
		})
	}
}

// The second line stands for the card's sentence.
func TestFailedTestSaysItOnce(t *testing.T) {
	m := tested(t, &url.Error{Op: "Get", URL: "http://fga.invalid/stores", Err: context.DeadlineExceeded})
	if view := drawn(m); strings.Count(view, "The server did not answer.") != 1 {
		t.Errorf("want it once:\n%s", view)
	}
	m = tested(t, unauthorized())
	if view := drawn(m); strings.Count(view, "The server asks you to sign in.") != 1 {
		t.Errorf("want it once:\n%s", view)
	}
}
