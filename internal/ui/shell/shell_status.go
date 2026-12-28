package shell

import (
	"slices"
	"strings"
	"unicode"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

const helpHint = "? help"

// moreHint stands in for helpHint when the footer has had to hide hints, so the
// bar says so instead of dropping them silently. It is the same width, so no
// span moves, and "?" still opens the help that lists every key.
const moreHint = "? more"

// isExitHint reports whether a hint is the screen's exit or cancel key (esc, q,
// "esc/q" or ctrl+c), which the footer must never drop.
func isExitHint(h string) bool {
	key, _, _ := strings.Cut(h, " ")
	if key == "ctrl+c" {
		return true
	}
	for _, part := range strings.Split(key, "/") {
		if part == "esc" || part == "q" {
			return true
		}
	}
	return false
}

// markMore swaps "? help" for "? more" in a hint list that has lost hints.
func markMore(hints []string) []string {
	out := append([]string{}, hints...)
	for i, h := range out {
		if h == helpHint {
			out[i] = moreHint
		}
	}
	return out
}

// KeyToken is the key a footer hint such as "a add" or "↵ run" sends when
// pressed, "" when the hint does not name a single key ("↑↓ move",
// "j/k scroll").
func KeyToken(hint string) string {
	key, _, _ := strings.Cut(strings.TrimSpace(hint), " ")
	if rest, ok := strings.CutPrefix(key, "alt+"); ok {
		if t := KeyToken(rest); t != "" {
			return "alt+" + t
		}
		return ""
	}
	switch {
	case key == "↵":
		return "enter"
	// "→ scroll" says there is more that way and is not a key to press.
	case (key == "←" || key == "→") && strings.HasSuffix(hint, "scroll"):
		return ""
	case key == "←":
		return "left"
	case key == "→":
		return "right"
	case key == "⌫":
		return "backspace"
	case key == "ctrl+c/q": // two keys for one thing: the first will do
		return "ctrl+c"
	case key == "esc", key == "tab", key == "shift+tab", key == "space":
		return key
	case strings.HasPrefix(key, "ctrl+") && len(key) == len("ctrl+x"):
		return key
	case len(key) == 1 && unicode.IsPrint(rune(key[0])):
		return key
	}
	return ""
}

// hintView draws one footer hint, pressable when it names a single key.
func (s *Shell) hintView(hint, seg string) string {
	key := KeyToken(hint)
	if key == "" {
		return seg
	}
	id := "key:" + key
	if slices.Contains(s.status.Typing, hint) {
		id = "type:" + key
	}
	return hit.Mark(id, seg)
}

// keyHint is a "key label" hint as the footer writes it.
func (s *Shell) keyHint(hint string) string {
	key, desc, _ := strings.Cut(icons.ASCII(hint), " ")
	if desc == "" && key == "esc" {
		desc = "back"
	}
	seg := lipgloss.NewStyle().Foreground(style.Primary).Render(key)
	if desc != "" {
		seg += " " + lipgloss.NewStyle().Foreground(style.Muted).Render(desc)
	}
	return s.hintView(hint, seg)
}

// joinHints is hints on one row, gap cells apart.
func (s *Shell) joinHints(hints []string, gap int) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = s.keyHint(h)
	}
	return strings.Join(parts, strings.Repeat(" ", gap))
}

// renderFoot is the last row: the command bar and the status row beside it, or
// the command bar alone while it is typed into.
func (s *Shell) renderFoot() string {
	if s.bar.Typing {
		s.setHeadHints(s.actions, 0)
		return s.renderBar()
	}
	status := s.renderStatus(s.StatusWidth())
	if s.bar.Key == "" { // there is no palette
		return status
	}
	return s.renderCorner() + status
}

// fitPosition shortens a footer position text of " · "-separated segments to
// at most max cells by dropping whole segments from the right; it is empty
// when not even the first segment fits.
func fitPosition(pos string, max int) string {
	for lipgloss.Width(pos) > max {
		i := strings.LastIndex(pos, " · ")
		if i < 0 {
			return ""
		}
		pos = pos[:i]
	}
	return pos
}

// footKeys is the actions of the footer, and the hints after them.
func (s *Shell) footKeys() ([]Action, []string) {
	actions, tail := SplitKeys(s.status.Keys)
	if len(s.actions) > 0 {
		actions = s.actions
	}
	return actions, tail
}

// hintsOf is actions as status-style hints.
func hintsOf(as []Action) []string {
	hints := make([]string, len(as))
	for i, a := range as {
		hints[i] = strings.TrimSpace(a.Key + " " + a.Label)
	}
	return hints
}

// renderStatus is the status row, w cells wide: the actions, the exit hint and
// "? help" from the left, then the status text and the position at the far end.
// A short row leaves out the actions that are buttons in the heading, closes up
// the hints, and then drops actions from the right, whole pairs, before the exit
// hint or help are touched.
func (s *Shell) renderStatus(w int) string {
	actions, tail := s.footKeys()
	margin := 2
	if w < 60 {
		margin = 1
	}
	extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
	pos := s.status.Position
	if s.message != "" {
		extra, pos = "", ""
	}
	width := func(hints []string, gap int) int { return lipgloss.Width(s.joinHints(hints, gap)) }

	buttons := s.headButtons()
	actions = slices.DeleteFunc(slices.Clone(actions), func(a Action) bool {
		return slices.Contains(s.saidByButton, a.Label) && s.inHeading(buttons, a)
	})
	held := len(actions) > 0 && !s.inHeading(buttons, actions[0])
	others := slices.DeleteFunc(slices.Clone(actions), func(a Action) bool { return s.inHeading(buttons, a) })
	hints, gap := hintsOf(actions), 3
	for _, try := range [][]string{hints, hintsOf(others)} {
		hints = try
		need := margin + width(slices.Concat(hints, tail), gap) + 1
		for _, end := range []string{extra, pos} {
			if end != "" {
				need += gap + lipgloss.Width(end)
			}
		}
		if need <= w {
			break
		}
		if len(hints) == len(others) {
			gap = 2
		}
	}

	// room is what the exit hint and help leave the others.
	room := w - margin - 1 - width(tail, gap)
	if len(tail) > 0 {
		room -= gap
	}
	// The position is dropped whole, segment by segment from the right, rather
	// than cut mid-word. The first action is the main one: the position gives way
	// rather than push it out. A main action that stands in the heading asks
	// nothing of this row.
	pos = fitPosition(pos, room)
	first := 0
	if held && len(hints) > 0 {
		first = width(hints[:1], gap)
	}
	if pos != "" && first > 0 && first+gap+lipgloss.Width(pos) > room {
		pos = ""
	}
	if pos != "" {
		room -= lipgloss.Width(pos) + gap
	}
	// A status text is left out rather than push the main action out. Its spinner
	// stays if it can, so the row still shows something running.
	fits := func(text string) bool {
		n := lipgloss.Width(text)
		if first > 0 {
			n += gap + first
		}
		return n <= room
	}
	if extra != "" && !fits(extra) {
		extra = s.status.Spinner
		if !fits(extra) {
			extra = ""
		}
	}
	fit := func(room int) int {
		n := len(hints)
		for n > 0 && width(hints[:n], gap) > room {
			n--
		}
		return n
	}
	// Status text comes and goes; what it pushes out for a moment is not dropped.
	s.setHeadHints(others, min(fit(room), len(others)))
	if s.message != "" {
		room -= lipgloss.Width(s.message) + gap
	}
	if extra != "" {
		room -= lipgloss.Width(extra) + gap
	}
	if n := fit(room); n < len(hints) {
		hints, tail = hints[:n], markMore(tail)
	}

	line := strings.Repeat(" ", margin) + s.joinHints(slices.Concat(hints, tail), gap)
	var ends []string
	if extra != "" {
		ends = append(ends, lipgloss.NewStyle().Foreground(style.Muted).Render(extra))
	}
	if pos != "" {
		ends = append(ends, style.Faint.Render(pos))
	}
	if s.message != "" {
		ends = []string{s.message}
	}
	end := strings.Join(ends, strings.Repeat(" ", gap))
	line += strings.Repeat(" ", max(w-margin-lipgloss.Width(line)-lipgloss.Width(end), 1)) + end
	return ansi.Truncate(line+strings.Repeat(" ", max(w-lipgloss.Width(line), 0)), w, "")
}
