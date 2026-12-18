package theme

import (
	"image/color"
	"math"
	"testing"
)

func TestAuroraRegisteredAndDefault(t *testing.T) {
	a, ok := Get("aurora")
	if !ok {
		t.Fatal(`Get("aurora") not found`)
	}
	if a.GradStartHex != "#00FAFF" || a.GradEndHex != "#8BFF95" {
		t.Errorf("aurora gradient = %q→%q, want #00FAFF→#8BFF95", a.GradStartHex, a.GradEndHex)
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
