package configcmd

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
)

// lookStep is one screen: a wizard sized w by h and driven to it.
type lookStep struct {
	name string
	open func(t *testing.T, w, h int) *wizardModel
}

// lookSteps is every screen of a new and of an existing profile, the tall and
// the changing ones included.
func lookSteps() []lookStep {
	var steps []lookStep
	fresh := func(name string, drive func(m *wizardModel)) {
		steps = append(steps, lookStep{name, func(t *testing.T, w, h int) *wizardModel {
			m := newTestWizard(&fakeProber{})
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			drive(m)
			return m
		}})
	}
	for name, drive := range fitSteps() {
		fresh(name, drive)
	}
	drive := fitSteps()
	then := func(name, from string, keys ...string) {
		fresh(name, func(m *wizardModel) {
			drive[from](m)
			for _, k := range keys {
				send(m, key(k))
			}
		})
	}
	then("oauth errors", "oauth", "enter", "enter", "enter", "enter", "enter")
	then("server error", "server", "x", "enter")
	then("store filter", "store picker", "/", "a")
	then("store no match", "store picker", "/", "z", "z")
	then("model filter", "model picker", "/", "1")
	fresh("review warning", func(m *wizardModel) {
		m.seed.overwrite = true
		drive["review"](m)
	})
	fresh("many stores", func(m *wizardModel) {
		toProbe(m)
		send(m, storesMsg{attempt: m.attempt, stores: hundredStores().storeList})
		send(m, key("enter"))
	})

	existing := func(name string, drive func(t *testing.T, m *wizardModel, fake *fakeProber)) {
		steps = append(steps, lookStep{"existing " + name, func(t *testing.T, w, h int) *wizardModel {
			p := oldProfile(config.Auth{Method: config.AuthClientCredentials, ClientID: "id", TokenURL: "https://idp.example/oauth/token"})
			p.StoreID, p.ModelID = "01S1", "01M1"
			m, _, fake := existingWizard(t, profileCLI(t, p))
			m.seed.overwrite = true // as init sets it for a profile on disk
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			drive(t, m, fake)
			return m
		}})
	}
	existing("review", func(*testing.T, *wizardModel, *fakeProber) {})
	existing("review new URL", func(t *testing.T, m *wizardModel, _ *fakeProber) {
		m.values.apiURL = "https://elsewhere.example"
	})
	existing("server", func(t *testing.T, m *wizardModel, _ *fakeProber) { openRow(t, m, rowURL) })
	existing("sign-in", func(t *testing.T, m *wizardModel, _ *fakeProber) { openRow(t, m, rowSignIn) })
	existing("oauth", func(t *testing.T, m *wizardModel, _ *fakeProber) {
		openRow(t, m, rowSignIn)
		send(m, key("enter"))
	})
	existing("stores", func(t *testing.T, m *wizardModel, fake *fakeProber) {
		fake.storeList = []openfga.Store{{ID: "01S1", Name: "alpha"}}
		send(m, reply(t, openRow(t, m, rowStore)))
	})
	existing("models", func(t *testing.T, m *wizardModel, _ *fakeProber) {
		send(m, reply(t, openRow(t, m, rowModel)))
		send(m, modelsMsg{attempt: m.attempt, models: []openfga.AuthorizationModel{{ID: "01M1"}, {ID: "01M2"}}})
	})
	return steps
}

// frameShape is where the card starts and what heads it.
func frameShape(t *testing.T, m *wizardModel, w, h int) (top int, header string, headerRow int) {
	t.Helper()
	out := ansi.Strip(m.viewString())
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Fatalf("frame is %d rows, want %d\n%s", len(lines), h, out)
	}
	top, header, headerRow = -1, "none", -1
	for i, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Fatalf("row %d is wider than %d\n%s", i, w, out)
		}
		if top < 0 && strings.Contains(l, "╭") {
			top = i
		}
		switch {
		case header != "none":
		case strings.Contains(l, markRows()[0]):
			header, headerRow = "logo", i
		case strings.Trim(l, " │") == "ofga":
			header, headerRow = "name", i
		}
	}
	if top < 0 || !strings.Contains(out, "╰") {
		t.Fatalf("card is clipped\n%s", out)
	}
	return top, header, headerRow
}

func TestWizardHeaderStaysPut(t *testing.T) {
	for _, sz := range []struct {
		w, h, top int
		header    string
	}{
		{44, 16, 0, "none"},
		{80, 24, 0, "name"},
		{100, 30, 0, "logo"},
		{120, 32, 0, "logo"},
		{160, 50, 9, "logo"},
	} {
		// The large logo is the first step's; the others have the name in its place.
		headerRow := -1
		if sz.header != "none" {
			headerRow = sz.top + 2 // under the card's border and padding
		}
		for _, s := range lookSteps() {
			configtest.Isolate(t)
			m := s.open(t, sz.w, sz.h)
			top, header, row := frameShape(t, m, sz.w, sz.h)
			want := sz.header
			if want == "logo" && m.step != stepWelcome {
				want = "name"
			}
			if top != sz.top || header != want || row != headerRow {
				t.Errorf("%dx%d %s: card at %d, %s at %d; want %d, %s at %d\n%s", sz.w, sz.h, s.name,
					top, header, row, sz.top, want, headerRow, ansi.Strip(m.viewString()))
			}
		}
	}
}

func TestWizardFooterAlignsWithTheCard(t *testing.T) {
	column := func(line, at string) int {
		before, _, _ := strings.Cut(line, at)
		return ansi.StringWidth(before)
	}
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 50}} {
		for _, s := range lookSteps() {
			configtest.Isolate(t)
			m := s.open(t, sz[0], sz[1])
			if m.step == stepWelcome {
				continue // no dots
			}
			out := ansi.Strip(m.viewString())
			lines := strings.Split(out, "\n")
			text, foot := -1, ""
			for i, l := range lines {
				if strings.Contains(l, "│  "+m.info().title) {
					text = column(l, m.info().title)
				}
				if strings.Contains(l, "╰") {
					foot = lines[i+1]
				}
			}
			first := strings.Fields(foot)[0]
			if text < 0 || column(foot, first) != text {
				t.Errorf("%v %s: footer starts at %d, the card's text at %d\n%s", sz, s.name, column(foot, first), text, out)
			}
		}
	}
}

// Keys and labels have the colours of the other programs' footers.
func TestWizardKeyColours(t *testing.T) {
	key := lipgloss.NewStyle().Foreground(style.Primary)
	label := lipgloss.NewStyle().Foreground(style.Muted)
	for _, s := range lookSteps() {
		configtest.Isolate(t)
		m := s.open(t, 100, 30)
		for _, h := range m.keys() {
			k, l, _ := strings.Cut(ansi.Strip(h), " ")
			if want := key.Render(k) + " " + label.Render(l); h != want {
				t.Errorf("%s: hint %q, want %q", s.name, h, want)
			}
			if !strings.Contains(m.viewString(), h) {
				t.Errorf("%s: footer does not draw %q", s.name, h)
			}
		}
	}
}

// At 100x30 every body is whole, under the logo on the first step and under the
// name on the others. A shorter screen scrolls the OAuth form.
func TestWizardFitsUnderTheLogo(t *testing.T) {
	draw := func(t *testing.T, m *wizardModel, w, h int) string {
		t.Helper()
		want := "name"
		switch {
		case h < 20:
			want = "none"
		case m.step == stepWelcome && h >= 30:
			want = "logo"
		}
		if _, header, _ := frameShape(t, m, w, h); header != want {
			t.Fatalf("header = %s\n%s", header, ansi.Strip(m.viewString()))
		}
		return ansi.Strip(m.viewString())
	}
	steps := map[string]lookStep{}
	for _, s := range lookSteps() {
		steps[s.name] = s
	}
	for _, name := range []string{
		"welcome", "welcome overwrite", "auth method", "oauth", "review", "review warning",
		"probe failed", "existing review", "existing review new URL", "existing sign-in",
	} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			m := steps[name].open(t, 100, 30)
			out := draw(t, m, 100, 30)
			for _, row := range strings.Split(ansi.Strip(m.stepBody(m.contentWidth()-2, 0)), "\n") {
				if !strings.Contains(out, strings.TrimRight(row, " ")) {
					t.Errorf("body row %q is missing\n%s", row, out)
				}
			}
		})
	}

	t.Run("oauth scrolls", func(t *testing.T) {
		configtest.Isolate(t)
		m := steps["oauth"].open(t, 80, 18)
		for range 5 { // submitting it empty lands on the first field, with its error
			send(m, key("enter"))
		}
		if out := draw(t, m, 80, 18); !strings.Contains(out, "Client ID") || !strings.Contains(out, "client ID.") {
			t.Fatalf("focused field or its error is out of view\n%s", out)
		}
		t.Log("\n" + draw(t, m, 80, 18))
		typeText(m, "id")
		send(m, tea.KeyPressMsg{Code: tea.KeyTab})
		typeText(m, "secret")
		send(m, tea.KeyPressMsg{Code: tea.KeyTab})
		typeText(m, "nope")
		for range 2 {
			send(m, tea.KeyPressMsg{Code: tea.KeyTab})
		}
		out := draw(t, m, 80, 18)
		for _, want := range []string{"Scopes", "optional, space-separated"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%q is out of view\n%s", want, out)
			}
		}
		if strings.Contains(out, "Client ID") {
			t.Fatalf("the form did not scroll\n%s", out)
		}
		t.Log("\n" + out)
		for _, want := range [][]string{
			{"API audience", "optional"},
			{"Token URL", "nope"},
			{"Client secret"},
			{"Client ID"},
		} {
			send(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			out := draw(t, m, 80, 18)
			for _, w := range want {
				if !strings.Contains(out, w) {
					t.Fatalf("back on %q: %q is out of view\n%s", want[0], w, out)
				}
			}
			t.Log("\n" + out)
		}
	})

	t.Run("stores", func(t *testing.T) {
		configtest.Isolate(t)
		fake := hundredStores()
		fake.storeList = fake.storeList[:16]
		m := toStoreList(t, fake, 100, 30)
		stores := func(out string) int { return strings.Count(out, "01S0") }
		if out := draw(t, m, 100, 30); stores(out) < 4 {
			t.Fatalf("%d stores\n%s", stores(out), out)
		}
		t.Log("\n" + draw(t, m, 100, 30))
		send(m, key("up")) // wraps to the last row
		out := draw(t, m, 100, 30)
		if stores(out) < 4 || !strings.Contains(out, "Enter a store ID manually") || !strings.Contains(out, "Skip — no store yet") {
			t.Fatalf("%d stores beside the action rows\n%s", stores(out), out)
		}
	})
}
