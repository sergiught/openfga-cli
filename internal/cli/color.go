package cli

import (
	"os"
	"strings"
)

// ForceColor reports whether FORCE_COLOR explicitly forces color on. Following
// the widely-adopted convention (npm/chalk/supports-color), FORCE_COLOR=0/false/
// no/off disables color and any other non-empty value forces it on; unset or
// empty is no opinion.
func ForceColor() bool { f := colorForce(); return f != nil && *f }

// ForceMono reports whether FORCE_COLOR explicitly forces color off.
func ForceMono() bool { f := colorForce(); return f != nil && !*f }

func colorForce() *bool {
	v, ok := os.LookupEnv("FORCE_COLOR")
	if !ok || v == "" {
		return nil
	}
	on := true
	switch strings.ToLower(v) {
	case "0", "false", "no", "off":
		on = false
	}
	return &on
}

// ColorDisabledByEnv reports whether the environment turns color off:
// FORCE_COLOR=0 (and its spellings), or NO_COLOR / TERM=dumb unless
// FORCE_COLOR forces color on. It does not look at flags or config.
func ColorDisabledByEnv() bool {
	return ForceMono() || ((os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb") && !ForceColor())
}
