package configcmd

import (
	"net"
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// Only a new profile takes an empty address as the default: on one that exists
// it would change the server and drop the sign-in that goes with it.
func TestAProfileThatExistsRefusesAnEmptyAddress(t *testing.T) {
	configtest.Isolate(t)
	p := oldProfile(config.Auth{Method: config.AuthAPIToken, Token: "tok"})
	p.APIURL = serverA
	m, _, _ := existingWizard(t, profileCLI(t, p))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	openRow(t, m, rowURL)
	for range serverA {
		send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	send(m, key("enter"))
	if m.step != stepConnection || !strings.Contains(flat(m), "enter a URL") || m.values.apiURL != serverA {
		t.Fatalf("step %d, url %q:\n%s", m.step, m.values.apiURL, drawn(m))
	}
}

func TestTheStoreStepOfAnEmptyServerAsksForNoPick(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(reply(t, m.enter(stepProbe)))
	send(m, key("enter"))
	view := flat(m)
	if m.step != stepStore || !strings.Contains(view, "You can go on without one.") || strings.Contains(view, "Pick the store") {
		t.Fatalf("step %d:\n%s", m.step, drawn(m))
	}
}

// Starting a server does not help with a host name nobody knows.
func TestAnUnknownHostAsksForTheAddressToBeChecked(t *testing.T) {
	lookup := func(dns net.DNSError) error {
		dns.Name = "fga.invalid"
		return &url.Error{Op: "Get", URL: "http://fga.invalid/stores",
			Err: &net.OpError{Op: "dial", Net: "tcp", Err: &dns}}
	}
	const known = "No server is known as fga.invalid. Check the address."

	m := tested(t, lookup(net.DNSError{Err: "no such host", IsNotFound: true}))
	if view := flat(m); !strings.Contains(view, known) {
		t.Errorf("the card:\n%s", drawn(m))
	}
	if got, want := lastWords(m), known+" Run ofga init again."; got != want {
		t.Errorf("last words = %q, want %q", got, want)
	}
	m.seed.profile = "prod"
	if got := lastWords(m); !strings.HasSuffix(got, "Run ofga init prod again.") {
		t.Errorf("last words = %q", got)
	}

	// A look-up that ran out of time says nothing about the name.
	slow := tested(t, lookup(net.DNSError{Err: "i/o timeout", IsTimeout: true}))
	if got := lastWords(slow); !strings.Contains(got, "did not answer. Start it, then run ofga.") {
		t.Errorf("last words = %q", got)
	}

	// Nor does a resolver that failed or could not be reached.
	broken := tested(t, lookup(net.DNSError{Err: "server misbehaving", IsTemporary: true}))
	if view := flat(broken); !strings.Contains(view, "The host name could not be found.") || strings.Contains(view, "No server is known") {
		t.Errorf("the card:\n%s", drawn(broken))
	}
	if got := lastWords(broken); !strings.Contains(got, "did not answer. Start it, then run ofga.") {
		t.Errorf("last words = %q", got)
	}
}
