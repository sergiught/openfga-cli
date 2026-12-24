package shell

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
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
// Mouse hit-testing and the footer both use it, so a clickable keycap is
// always a visible one.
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

// dropLowestHint removes the lowest-priority hint: the earliest one that is
// neither the exit hint nor "? help".
func dropLowestHint(hints []string) []string {
	for i, h := range hints {
		if h != helpHint && !isExitHint(h) {
			return append(append([]string{}, hints[:i]...), hints[i+1:]...)
		}
	}
	return hints
}

func (s *Shell) renderStatus() string {
	if len(s.actions) > 0 {
		return s.renderStatusActions()
	}
	s.setHeadHints(0)
	left := ""
	if s.status.Mode != "" {
		left = style.Badge(s.status.Mode, style.Primary) + " "
	}
	pos := style.Faint.Render(s.status.Position)
	pw := lipgloss.Width(pos)
	avail := max(s.width-lipgloss.Width(left)-pw-3, 0)
	hints := StatusHints(s.status.Keys)
	render := func(hs []string) (string, []int) {
		var parts []string
		var starts []int
		x := 0
		sep := style.Faint.Render(" · ")
		for i, h := range hs {
			key, desc, _ := strings.Cut(icons.ASCII(h), " ")
			if desc == "" && key == "esc" {
				desc = "back"
			}
			seg := lipgloss.NewStyle().Foreground(style.Muted).Render(key)
			if desc != "" {
				seg += " " + style.Faint.Render(desc)
			}
			if i > 0 {
				x += 3
			}
			starts = append(starts, x)
			x += lipgloss.Width(seg)
			parts = append(parts, seg)
		}
		return strings.Join(parts, sep), starts
	}
	txt, starts := render(hints)
	dropped := false
	for lipgloss.Width(txt) > avail {
		next := dropLowestHint(hints)
		if len(next) == len(hints) {
			break
		}
		hints, dropped = next, true
		txt, starts = render(hints)
	}
	if dropped {
		hints = markMore(hints)
		txt, starts = render(hints)
	}
	if s.status.Left != "" || s.status.Spinner != "" {
		extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
		if room := avail - lipgloss.Width(txt) - 3; room > 4 {
			txt += style.Faint.Render(" · " + ansi.Truncate(extra, room, "…"))
		}
	}
	txt = ansi.Truncate(txt, avail, "…")

	s.statusRow = s.height - 1
	s.keySpans = s.keySpans[:0]
	base := 1 + lipgloss.Width(left)
	for i, h := range hints {
		start := base + starts[i]
		end := base + lipgloss.Width(icons.ASCII(strings.Join(hints[:i+1], " · ")))
		s.keySpans = append(s.keySpans, keySpan{start: start, end: end, hint: h})
	}
	lw := lipgloss.Width(left) + lipgloss.Width(txt)
	gap := max(s.width-1-1-lw-pw, 1)
	return ansi.Truncate(" "+left+txt+strings.Repeat(" ", gap)+pos+" ", s.width, "")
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

// renderStatusActions draws the footer when actions are set: mode chip, the
// actions, then the exit hint and "? help" from Status.Keys on the right, then
// the position. Actions drop from the right, whole pairs, before the exit hint
// or help are touched.
func (s *Shell) renderStatusActions() string {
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
	// buildRight lays out the right-hand block and its per-key column offsets.
	buildRight := func(right []string) (txt string, starts, ends []int) {
		var parts []string
		rx := 0
		for i, h := range right {
			key, desc, _ := strings.Cut(icons.ASCII(h), " ")
			if desc == "" && key == "esc" {
				desc = "back"
			}
			seg := lipgloss.NewStyle().Foreground(style.Muted).Render(key)
			if desc != "" {
				seg += " " + style.Faint.Render(desc)
			}
			if i > 0 {
				rx += 3
			}
			starts = append(starts, rx)
			rx += lipgloss.Width(seg)
			ends = append(ends, rx)
			parts = append(parts, seg)
		}
		return strings.Join(parts, style.Faint.Render(" · ")), starts, ends
	}
	rtxt, rstarts, rends := buildRight(right)
	rw := lipgloss.Width(rtxt)
	// The position is dropped whole, segment by segment from the right, rather
	// than left to be cut mid-word by the final truncation: the narrowest line
	// is the margins, the left chip, one gap, the right block, the two cells
	// before the position and the position itself.
	pos := style.Faint.Render(fitPosition(s.status.Position, s.width-lipgloss.Width(left)-rw-5))
	pw := lipgloss.Width(pos)

	segs := make([]string, len(s.actions))
	widths := make([]int, len(s.actions))
	for i, a := range s.actions {
		key, label := icons.ASCII(a.Key), icons.ASCII(a.Label)
		segs[i] = lipgloss.NewStyle().Foreground(style.Primary).Render(key) + " " +
			lipgloss.NewStyle().Foreground(style.Muted).Render(label)
		widths[i] = lipgloss.Width(key) + 1 + lipgloss.Width(label)
	}
	// 2 margin cells, 2 between actions and the right block, 2 before the position.
	room := s.width - 2 - lipgloss.Width(left) - rw - 2
	if pw > 0 {
		room -= pw + 2
	}
	extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
	ew := 0
	if extra != "" {
		ew = lipgloss.Width(extra)
	}
	// Actions drop first (whole pairs, from the right); then the status text
	// is truncated.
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
		n := len(segs)
		for n > 0 && need(n, ew) > room {
			n--
		}
		return n
	}
	n := fit(ew)
	// Status text comes and goes; what it pushes out for a moment is not dropped.
	s.setHeadHints(fit(0))
	if ew > room {
		extra = ansi.Truncate(extra, max(room, 0), "…")
	}
	if n < len(segs) {
		// Same width as "? help", so rw and every span above stay valid.
		right = markMore(right)
		rtxt, rstarts, rends = buildRight(right)
	}
	if extra != "" {
		extra = style.Faint.Render(extra)
	}

	s.statusRow = s.height - 1
	s.keySpans = s.keySpans[:0]
	base := 1 + lipgloss.Width(left)
	x := base + lipgloss.Width(extra)
	for i := 0; i < n; i++ {
		if i > 0 || extra != "" {
			x += 2
		}
		s.keySpans = append(s.keySpans, keySpan{start: x, end: x + widths[i], hint: s.actions[i].Key + " " + s.actions[i].Label})
		x += widths[i]
	}
	atxt := strings.Join(segs[:n], "  ")
	if extra != "" && n > 0 {
		atxt = extra + "  " + atxt
	} else {
		atxt = extra + atxt
	}

	tail := 1
	if pw > 0 {
		tail = pw + 3
	}
	rbase := s.width - tail - rw
	if pw == 0 {
		rbase = s.width - 1 - rw
	}
	for i, h := range right {
		s.keySpans = append(s.keySpans, keySpan{start: rbase + rstarts[i], end: rbase + rends[i], hint: h})
	}
	gap := max(rbase-base-lipgloss.Width(atxt), 1)
	line := " " + left + atxt + strings.Repeat(" ", gap) + rtxt
	if pw > 0 {
		line += "  " + pos
	}
	return ansi.Truncate(line+" ", s.width, "")
}
