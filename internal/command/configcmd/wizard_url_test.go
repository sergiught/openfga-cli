package configcmd

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// atURLStep is a new profile's wizard on the server step.
func atURLStep() *wizardModel {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	send(m, key("enter"))
	return m
}

func typeURL(m *wizardModel, s string) {
	for _, c := range s {
		send(m, key(string(c)))
	}
}

func TestWizardURLStartsEmptyAndEnterMeansTheDefault(t *testing.T) {
	m := atURLStep()
	if got := m.connForm.Values()[0]; got != "" {
		t.Fatalf("field holds %q, want it empty", got)
	}
	if view := ansi.Strip(m.viewString()); !strings.Contains(view, config.DefaultAPIURL) {
		t.Fatalf("the default is not shown as the placeholder:\n%s", view)
	}
	send(m, key("enter"))
	if m.step != stepAuthMethod || m.values.apiURL != config.DefaultAPIURL {
		t.Fatalf("step = %d, url = %q", m.step, m.values.apiURL)
	}
}

func TestWizardURLTakesExactlyWhatIsTypedOrPasted(t *testing.T) {
	const url = "https://api.example.com"
	for name, write := range map[string]func(*wizardModel){
		"typed":  func(m *wizardModel) { typeURL(m, url) },
		"pasted": func(m *wizardModel) { send(m, tea.PasteMsg{Content: url}) },
	} {
		t.Run(name, func(t *testing.T) {
			m := atURLStep()
			write(m)
			send(m, key("enter"))
			if m.step != stepAuthMethod || m.values.apiURL != url {
				t.Fatalf("step = %d, url = %q\n%s", m.step, m.values.apiURL, ansi.Strip(m.viewString()))
			}
		})
	}
}

// Opening the row again must not bring back text a typed address is added to.
func TestWizardURLRowOfANewProfileOnTheDefaultIsEmpty(t *testing.T) {
	m := atURLStep()
	send(m, key("enter"))
	m.authPick.SetCursor(3) // None
	send(m, key("enter"))
	send(m, storesMsg{attempt: m.attempt})
	send(m, key("enter")) // no store: manual, left blank
	for range 3 {
		if m.step == stepReview {
			break
		}
		send(m, key("enter"))
	}
	openRow(t, m, rowURL)
	typeURL(m, "https://api.example.com")
	if got := m.connForm.Values()[0]; got != "https://api.example.com" {
		t.Fatalf("url = %q", got)
	}
	send(m, key("esc")) // and leaving the row undoes it
	openRow(t, m, rowURL)
	if got := m.connForm.Values()[0]; got != "" || m.values.apiURL != config.DefaultAPIURL {
		t.Fatalf("after esc: field %q, url %q", got, m.values.apiURL)
	}
}

func TestWizardURLOfAProfileThatExistsIsInTheField(t *testing.T) {
	configtest.Isolate(t)
	for _, stored := range []string{serverA, config.DefaultAPIURL} {
		p := oldProfile(config.Auth{})
		p.APIURL = stored
		m, _, _ := existingWizard(t, profileCLI(t, p))
		openRow(t, m, rowURL)
		if got := m.connForm.Values()[0]; got != stored {
			t.Fatalf("field = %q, want %q", got, stored)
		}
	}
}

func TestWizardURLSaysHowToWriteOneAddress(t *testing.T) {
	m := atURLStep()
	typeURL(m, config.DefaultAPIURL+"http://127.0.0.1:1")
	send(m, key("enter"))
	view := strings.Join(strings.Fields(ansi.Strip(m.viewString())), " ")
	if m.step != stepConnection || !strings.Contains(view, "Write one address, like http://localhost:8080") {
		t.Fatalf("step = %d:\n%s", m.step, ansi.Strip(m.viewString()))
	}
}

// The token URL is another address, so the example in its error is its own.
func TestWizardTokenURLErrorQuotesItsOwnExample(t *testing.T) {
	for _, method := range []string{config.AuthClientCredentials, config.AuthPrivateKeyJWT} {
		f := buildAuthForm(method, "")
		for i := range f.Values() {
			values := f.Values()
			values[i] = "x"
			f.SetValues(values)
		}
		values := f.Values()
		at := 1
		if method == config.AuthClientCredentials {
			at = 2
		}
		values[at] = "ftp://issuer"
		f.SetValues(values)
		f.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		view := ansi.Strip(f.View())
		if !strings.Contains(view, "Write one address, like https://issuer/oauth/token") {
			t.Fatalf("%s:\n%s", method, view)
		}
	}
}
