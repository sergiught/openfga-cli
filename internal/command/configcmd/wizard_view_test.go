package configcmd

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func glyphsOff(t *testing.T) {
	t.Helper()
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
}

func sized(m *wizardModel, w, h int) string {
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return ansi.Strip(m.viewString())
}

func toProbe(m *wizardModel) {
	send(m, key("enter")) // welcome
	send(m, key("enter")) // server
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("enter")) // auth: None -> probe
}

func TestWizardProbeFooterSaysBack(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	toProbe(m)
	if m.step != stepProbe || m.probed {
		t.Fatalf("step=%d probed=%v", m.step, m.probed)
	}
	out := sized(m, 90, 40)
	if !strings.Contains(out, "esc back") || strings.Contains(out, "esc cancel") {
		t.Errorf("probe footer:\n%s", out)
	}
}

func TestWizardFooterGlyphsOffIsASCII(t *testing.T) {
	glyphsOff(t)
	m := newTestWizard(&fakeProber{})
	check := func(label string) {
		t.Helper()
		out := sized(m, 90, 40)
		lines := strings.Split(out, "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.TrimSpace(lines[i]) == "" {
				continue
			}
			for _, r := range lines[i] {
				if r > 127 && r != '·' && r != '…' && r != '∞' {
					t.Errorf("%s: non-ASCII %q in footer %q", label, r, lines[i])
				}
			}
			return
		}
	}
	check("welcome")
	send(m, key("enter"))
	check("server")
	send(m, key("enter"))
	check("auth method")
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("down"))
	send(m, key("enter"))
	check("probe")
	send(m, storesMsg{stores: nil})
	check("probed")
	if out := sized(m, 90, 40); !strings.Contains(out, "*") || !strings.Contains(out, ".") {
		t.Errorf("dots not drawn as * and .:\n%s", out)
	}
}

func TestWizardFormStepsShowTabNext(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	send(m, key("enter"))
	// The Server step has one field, where tab does nothing, so it says nothing.
	if out := sized(m, 90, 40); strings.Contains(out, "tab next") {
		t.Errorf("server footer promises a tab that does nothing:\n%s", out)
	}
	send(m, key("enter"))
	send(m, key("down")) // client credentials
	send(m, key("enter"))
	if m.step != stepAuthDetails {
		t.Fatalf("step=%d", m.step)
	}
	if out := sized(m, 90, 40); !strings.Contains(out, "tab next") {
		t.Errorf("auth details footer:\n%s", out)
	}
}

func TestWizardFooterUsesReturnGlyph(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	if out := sized(m, 90, 40); !strings.Contains(out, "↵ begin") || strings.Contains(out, "enter") {
		t.Errorf("glyphs on:\n%s", out)
	}
	glyphsOff(t)
	if out := sized(m, 90, 40); !strings.Contains(out, "enter begin") || strings.Contains(out, "↵") {
		t.Errorf("glyphs off:\n%s", out)
	}
}

func TestWizardConnectionErrorShowsTheReason(t *testing.T) {
	for _, size := range [][2]int{{148, 39}, {46, 16}} {
		m := newTestWizard(&fakeProber{})
		toProbe(m)
		send(m, storesMsg{err: errors.New(`Get "http://localhost:8080/stores": dial tcp [::1]:8080: connect: connection refused`)})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if out := ansi.Strip(m.View().Content); !strings.Contains(out, "connection refused") {
			t.Errorf("%dx%d: reason missing\n%s", size[0], size[1], out)
		}
	}
}

func TestWizardWelcomeSaysBeginOnce(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	if out := sized(m, 90, 40); strings.Count(out, "begin") != 1 {
		t.Errorf("begin count != 1:\n%s", out)
	}
}
