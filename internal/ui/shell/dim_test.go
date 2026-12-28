package shell

import (
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

// The hints under a dialog still work, so they have to be readable.
func TestTheHintsUnderADialogCanBeRead(t *testing.T) {
	was, light := style.Active.Name, style.IsLight()
	t.Cleanup(func() { style.SetLight(light); style.SetTheme(was) })

	luminance := func(c color.Color) float64 {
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
	// A foreground set with no background of its own: not the mode's badge.
	fg := regexp.MustCompile(`\x1b\[38;2;(\d+);(\d+);(\d+)m([^\x1b]*)`)
	for _, l := range []bool{false, true} {
		for _, name := range theme.Names() {
			if name == "mono" { // no colours to dim
				continue
			}
			style.SetLight(l)
			require.True(t, style.SetTheme(name))
			s := headedShell(120)
			s.SetStatus(Status{Keys: []string{"y confirm", "n cancel"}})
			s.SetDialog("Sure?", "body")
			rows := strings.Split(s.View(), "\n")
			seqs := fg.FindAllStringSubmatch(rows[len(rows)-1], -1)
			require.NotEmpty(t, seqs, name)
			for _, m := range seqs {
				if strings.TrimSpace(m[4]) == "" {
					continue
				}
				n := func(i int) uint8 { v, _ := strconv.ParseUint(m[i], 10, 8); return uint8(v) }
				a, b := luminance(color.RGBA{R: n(1), G: n(2), B: n(3), A: 255}), luminance(style.BgBase)
				assert.GreaterOrEqual(t, (max(a, b)+0.05)/(min(a, b)+0.05), 3.0, "%s light=%v %q", name, l, m[4])
			}
		}
	}
}
