package fga

import (
	"image/color"
	"math"

	"github.com/sergiught/openfga-cli/internal/style"
)

// lineColor moves c toward the text's colour until it stands 3:1 off the
// background, the least a line needs to be seen. A dim blend that is fine on a
// dark background all but vanishes on a light one.
func lineColor(c color.Color) color.Color {
	if c == nil || style.BgBase == nil || style.Fg == nil || style.Active.Name == "mono" {
		return c
	}
	for k := 0.0; k < 1; k += 0.05 {
		if out := style.Blend(c, style.Fg, k); contrast(out, style.BgBase) >= 3 {
			return out
		}
	}
	return style.Fg
}

// contrast is the WCAG contrast ratio of two colours, from 1 to 21.
func contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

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
