package style

import (
	"image/color"
	"math"
	"regexp"
	"strconv"

	colorful "github.com/lucasb-eyer/go-colorful"
)

// minContrast is the least contrast text keeps against what is behind it.
const minContrast = 4.5

func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		s := float64(v) / 65535
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// Contrast is the WCAG contrast ratio of two colours, from 1 to 21.
func Contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// Readable returns fg, moved toward white or black only as far as it takes to
// be read on bg. It returns fg itself when that already holds, and when either
// colour is not there to measure (mono).
func Readable(fg, bg color.Color) color.Color {
	if fg == nil || bg == nil || Active.Name == "mono" {
		return fg
	}
	from, ok := colorful.MakeColor(fg)
	if !ok || Contrast(fg, bg) >= minContrast {
		return fg
	}
	to := colorful.Color{R: 1, G: 1, B: 1}
	if Contrast(bg, color.Black) > Contrast(bg, color.White) {
		to = colorful.Color{}
	}
	for k := 0.02; k < 1; k += 0.02 {
		c, _ := colorful.MakeColor(from.BlendLab(to, k).Clamped())
		out := color.RGBAModel.Convert(c).(color.RGBA)
		if Contrast(out, bg) >= minContrast {
			return out
		}
	}
	return to
}

var sgrPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var trueFg = regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)`)

// readableSGR lifts every foreground colour in s that cannot be read on bg.
// Text that brings a background of its own, such as a chip, is left alone.
func readableSGR(s string, bg color.Color) string {
	return sgrPattern.ReplaceAllStringFunc(s, func(seq string) string {
		if ownBackground.MatchString(seq) {
			return seq
		}
		return trueFg.ReplaceAllStringFunc(seq, func(m string) string {
			p := trueFg.FindStringSubmatch(m)
			channel := func(i int) uint8 { n, _ := strconv.ParseUint(p[i], 10, 8); return uint8(n) }
			c := color.RGBA{R: channel(1), G: channel(2), B: channel(3), A: 255}
			r, g, b, _ := Readable(c, bg).RGBA()
			return "38;2;" + strconv.Itoa(int(r>>8)) + ";" + strconv.Itoa(int(g>>8)) + ";" + strconv.Itoa(int(b>>8))
		})
	})
}

var ownBackground = regexp.MustCompile(`(?:\[|;)48;`)

// ReadableRows is TintRows for a fill with text on it, such as a selection or a
// field: any colour that would be faint on the fill is lifted until it reads.
func ReadableRows(s string, width int, tint color.Color) string {
	if tint == nil {
		return TintRows(s, width, nil)
	}
	return TintRows(readableSGR(s, tint), width, tint)
}
