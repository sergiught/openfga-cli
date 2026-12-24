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
	}{{44, 16, 0, "none"}, {80, 24, 0, "name"}, {100, 30, 3, "name"}, {160, 50, 9, "logo"}} {
		headerRow := -1
		if sz.header != "none" {
			headerRow = sz.top + 2 // under the card's border and padding
		}
		for _, s := range lookSteps() {
			configtest.Isolate(t)
			m := s.open(t, sz.w, sz.h)
			top, header, row := frameShape(t, m, sz.w, sz.h)
			if top != sz.top || header != sz.header || row != headerRow {
				t.Errorf("%dx%d %s: card at %d, %s at %d; want %d, %s at %d\n%s", sz.w, sz.h, s.name,
					top, header, row, sz.top, sz.header, headerRow, ansi.Strip(m.viewString()))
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
