// Package icons resolves the process-wide glyph set: auto (the default, which
// promotes to Nerd Font only on a positive signal), an explicit Nerd Font rung,
// a universal Unicode fallback, or off for decorative glyphs. The playground's
// ctrl+g re-resolves it at runtime, so the choice is not fixed at startup.
package icons

import (
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/spinner"
)

// Mode selects a glyph capability rung.
type Mode int

const (
	ModeNerdFont Mode = iota
	ModeUnicode
	ModeOff
	// ModeAuto is a resolution-time value only: Apply turns it into a concrete
	// rung via Detect. It is never a key into sets and never reaches Current.
	ModeAuto
)

// Set holds every glyph the UI uses.
type Set struct {
	Profile, Store, Model, Tuple, Change, Query, Assert, APILog string
	Brand                                                       string // the app badge's mark
	Dot, Caret, Check, Cross                                    string
	CapL, CapR                                                  string // powerline chip caps
}

var sets = map[Mode]Set{
	ModeNerdFont: {
		Profile: "\U0000F007", Store: "\U0000F1C0", Model: "\U0000E725", Tuple: "\U0000F0C1",
		Change: "\U0000F021", Query: "\U0000F002", Assert: "\U0000F058", APILog: "\U0000F022",
		Dot: "●", Caret: "❯", Check: "✓", Cross: "✗",
		CapL: "\U0000E0B6", CapR: "\U0000E0B4",
		Brand: "◆",
	},
	ModeUnicode: {
		Profile: "◉", Store: "⬢", Model: "⬡", Tuple: "⊞", Change: "⇅", Query: "⌕", Assert: "✦", APILog: "⇄",
		Dot: "●", Caret: "❯", Check: "✓", Cross: "✗",
		Brand: "◆",
	},
	ModeOff: {Check: "+", Cross: "x", Dot: "*"},
}

var (
	current     = sets[ModeNerdFont]
	currentMode = ModeNerdFont
)

// Parse maps a config string to a Mode. The accepted values are "auto"
// (default), "nerdfont", "unicode" and "off"; an empty string means the
// default, and any other value warns on stderr before falling back to auto.
func Parse(s string) Mode {
	switch s {
	case "", "auto":
		return ModeAuto
	case "nerdfont":
		return ModeNerdFont
	case "unicode":
		return ModeUnicode
	case "off":
		return ModeOff
	default:
		// Source-neutral: the value may come from OPENFGA_ICONS or the config
		// file's `icons` key, so don't blame the env var specifically.
		fmt.Fprintf(os.Stderr, "warning: unknown icons value %q; using auto (valid: auto, nerdfont, unicode, off)\n", s)
		return ModeAuto
	}
}

// Apply activates a mode for the whole process, resolving ModeAuto through
// Detect first so sets is only ever indexed by a concrete rung.
func Apply(m Mode) {
	if m == ModeAuto {
		m = Detect()
	}
	currentMode = m
	current = sets[m]
}

// Current returns the active rung after any auto resolution. The playground's
// glyph-cycle key needs it to know where the cycle starts.
func Current() Mode { return currentMode }

// I returns the active glyph set.
func I() Set { return current }

// asciiKeys spells the arrow and enter marks, and the en dash of "1–9", of key
// hints in plain ASCII, and the mark of a cut list as an ellipsis.
// Longer runs come first so "↑↓←→" is not read as four separate keys.
var asciiKeys = strings.NewReplacer(
	"↑↓←→", "arrows", "↑ ↓", "up down", "↑↓", "up/down", "←→", "left/right",
	"↵", "enter", "⏎", "enter", "⌫", "backspace", "↑", "up", "↓", "down", "←", "left", "→", "right",
	"⋯", "…", "▸", ">", "▾", "v", "▏", "|", "●", "*", "○", ".", "›", ">", "‹", "<", "–", "-",
)

// ASCII rewrites the arrows, enter mark and expand markers in a hint or label
// to plain ASCII when glyphs are off, and returns s unchanged otherwise. It is
// for rendering only: callers keep the original string for key matching.
func ASCII(s string) string {
	if currentMode != ModeOff {
		return s
	}
	return asciiKeys.Replace(s)
}

// Spinner is the busy-spinner frame set: braille dots, or a plain ASCII line
// when glyphs are off.
func Spinner() spinner.Spinner {
	if currentMode == ModeOff {
		return spinner.Line
	}
	return spinner.Dot
}

// ArrowLeft is the leftward counterpart of Arrow: "←", or "<-" when glyphs are
// off.
func ArrowLeft() string {
	if currentMode == ModeOff {
		return "<-"
	}
	return "←"
}

// Bar is the edge of a selected row: a quarter block, or "|" when glyphs are
// off.
func Bar() string {
	if currentMode == ModeOff {
		return "|"
	}
	return "▎"
}

// Arrow is the "points to" mark between two names: "→", or "->" when glyphs
// are off.
func Arrow() string {
	if currentMode == ModeOff {
		return "->"
	}
	return "→"
}
