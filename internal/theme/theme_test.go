package theme

import (
	"image/color"
	"math"
	"reflect"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuroraRegisteredAndDefault(t *testing.T) {
	a, ok := Get("aurora")
	if !ok {
		t.Fatal(`Get("aurora") not found`)
	}
	if a.GradStartHex != "#43D9E4" || a.GradEndHex != "#86EDA0" {
		t.Errorf("aurora gradient = %q→%q, want #43D9E4→#86EDA0", a.GradStartHex, a.GradEndHex)
	}
	if Default().Name != "aurora" {
		t.Errorf("Default().Name = %q, want aurora", Default().Name)
	}
	found := false
	for _, n := range Names() {
		if n == "aurora" {
			found = true
		}
	}
	if !found {
		t.Error("Names() does not include aurora")
	}
}

func relLuminance(c color.Color) float64 {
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

func contrast(a, b color.Color) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestFaintContrast(t *testing.T) {
	for _, name := range Names() {
		if name == "mono" {
			continue
		}
		th, _ := Get(name)
		surfaces := map[string]color.Color{"BgBase": th.BgBase, "BgPanel": th.BgPanel}
		for sn, bg := range surfaces {
			if bg == nil {
				continue
			}
			if got := contrast(th.FgFaint, bg); got < 4.5 {
				t.Errorf("%s: FgFaint on %s contrast = %.2f, want >= 4.5", name, sn, got)
			}
		}
		if relLuminance(th.FgFaint) >= relLuminance(th.FgSubtle) {
			t.Errorf("%s: FgFaint must stay dimmer than FgSubtle", name)
		}
	}
}

func TestLightVariantsExistForEveryTheme(t *testing.T) {
	for _, name := range Names() {
		if name == "mono" {
			continue
		}
		th, ok := GetVariant(name, true)
		if !ok {
			t.Errorf("%s: no light variant", name)
			continue
		}
		if th.Name != name {
			t.Errorf("%s: light Name = %q, want base name", name, th.Name)
		}
		if relLuminance(th.BgBase) <= 0.5 {
			t.Errorf("%s: light BgBase luminance = %.2f, want > 0.5", name, relLuminance(th.BgBase))
		}
	}
	if _, ok := GetVariant("nope", true); ok {
		t.Error("unknown name must not resolve")
	}
}

func TestLightVariantContrast(t *testing.T) {
	for _, name := range Names() {
		if name == "mono" {
			continue
		}
		th, _ := GetVariant(name, true)
		check := func(label string, fg, bg color.Color, min float64) {
			if got := contrast(fg, bg); got < min {
				t.Errorf("%s: %s contrast = %.2f, want >= %.1f", name, label, got, min)
			}
		}
		for bn, bg := range map[string]color.Color{"BgBase": th.BgBase, "BgPanel": th.BgPanel, "BgRaised": th.BgRaised} {
			check("FgBase on "+bn, th.FgBase, bg, 6.0)
			check("FgSubtle on "+bn, th.FgSubtle, bg, 4.5)
		}
		check("FgFaint on BgBase", th.FgFaint, th.BgBase, 4.5)
		check("FgFaint on BgPanel", th.FgFaint, th.BgPanel, 4.5)
		if contrast(th.FgFaint, th.BgBase) >= contrast(th.FgSubtle, th.BgBase) {
			t.Errorf("%s: FgFaint must be less contrasting than FgSubtle", name)
		}
		accents := map[string]color.Color{
			"Primary": th.Primary, "Secondary": th.Secondary, "Accent": th.Accent, "Keyword": th.Keyword,
			"Violet": th.Violet, "Magenta": th.Magenta, "Orange": th.Orange,
			"Success": th.Success, "Warning": th.Warning, "Error": th.Error, "Info": th.Info,
		}
		for an, c := range accents {
			// These colour words on the page and the panels, so they read
			// as text does.
			check(an+" on BgBase", c, th.BgBase, 4.5)
			check(an+" on BgPanel", c, th.BgPanel, 4.0)
			check(an+" on BgRaised", c, th.BgRaised, 3.0)
		}
		check("OnAccent on Primary", th.OnAccent, th.Primary, 4.5)
		check("OnAccent on Success", th.OnAccent, th.Success, 3.0)
		check("OnAccent on Error", th.OnAccent, th.Error, 3.0)
		for _, h := range []string{th.GradStartHex, th.GradEndHex} {
			if h != "" {
				check("gradient "+h+" on BgBase", col(h), th.BgBase, 4.5)
			}
		}
	}
}

func TestDarkVariantUnchanged(t *testing.T) {
	for _, name := range Names() {
		want, _ := Get(name)
		got, ok := GetVariant(name, false)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: GetVariant(false) differs from Get", name)
		}
	}
}

// Base, panel, raised and highlight are told apart by their fill alone, and
// text stays readable on each. Every step stands out more than the one before:
// lighter on a dark background, darker on a light one.
func TestSurfaces(t *testing.T) {
	for _, name := range Names() {
		if name == "mono" {
			continue
		}
		for variant, light := range map[string]bool{"dark": false, "light": true} {
			t.Run(name+"/"+variant, func(t *testing.T) {
				th, ok := GetVariant(name, light)
				require.True(t, ok)
				violet := th.Violet
				if violet == nil {
					violet = th.Keyword
				}
				surfaces := []struct {
					name  string
					bg    color.Color
					muted float64
				}{
					{"BgBase", th.BgBase, 4.5},
					{"BgPanel", th.BgPanel, 4.5},
					{"BgRaised", th.BgRaised, 3},
					{"BgHighlight", th.BgHighlight, 3},
				}
				require.NotNil(t, th.BgOverlay)
				prev := surfaces[0]
				for i, s := range surfaces {
					require.NotNil(t, s.bg, s.name)
					assert.GreaterOrEqual(t, contrast(th.FgBase, s.bg), 7.0, "FgBase on %s", s.name)
					assert.GreaterOrEqual(t, contrast(th.FgSubtle, s.bg), s.muted, "FgSubtle on %s", s.name)
					if i == 0 {
						continue
					}
					assert.GreaterOrEqual(t, contrast(s.bg, prev.bg), 1.04, "%s against %s", s.name, prev.name)
					if light {
						assert.Less(t, relLuminance(s.bg), relLuminance(prev.bg), "%s is darker than %s", s.name, prev.name)
					} else {
						assert.Greater(t, relLuminance(s.bg), relLuminance(prev.bg), "%s is lighter than %s", s.name, prev.name)
					}
					prev = s
				}
				// A 256-colour terminal rounds each fill to its palette.
				seen := map[ansi.IndexedColor]string{}
				for _, s := range surfaces {
					i := ansi.Convert256(s.bg)
					assert.Empty(t, seen[i], "%s and %s are both colour %d of 256", seen[i], s.name, i)
					seen[i] = s.name
				}
				for an, c := range map[string]color.Color{"Primary": th.Primary, "Violet": violet, "Error": th.Error} {
					assert.GreaterOrEqual(t, contrast(th.OnAccent, c), 4.5, "OnAccent on %s", an)
				}
			})
		}
	}
}
