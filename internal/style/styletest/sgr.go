// Package styletest holds helpers shared by the TUI packages' tests.
package styletest

import "regexp"

// ColourSGR matches an SGR sequence that sets a foreground or background
// colour (not bold, underline or reset). Anchored so a parameter such as
// "38;5;100" or "1;31" is read per parameter, never mid-number.
var ColourSGR = regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?(?:3[0-8]|4[0-8]|9[0-7]|10[0-7])(?:;|m)`)
