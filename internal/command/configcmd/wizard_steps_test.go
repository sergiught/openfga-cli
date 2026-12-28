package configcmd

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
)

// The logo welcomes, and then leaves its rows to the lists.
func TestTheLargeLogoStandsOnTheFirstStepOnly(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	assertMark(t, "141x38", sized(m, 141, 38))
	send(m, key("enter"))
	if out := sized(m, 141, 38); strings.Contains(out, markRows()[0]) || !strings.Contains(out, "│  ofga") {
		t.Fatalf("the second step wants the one-row wordmark:\n%s", out)
	}

	m = toStoreList(t, hundredStores(), 141, 38)
	if out := sized(m, 141, 38); strings.Count(out, "01S0") < 9 {
		t.Fatalf("%d stores, want at least 9:\n%s", strings.Count(out, "01S0"), out)
	}
}

// A selected row is filled, as the playground's are: both its lines.
func TestTheSelectedRowIsTinted(t *testing.T) {
	fill, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.SelectionTint(true)).Render("x"), "x")
	tinted := func(m *wizardModel, text string) bool {
		for _, l := range strings.Split(m.viewString(), "\n") {
			if strings.Contains(ansi.Strip(l), text) {
				return strings.Contains(l, fill)
			}
		}
		t.Fatalf("no row %q:\n%s", text, ansi.Strip(m.viewString()))
		return false
	}

	m := toStoreList(t, hundredStores(), 100, 30)
	for _, sel := range []string{"team-0", "01S000"} {
		if !tinted(m, sel) {
			t.Errorf("%q of the selected store is not tinted", sel)
		}
	}
	if tinted(m, "01S001") {
		t.Error("the next store is tinted too")
	}

	old, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	old.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	send(old, key("down"))
	if !tinted(old, "API URL") || tinted(old, "Sign-in") {
		t.Error("the chosen row of Review alone wants the tint")
	}
}

// The main button comes before Cancel, as in the other programs' dialogs.
func TestTheMainButtonComesBeforeCancel(t *testing.T) {
	order := func(out, first, second string) {
		t.Helper()
		for _, l := range strings.Split(out, "\n") {
			if a, b := strings.Index(l, first), strings.Index(l, second); a >= 0 && b >= 0 {
				if a > b {
					t.Errorf("%s stands after %s:\n%s", first, second, out)
				}
				return
			}
		}
		t.Errorf("no row of buttons %s, %s:\n%s", first, second, out)
	}
	order(sized(newTestWizard(&fakeProber{}), 100, 30), "Begin", "Cancel")
	old, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	order(sized(old, 100, 30), "Save", "Cancel")
}

func TestReviewOfAProfileSaysItsRowsCanChange(t *testing.T) {
	old, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	if out := sized(old, 80, 24); !strings.Contains(out, "Choose a row to change it, or save.") {
		t.Fatalf("no line about the rows:\n%s", out)
	}
}

// The filter searches what was loaded, so a miss says so and offers the ID.
func TestAStoreMissedByTheFilterIsEnteredByID(t *testing.T) {
	fake := hundredStores()
	m := toStoreList(t, fake, 80, 24)
	m.capped = true
	typeText(m, "/zz")
	out := sized(m, 80, 24)
	for _, want := range []string{"Not in the first 100 stores. Enter its ID instead.", "▎ Enter a store ID manually"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q is missing:\n%s", want, out)
		}
	}
	send(m, key("enter")) // ends the typing
	send(m, key("enter"))
	if !m.storeManual {
		t.Fatalf("the row does not ask for the ID:\n%s", sized(m, 80, 24))
	}

	// With every store loaded, a miss is only a miss.
	m = toStoreList(t, hundredStores(), 80, 24)
	typeText(m, "/zz")
	if out := sized(m, 80, 24); !strings.Contains(out, "no match") || strings.Contains(out, "first 100") {
		t.Fatalf("a whole list:\n%s", out)
	}
}

func TestAServerWithoutStoresOffersToGoOn(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	toProbe(m)
	send(m, storesMsg{attempt: m.attempt})
	send(m, key("enter"))
	out := sized(m, 80, 24)
	goOn, byID := strings.Index(out, "▎ Continue without a store"), strings.Index(out, "Enter a store ID manually")
	if !strings.Contains(out, "This server has no stores yet.") || goOn < 0 || byID < goOn || strings.Contains(out, "/ filter") {
		t.Fatalf("no list to go on from:\n%s", out)
	}
	send(m, key("enter"))
	if m.step != stepReview || m.values.storeID != "" {
		t.Fatalf("step %d, store %q:\n%s", m.step, m.values.storeID, sized(m, 80, 24))
	}
}

// Enter on a field that must be filled says so there, and does not walk past.
func TestEnterStaysOnAnEmptyRequiredField(t *testing.T) {
	for method, fields := range map[int][]struct{ label, says, give string }{
		1: {
			{"Client ID", "Enter the client ID.", "id"},
			{"Client secret", "Enter the client secret.", "secret"},
			{"Token URL", "Enter the token URL.", "https://idp.example/token"},
		},
		2: {
			{"Client ID", "Enter the client ID.", "id"},
			{"Token URL", "Enter the token URL.", "https://idp.example/token"},
			{"Key file", "Enter the key file path.", "key.pem"},
		},
		0: {{"API token", "Enter the API token.", "t"}},
	} {
		m := newTestWizard(&fakeProber{})
		send(m, key("enter"))
		send(m, key("enter"))
		m.authPick.SetCursor(method)
		send(m, key("enter"))
		for _, f := range fields {
			send(m, key("enter"))
			if got, out := m.authForm.FocusedLabel(), sized(m, 100, 30); got != f.label || !strings.Contains(out, f.says) {
				t.Fatalf("on %q, want %q saying %q:\n%s", got, f.label, f.says, out)
			}
			typeText(m, f.give)
			send(m, key("enter"))
		}
	}
}
