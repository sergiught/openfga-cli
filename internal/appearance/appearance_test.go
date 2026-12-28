package appearance

import (
	"io"
	"testing"

	"charm.land/log/v2"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

func TestDetect(t *testing.T) {
	light, _ := theme.GetVariant("gruvbox", true)
	dark, _ := theme.GetVariant("gruvbox", false)

	for name, tc := range map[string]struct {
		flag, config string
		terminal     bool // what the terminal answers: light
		start        theme.Theme
		asks         int
		want         theme.Theme
	}{
		"light terminal":      {terminal: true, start: dark, asks: 1, want: light},
		"dark terminal":       {start: dark, asks: 1, want: dark},
		"flag auto":           {flag: "auto", config: "dark", terminal: true, start: dark, asks: 1, want: light},
		"unknown config":      {config: "bogus", terminal: true, start: dark, asks: 1, want: light},
		"flag dark":           {flag: "dark", terminal: true, start: dark, want: dark},
		"config dark":         {config: "dark", terminal: true, start: dark, want: dark},
		"config light":        {config: "light", start: light, want: light},
		"colours are off":     {terminal: true, start: theme.Mono(), want: theme.Mono()},
		"colours off, --auto": {flag: "auto", terminal: true, start: theme.Mono(), want: theme.Mono()},
	} {
		t.Run(name, func(t *testing.T) {
			asks, prev := 0, detectLightBackground
			detectLightBackground = func() bool { asks++; return tc.terminal }
			t.Cleanup(func() {
				detectLightBackground = prev
				style.SetLight(false)
				style.Apply(theme.Default())
			})
			style.Apply(tc.start)
			a := cli.New(log.New(io.Discard), config.New(), "test")
			a.AppearanceName, a.Config.Appearance = tc.flag, tc.config

			Detect(a)

			if asks != tc.asks {
				t.Errorf("asked the terminal %d times, want %d", asks, tc.asks)
			}
			if style.Active.Name != tc.want.Name || style.Active.BgBase != tc.want.BgBase {
				t.Errorf("theme is %s on %v, want %s on %v", style.Active.Name, style.Active.BgBase, tc.want.Name, tc.want.BgBase)
			}
		})
	}
}
