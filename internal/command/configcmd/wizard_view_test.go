package configcmd

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/logo"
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
	send(m, key("enter"))   // welcome
	send(m, key("enter"))   // server
	m.authPick.SetCursor(3) // None
	send(m, key("enter"))   // auth: None -> probe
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
	m.authPick.SetCursor(3) // None
	send(m, key("enter"))
	check("probe")
	send(m, storesMsg{attempt: m.attempt, stores: nil})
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
	m.authPick.SetCursor(1) // client credentials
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
		send(m, storesMsg{attempt: m.attempt, err: errors.New(`Get "http://localhost:8080/stores": dial tcp [::1]:8080: connect: connection refused`)})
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

// markRows is the finished logo as plain rows.
func markRows() []string {
	rows := logo.Mark(1)
	for i := range rows {
		rows[i] = strings.TrimRight(ansi.Strip(rows[i]), " ")
	}
	return rows
}

// assertMark checks that the logo is on consecutive rows of out, none wrapped
// or cut, with its two lines of text 3 columns to the right of it.
func assertMark(t *testing.T, size, out string) {
	t.Helper()
	lines := strings.Split(out, "\n")
	rows := markRows()
	top := -1
	for i, l := range lines {
		if strings.Contains(l, rows[0]) {
			top = i
			break
		}
	}
	if top < 0 || top+len(rows) > len(lines) {
		t.Fatalf("%s: no logo\n%s", size, out)
	}
	before, _, _ := strings.Cut(lines[top], rows[0])
	left := lipgloss.Width(before)
	for i, r := range rows {
		if !strings.Contains(lines[top+i], r) {
			t.Fatalf("%s: logo row %d is not %q\n%s", size, i, r, out)
		}
	}
	col := left + logo.MarkWidth + 3
	for row, text := range map[int]string{4: "ofga", 5: "set up the CLI"} {
		at, _, found := strings.Cut(lines[top+row], text)
		if !found || lipgloss.Width(at) != col {
			t.Fatalf("%s: %q should start at column %d of logo row %d\n%s", size, text, col, row, out)
		}
	}
}

func TestWizardShowsTheCircleLogo(t *testing.T) {
	configtest.Isolate(t)
	out := sized(newTestWizard(&fakeProber{}), 100, 40)
	assertMark(t, "100x40", out)
	if strings.ContainsAny(out, "█▟▙▜▛") {
		t.Errorf("block letters are still drawn\n%s", out)
	}
}

// The line beside the logo is short enough to keep it on a narrow terminal.
func TestWizardKeepsTheLogoWhenNarrow(t *testing.T) {
	configtest.Isolate(t)
	assertMark(t, "60x30", sized(newTestWizard(&fakeProber{}), 60, 30))
}

func TestWizardLogoGivesWay(t *testing.T) {
	racetest.SkipSweep(t)
	t.Parallel()
	mark := markRows()
	for name, open := range map[string]func(*wizardModel){
		"welcome": func(*wizardModel) {},
		"auth": func(m *wizardModel) {
			send(m, key("enter"))
			send(m, key("enter"))
		},
	} {
		for w := 44; w <= 120; w++ {
			t.Run(fmt.Sprintf("%s %d", name, w), func(t *testing.T) {
				t.Parallel()
				m := newTestWizard(&fakeProber{})
				open(m)
				for h := 16; h <= 50; h++ {
					size := fmt.Sprintf("%s %dx%d", name, w, h)
					out := sized(m, w, h)
					lines := strings.Split(out, "\n")
					if len(lines) != h {
						t.Fatalf("%s: frame is %d rows\n%s", size, len(lines), out)
					}
					for _, l := range lines {
						if lipgloss.Width(l) != w {
							t.Fatalf("%s: row %q is %d wide\n%s", size, l, lipgloss.Width(l), out)
						}
					}
					if !strings.Contains(out, "╰") || !strings.Contains(out, "esc") {
						t.Fatalf("%s: card or footer clipped\n%s", size, out)
					}
					if strings.Contains(out, mark[0]) {
						assertMark(t, size, out)
					}
					// The body is whole wherever the tightest header, a title row
					// alone, leaves room for it: under 5 rows of card and footer.
					body := m.stepBody(m.contentWidth()-2, 0)
					if lipgloss.Height(body) > h-6 {
						continue
					}
					for _, b := range strings.Split(ansi.Strip(body), "\n") {
						if !strings.Contains(out, strings.TrimRight(b, " ")) {
							t.Fatalf("%s: body row %q is missing\n%s", size, b, out)
						}
					}
				}
			})
		}
	}
}
