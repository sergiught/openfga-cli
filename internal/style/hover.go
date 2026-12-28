package style

import (
	"fmt"
	"strconv"
	"strings"

	"image/color"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// hoverMix is how far a background moves towards the text colour under the
// pointer.
const hoverMix = 0.11

// HoverPaint lights up part, a piece of a finished line, as the thing under the
// pointer: every background gets a shade nearer to the text colour. before is
// the line up to it, whose background goes on after it. Mono underlines.
func HoverPaint(before, part string) string {
	if Active.Name == "mono" {
		return "\x1b[4m" + rewriteSGR(part, func(params string) string {
			for p := range strings.SplitSeq(params, ";") {
				if p == "" || p == "0" || p == "24" {
					return "\x1b[" + params + "m\x1b[4m"
				}
			}
			return "\x1b[" + params + "m"
		}) + "\x1b[24m"
	}
	bg := ""
	track := func(params string) string {
		bg = nextBackground(bg, params)
		return "\x1b[" + params + "m"
	}
	rewriteSGR(before, track)
	painted := "\x1b[" + litBackground(bg) + "m" + rewriteSGR(part, func(params string) string {
		was := bg
		seq := track(params)
		if bg == was && !resetsBackground(params) {
			return seq
		}
		return seq + "\x1b[" + litBackground(bg) + "m"
	})
	if bg == "" {
		return painted + "\x1b[49m"
	}
	return painted + "\x1b[" + bg + "m"
}

// rewriteSGR passes the parameters of each colour sequence in s through fn.
func rewriteSGR(s string, fn func(params string) string) string {
	var b strings.Builder
	b.Grow(len(s) + 64)
	for {
		at := strings.Index(s, "\x1b[")
		if at < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:at])
		seq, final, n := scanEscape(s[at:])
		if final == 'm' {
			b.WriteString(fn(seq[2 : len(seq)-1]))
		} else {
			b.WriteString(s[at : at+n])
		}
		s = s[at+n:]
	}
}

// nextBackground is the background in force after an SGR sequence, as its own
// parameters; "" is the terminal's.
func nextBackground(bg, params string) string {
	p := strings.Split(params, ";")
	for i := 0; i < len(p); i++ {
		n, _ := strconv.Atoi(p[i])
		switch {
		case n == 0 || n == 49:
			bg = ""
		case n == 38 || n == 48:
			size := 0
			if i+1 < len(p) {
				size = map[string]int{"2": 5, "5": 3}[p[i+1]]
			}
			if size == 0 || i+size > len(p) {
				return bg
			}
			if n == 48 {
				bg = strings.Join(p[i:i+size], ";")
			}
			i += size - 1
		case n >= 40 && n <= 47, n >= 100 && n <= 107:
			bg = p[i]
		}
	}
	return bg
}

// resetsBackground reports whether a sequence clears the background, even one
// that was clear already.
func resetsBackground(params string) bool { return nextBackground("x", params) != "x" }

func litBackground(bg string) string {
	from := BgBase
	var r, g, b uint8
	if n, _ := fmt.Sscanf(bg, "48;2;%d;%d;%d", &r, &g, &b); n == 3 {
		from = color.RGBA{R: r, G: g, B: b, A: 0xff}
	}
	return sgrParams(lipgloss.NewStyle().Background(Blend(from, Fg, hoverMix)))
}

// How far the text and the backgrounds behind a dialog move towards the base.
const (
	recedeText = 0.68
	recedeBack = 0.60
)

// Recede is view as it stands behind a dialog that is p of the way open: every
// colour a good way towards the base, bold and all else as it was. Mono, which
// has no colours to move, goes faint.
func Recede(view string, p float64) string {
	if Active.Name == "mono" {
		return lipgloss.NewStyle().Foreground(Faintc).Render(ansi.Strip(view))
	}
	at := func(share float64) float64 { return share * min(max(p, 0), 1) }
	seen := map[string]string{} // a screen has few colours and many cells
	plain := sgrParams(lipgloss.NewStyle().Foreground(Blend(Fg, BgBase, at(recedeText))))
	shift := func(params string) string {
		if was, ok := seen[params]; ok {
			return was
		}
		out := recedeSGR(params, plain, at(recedeText), at(recedeBack))
		seen[params] = out
		return out
	}
	lines := strings.Split(view, "\n")
	for i, line := range lines {
		lines[i] = "\x1b[" + plain + "m" + rewriteSGR(line, shift) + "\x1b[m"
	}
	return strings.Join(lines, "\n")
}

// recedeSGR is one sequence with its colours moved, and the text colour plain
// where it goes back to the terminal's.
func recedeSGR(params, plain string, text, back float64) string {
	p := strings.Split(params, ";")
	out := make([]string, 0, len(p)+5)
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case "38", "48":
			if i+4 < len(p) && p[i+1] == "2" {
				var c [3]uint8
				for j := range c {
					n, err := strconv.ParseUint(p[i+2+j], 10, 8)
					if err != nil {
						return "\x1b[" + params + "m" // not a colour: leave it
					}
					c[j] = uint8(n)
				}
				from := color.RGBA{R: c[0], G: c[1], B: c[2], A: 0xff}
				if p[i] == "38" {
					out = append(out, sgrParams(lipgloss.NewStyle().Foreground(Blend(from, BgBase, text))))
				} else {
					out = append(out, sgrParams(lipgloss.NewStyle().Background(Blend(from, BgBase, back))))
				}
				i += 4
				continue
			}
		case "", "0":
			out = append(out, "0", plain)
			continue
		case "39":
			out = append(out, plain)
			continue
		}
		out = append(out, p[i])
	}
	return "\x1b[" + strings.Join(out, ";") + "m"
}

// sgrParams is what st sets, as the parameters of one sequence.
func sgrParams(st lipgloss.Style) string {
	seq, _, _ := strings.Cut(st.Render("x"), "x")
	return strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
}
