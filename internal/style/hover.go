package style

import (
	"fmt"
	"strconv"
	"strings"

	"image/color"

	lipgloss "charm.land/lipgloss/v2"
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
	seq, _, _ := strings.Cut(lipgloss.NewStyle().Background(Blend(from, Fg, hoverMix)).Render("x"), "x")
	return strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
}
