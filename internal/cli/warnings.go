package cli

import "github.com/sergiught/openfga-cli/internal/client"

// HoldWarnings is what a full-screen program starts with: warnings wait for it
// to draw them until release, and those only it shows are queued.
func (cli *CLI) HoldWarnings() (release func()) {
	release = client.HoldWarnings()
	if cli.ThemeWarning != "" {
		client.Warn("warning: " + cli.ThemeWarning)
	}
	for _, w := range cli.ScreenWarnings {
		client.Warn(w)
	}
	return release
}
