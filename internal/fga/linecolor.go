package fga

import (
	"image/color"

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
		if out := style.Blend(c, style.Fg, k); style.Contrast(out, style.BgBase) >= 3 {
			return out
		}
	}
	return style.Fg
}
