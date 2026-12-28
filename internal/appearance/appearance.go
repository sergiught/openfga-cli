// Package appearance picks light or dark theme variants by asking the terminal
// for its background colour.
package appearance

import (
	"math"
	"os"

	"github.com/charmbracelet/x/term"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/style"
)

// Detect switches the active theme to its light variant when the appearance is
// auto and the terminal's background is light. Only an interactive app may call
// it, before it builds its styles: the answer arrives as terminal input, so
// whatever was typed ahead is lost. After any other command that input is the
// shell's next command.
func Detect(a *cli.CLI) {
	mode := a.AppearanceName
	if mode == "" {
		mode = a.Config.Appearance
	}
	if mode == "dark" || mode == "light" || style.Active.Name == "mono" {
		return
	}
	if detectLightBackground() {
		style.SetLight(true)
		style.SetTheme(style.Active.Name)
	}
}

// detectLightBackground asks the terminal for its background colour. It is a
// variable so tests can stub it. It never writes the query unless both stdin
// and stdout are terminals, and any failure resolves to dark. The query is
// OSC 11 followed by DA1, read with a 300ms total timeout, so a terminal that
// answers neither costs at most about 0.4s.
var detectLightBackground = func() bool {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return false
	}
	return probeTTY()
}

// lin linearizes a 16-bit sRGB channel to 0..1.
func lin(v uint32) float64 {
	c := float64(v) / 65535
	if c <= 0.03928 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}
