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

// maxStatusHints caps the footer's keycaps so the bar stays calm.
const maxStatusHints = 3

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

// StatusHints is the subset of keys the footer actually shows: the first two
// and the last (conventionally "? help"), plus the screen's exit hint (esc or
// q) when it would otherwise be dropped, which can make four. With no
// "? help" (a field has the keys) the exit hint stands in for the last one.
func StatusHints(keys []string) []string {
	if len(keys) <= maxStatusHints {
		return keys
	}
	exit := -1
	for i, k := range keys {
		if isExitHint(k) {
			exit = i
			break
		}
	}
	tail := len(keys) - 1
	if keys[tail] != helpHint && exit >= 2 {
		tail = exit
	}
	out := []string{keys[0], keys[1]}
	if exit >= 2 && exit != tail {
		out = append(out, keys[exit])
	}
	return append(out, keys[tail])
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

// dropLastHint removes the rightmost hint that is neither the exit hint nor
// "? help".
func dropLastHint(hints []string) []string {
	for i := len(hints) - 1; i >= 0; i-- {
		if h := hints[i]; h != helpHint && h != moreHint && !isExitHint(h) {
			return append(append([]string{}, hints[:i]...), hints[i+1:]...)
		}
	}
	return hints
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
	seg := lipgloss.NewStyle().Foreground(style.Muted).Render(key)
	if desc != "" {
		seg += " " + style.Faint.Render(desc)
	}
	return s.hintView(hint, seg)
}

func (s *Shell) joinHints(hints []string) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = s.keyHint(h)
	}
	return strings.Join(parts, style.Faint.Render(" · "))
}

// renderFoot is the command bar over the status row, or the one row they share
// on a short terminal.
func (s *Shell) renderFoot() string {
	if s.height >= shortHeight {
		return s.renderBar() + "\n" + s.renderStatus(s.width)
	}
	if s.bar.Typing {
		s.setHeadHints(s.actions, 0)
		return s.renderBar()
	}
	short := s.renderShortBar()
	return short + s.renderStatus(max(s.width-lipgloss.Width(short), 0))
}

// renderStatus is the status row, w cells wide: the mode chip, the progress and
// position, then the hints.
func (s *Shell) renderStatus(w int) string {
	if len(s.actions) > 0 {
		return s.renderStatusActions(w)
	}
	s.setHeadHints(s.actions, 0)
	left := ""
	if s.status.Mode != "" {
		left = style.Badge(s.status.Mode, style.Primary) + " "
	}
	pos := style.Faint.Render(s.status.Position)
	pw := lipgloss.Width(pos)
	if pw > 0 {
		pw += 2
	}
	avail := max(w-lipgloss.Width(left)-pw-2, 0)
	hints := StatusHints(s.status.Keys)
	width := func(hs []string) int { return lipgloss.Width(s.joinHints(hs)) }
	if width(hints) > avail {
		for width(hints) > avail {
			next := dropLastHint(hints)
			if len(next) == len(hints) {
				break
			}
			hints = next
		}
		hints = markMore(hints)
	}
	// Help stands at the far end.
	help := ""
	if n := len(hints); n > 0 && (hints[n-1] == helpHint || hints[n-1] == moreHint) {
		help, hints = s.keyHint(hints[n-1]), hints[:n-1]
	}
	hw := lipgloss.Width(help)
	if hw > 0 {
		hw += 2
	}
	txt := s.joinHints(hints)
	extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
	if extra != "" {
		switch room := avail - hw - lipgloss.Width(txt) - 2; {
		case room > 4:
			extra = style.Faint.Render(ansi.Truncate(extra, room, "…")) + "  "
		case s.status.Spinner != "" && room >= lipgloss.Width(s.status.Spinner):
			extra = style.Faint.Render(s.status.Spinner) + "  "
		default:
			extra = ""
		}
	}
	if pw > 0 {
		pos += "  "
	}
	line := " " + left + extra + pos + ansi.Truncate(txt, max(avail-hw, 0), "…")
	if help != "" {
		line += strings.Repeat(" ", max(w-1-lipgloss.Width(line)-lipgloss.Width(help), 1)) + help
	}
	return ansi.Truncate(line+strings.Repeat(" ", max(w-lipgloss.Width(line), 0)), w, "")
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

// renderStatusActions draws the footer when actions are set: mode chip,
// status text, position and the actions the heading has no button for, then the exit hint and "? help" from
// Status.Keys on the right. Actions drop from the right, whole pairs, before
// the exit hint or help are touched.
func (s *Shell) renderStatusActions(w int) string {
	left := ""
	if s.status.Mode != "" {
		left = style.Badge(s.status.Mode, style.Primary) + " "
	}
	var right []string
	for _, k := range s.status.Keys {
		if isExitHint(k) {
			right = append(right, k)
			break
		}
	}
	for _, k := range s.status.Keys {
		if k == helpHint {
			right = append(right, k)
			break
		}
	}
	rw := lipgloss.Width(s.joinHints(right))
	// The position is dropped whole, segment by segment from the right, rather
	// than left to be cut mid-word by the final truncation.
	pos := style.Faint.Render(fitPosition(s.status.Position, w-lipgloss.Width(left)-rw-5))
	pw := lipgloss.Width(pos)

	buttons := s.headButtons()
	actions := slices.DeleteFunc(slices.Clone(s.actions), func(a Action) bool { return s.inHeading(buttons, a) })
	segs := make([]string, len(actions))
	widths := make([]int, len(actions))
	for i, a := range actions {
		key, label := icons.ASCII(a.Key), icons.ASCII(a.Label)
		segs[i] = s.hintView(a.Key+" "+a.Label, lipgloss.NewStyle().Foreground(style.Primary).Render(key)+" "+
			lipgloss.NewStyle().Foreground(style.Muted).Render(label))
		widths[i] = lipgloss.Width(key) + 1 + lipgloss.Width(label)
	}
	// 2 margin cells, 2 between actions and the right block, 2 after the position.
	room := w - 2 - lipgloss.Width(left) - rw - 2
	if pw > 0 {
		room -= pw + 2
	}
	// The first action is the main one. The position gives way rather than push
	// it out, and then it stands alone. A main action that stands in the heading
	// asks nothing of this row.
	most := len(segs)
	held := most > 0 && !s.inHeading(buttons, s.actions[0])
	if pw > 0 && held && widths[0] > room {
		room += pw + 2
		pos, pw, most = "", 0, 1
	}
	extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
	ew := lipgloss.Width(extra)
	// A status text is left out rather than push the main action out. Its
	// spinner stays if it can, so the row still shows something running.
	fits := func(ew int) bool { return !held && ew <= room || held && ew+2+widths[0] <= room }
	if ew > 0 && !fits(ew) {
		extra = s.status.Spinner
		if ew = lipgloss.Width(extra); !fits(ew) {
			extra, ew = "", 0
		}
	}
	// Actions drop from the right, whole pairs, to make room for the status text.
	need := func(n, ew int) int {
		w := ew
		for i := 0; i < n; i++ {
			if i > 0 || ew > 0 {
				w += 2
			}
			w += widths[i]
		}
		return w
	}
	fit := func(ew int) int {
		n := most
		for n > 0 && need(n, ew) > room {
			n--
		}
		return n
	}
	n := fit(ew)
	// Status text comes and goes; what it pushes out for a moment is not dropped.
	s.setHeadHints(actions, fit(0))
	if n < len(segs) {
		right = markMore(right)
	}
	var parts []string
	if extra != "" {
		parts = append(parts, style.Faint.Render(extra))
	}
	if pw > 0 {
		parts = append(parts, pos)
	}
	parts = append(parts, segs[:n]...)
	line := " " + left + strings.Join(parts, "  ")
	rtxt := s.joinHints(right)
	line += strings.Repeat(" ", max(w-1-lipgloss.Width(line)-lipgloss.Width(rtxt), 1)) + rtxt
	return ansi.Truncate(line+" ", w, "")
}
