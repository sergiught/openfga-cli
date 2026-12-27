package base

import (
	"io"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

func TestUnknownConfigThemeIsHeldForFullScreenPrograms(t *testing.T) {
	colorEnv(t)
	a := cli.New(log.New(io.Discard), config.New(), "test")
	a.Config.Theme = "drakula"
	if err := New(a).applyEnvironment(); err != nil {
		t.Fatal(err)
	}
	defer a.HoldWarnings()()
	got := client.TakeWarnings()
	if len(got) != 1 || !strings.HasPrefix(got[0], `unknown theme "drakula" in the config (available: `) ||
		!strings.Contains(got[0], "nord") {
		t.Fatalf("held = %q", got)
	}
}

func TestSixteenColourTerminalGetsMonoUnlessAThemeWasChosen(t *testing.T) {
	t.Cleanup(func() { style.SetSixteenColours(false) })
	for _, tc := range []struct {
		term, colorterm, chosen, want string
	}{
		{"xterm", "", "", "mono"},
		{"linux", "", "", "mono"},
		{"xterm", "", "nord", "nord"},
		{"xterm", "truecolor", "", theme.Default().Name},
		{"xterm-256color", "", "", theme.Default().Name},
		{"tmux-256color", "", "", theme.Default().Name},
		{"screen", "", "", theme.Default().Name},
		{"alacritty", "", "", theme.Default().Name},
	} {
		colorEnv(t)
		t.Setenv("TERM", tc.term)
		t.Setenv("COLORTERM", tc.colorterm)
		t.Setenv("TMUX", "")
		a := cli.New(log.New(io.Discard), config.New(), "test")
		a.Config.Theme = tc.chosen
		c := New(a)
		// The writers are only as good as the terminal they found at the start,
		// and a test has none.
		c.outW.Profile = colorprofile.Env([]string{"TERM=" + tc.term, "COLORTERM=" + tc.colorterm})
		if err := c.applyEnvironment(); err != nil {
			t.Fatal(err)
		}
		if style.Active.Name != tc.want {
			t.Errorf("TERM=%s COLORTERM=%s theme=%q: got %q, want %q", tc.term, tc.colorterm, tc.chosen, style.Active.Name, tc.want)
		}
		// 16 colours have no shade of a theme's background to paint with.
		sixteen := c.outW.Profile == colorprofile.ANSI
		if painted := style.PaintScreen("x", 1, 1) != "x"; painted == sixteen {
			t.Errorf("TERM=%s COLORTERM=%s theme=%q: screens painted = %v, want %v", tc.term, tc.colorterm, tc.chosen, painted, !sixteen)
		}
	}
}
