package style

import (
	"image/color"
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/theme"
)

func TestGradientPreservesText(t *testing.T) {
	// lipgloss v2 Style.Render always emits full-fidelity ANSI codes;
	// downsampling happens at the output/writer layer, not here.
	Apply(theme.Default()) // aurora has gradient endpoints
	out := Gradient("ofga")
	stripped := stripANSI(out)
	if stripped != "ofga" {
		t.Errorf("Gradient visible text = %q, want %q", stripped, "ofga")
	}
	if !strings.Contains(out, "\x1b[") {
		t.Error("expected ANSI color codes in gradient output")
	}
}

func TestGradientMonoIsPlain(t *testing.T) {
	Apply(theme.Mono())
	if out := Gradient("ofga"); out != "ofga" {
		t.Errorf("mono Gradient = %q, want plain %q", out, "ofga")
	}
	Apply(theme.Default()) // restore for other tests
}

func TestDotRendersGlyph(t *testing.T) {
	Apply(theme.Default())
	for _, st := range []DotState{DotOnline, DotBusy, DotError, DotOffline} {
		if got := stripANSI(Dot(st)); got != IconDot {
			t.Errorf("Dot(%d) glyph = %q, want %q", st, got, IconDot)
		}
	}
}

func TestSanitizeTerminalRemovesEscapeSequencesAndControls(t *testing.T) {
	got := SanitizeTerminal("safe\x1b]52;c;secret\a\nforged\x1b[31mred\x1b[0m")
	if got != "safeforgedred" {
		t.Fatalf("SanitizeTerminal() = %q", got)
	}
}

// A store or tuple name carrying bidi overrides can render as something other
// than what it is (the Trojan Source class, CVE-2021-42574): the raw bytes say
// one thing, the terminal draws another. Strip the explicit directional
// formatting characters so what is displayed is what was returned.
func TestSanitizeTerminalStripsBidiAndZeroWidth(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"RLO override", "doc\u202egnp.txt", "docgnp.txt"},
		{"LRE/PDF pair", "\u202aadmin\u202c", "admin"},
		{"RLE and LRO", "a\u202bb\u202dc", "abc"},
		{"isolates", "x\u2066y\u2067z\u2068w\u2069", "xyzw"},
		{"zero-width space", "ad\u200bmin", "admin"},
		{"BOM / zero-width no-break space", "\ufeffstore", "store"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeTerminal(tt.in); got != tt.want {
				t.Errorf("SanitizeTerminal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// ZWJ/ZWNJ and the bidi *marks* carry real linguistic meaning — emoji sequences
// and Indic/Persian shaping depend on them — so they survive sanitization.
// Only the explicit override/isolate controls are removed.
func TestSanitizeTerminalKeepsLegitimateJoiners(t *testing.T) {
	for _, in := range []string{
		"\U0001F468\u200d\U0001F469\u200d\U0001F467", // family emoji, ZWJ sequence
		"mi\u200cn", // ZWNJ
		"a\u200eb",  // LRM
		"a\u200fb",  // RLM
	} {
		if got := SanitizeTerminal(in); got != in {
			t.Errorf("SanitizeTerminal(%q) = %q, want it unchanged", in, got)
		}
	}
}

func TestBlend(t *testing.T) {
	Apply(theme.Default())
	if got := Blend(Green, Faintc, 0); got != Green {
		t.Errorf("Blend(a, b, 0) = %v, want a %v", got, Green)
	}
	// Midway blend must not panic and must render as a valid foreground color.
	mid := Blend(Green, Faintc, 0.5)
	if w := lipgloss.Width(lipgloss.NewStyle().Foreground(mid).Render("●")); w != 1 {
		t.Fatalf("blended dot width = %d, want 1", w)
	}
	// Falls back to a when a color can't be converted (e.g. fully transparent).
	if got := Blend(Green, color.Transparent, 0.5); got != Green {
		t.Errorf("Blend with unconvertible b = %v, want fallback a %v", got, Green)
	}
}

func TestChipKeycapPillRender(t *testing.T) {
	if w := lipgloss.Width(Chip("CHECK", Fg, BgHighlight)); w != 7 {
		t.Fatalf("Chip width = %d, want 7 (padded)", w)
	}
	if w := lipgloss.Width(Keycap("q")); w != 3 {
		t.Fatalf("Keycap width = %d, want 3", w)
	}
	if w := lipgloss.Width(GradientPill("ofga")); w != 6 {
		t.Fatalf("GradientPill width = %d, want 6", w)
	}
}

// stripANSI removes CSI sequences for assertion purposes.
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// stripAnsiStr is an alias for stripANSI for test compatibility.
func stripAnsiStr(s string) string {
	return stripANSI(s)
}

func TestVioletMagentaFallbacks(t *testing.T) {
	tm, _ := theme.Get("charm") // has no Violet/Magenta values
	Apply(tm)
	if Violet != tm.Keyword {
		t.Fatal("nil Violet should fall back to Keyword")
	}
	if Magenta != tm.Secondary {
		t.Fatal("nil Magenta should fall back to Secondary")
	}
	Apply(theme.Default())
	if Violet == Keyword {
		t.Fatal("aurora must define its own Violet")
	}
}

func TestGradientPhaseHelpers(t *testing.T) {
	if got := GradientBlockPhase("AB\nCD", 0); got != GradientBlock("AB\nCD") {
		t.Fatal("phase 0 must equal GradientBlock")
	}
	moved := GradientBlockPhase("AB\nCD", 0.25)
	if stripAnsiStr(moved) != "AB\nCD" {
		t.Fatal("phase must not alter content")
	}
	if moved == GradientBlockPhase("AB\nCD", 0) {
		t.Fatal("nonzero phase must change colors under aurora")
	}
}

func TestSectionHeader(t *testing.T) {
	h := SectionHeader("Result", 30)
	if w := lipgloss.Width(h); w != 30 {
		t.Fatalf("header width = %d, want 30", w)
	}
	plain := stripAnsiStr(h)
	if !strings.HasPrefix(plain, "Result ") || !strings.HasSuffix(plain, "─") {
		t.Fatalf("header = %q, want title + rule", plain)
	}
	if tight := stripAnsiStr(SectionHeader("VeryLongSectionTitle", 8)); lipgloss.Width(tight) != 8 {
		t.Fatalf("narrow header width = %d, want 8", lipgloss.Width(tight))
	}
	if w := lipgloss.Width(SectionHeader("abcdefg", 8)); w != 8 {
		t.Fatalf("width-1 title must pad to exact width, got %d", w)
	}
	if SectionHeaderTinted("Result", 30, Green) == h {
		t.Fatal("tinted rule must differ from the default")
	}
}

func TestGradientEndsFallsBackToPrimarySecondary(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	if !SetTheme("charm") {
		t.Fatal("charm theme missing")
	}
	s, e, ok := GradientEnds()
	if !ok || s != Primary || e != Secondary {
		t.Fatalf("GradientEnds = %v %v %v, want Primary Secondary true", s, e, ok)
	}
}

func TestGradientEndsAurora(t *testing.T) {
	Apply(theme.Default())
	s, e, ok := GradientEnds()
	if !ok {
		t.Fatal("aurora must have gradient ends")
	}
	if s != lipgloss.Color(Active.GradStartHex) || e != lipgloss.Color(Active.GradEndHex) {
		t.Fatalf("ends = %v %v, want %s %s", s, e, Active.GradStartHex, Active.GradEndHex)
	}
}

func TestGradientEndsMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	if _, _, ok := GradientEnds(); ok {
		t.Fatal("mono must report ok=false")
	}
	for _, c := range GradientStops(3, 0.3) {
		if c != Primary {
			t.Fatalf("mono stop = %v, want Primary", c)
		}
	}
}

func TestGradientStops(t *testing.T) {
	Apply(theme.Default())
	s, e, _ := GradientEnds()
	stops := GradientStops(5, 0)
	if len(stops) != 5 || stops[0] != Blend(s, e, 0) || stops[4] != Blend(s, e, 1) {
		t.Fatalf("unexpected stops %v", stops)
	}
	if GradientStops(0, 0) != nil {
		t.Fatal("n=0 must be nil")
	}
}

func TestSoftPillWidth(t *testing.T) {
	Apply(theme.Default())
	long := strings.Repeat("x", 40)
	for _, w := range []int{1, 2, 4, 12, 30} {
		for _, txt := range []string{long, "ab", "日本語"} {
			if got := lipgloss.Width(SoftPill(txt, w, 0.3)); got != w {
				t.Errorf("SoftPill(%q, %d) width = %d", txt, w, got)
			}
		}
	}
	if SoftPill("a", 0, 0) != "" {
		t.Error("width 0 must be empty")
	}
}

func TestSoftPillMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	for _, w := range []int{1, 4, 12} {
		if got := lipgloss.Width(SoftPill("Check", w, 0)); got != w {
			t.Errorf("mono width = %d, want %d", got, w)
		}
	}
	if !strings.Contains(stripANSI(SoftPill("Check", 12, 0)), "Check") {
		t.Error("mono pill must contain the label")
	}
}

func TestBreathePhaseZeroMatchesDot(t *testing.T) {
	Apply(theme.Default())
	for _, st := range []DotState{DotOnline, DotBusy, DotError, DotOffline} {
		if Breathe(st, 0) != Dot(st) {
			t.Errorf("state %d: Breathe(0) != Dot", st)
		}
	}
	if Breathe(DotOnline, 0.5) == Dot(DotOnline) {
		t.Error("phase 0.5 must differ")
	}
}

func TestExistingHelpersUnchanged(t *testing.T) {
	Apply(theme.Default())
	if got, want := Chip("a", OnAccent, Primary), "\x1b[48;2;0;250;255m \x1b[m\x1b[1;38;2;4;22;26;48;2;0;250;255ma\x1b[m\x1b[48;2;0;250;255m \x1b[m"; got != want {
		t.Errorf("Chip = %q", got)
	}
	if got, want := Keycap("q"), "\x1b[48;2;30;38;51m \x1b[m\x1b[38;2;136;147;160;48;2;30;38;51mq\x1b[m\x1b[48;2;30;38;51m \x1b[m"; got != want {
		t.Errorf("Keycap = %q", got)
	}
	want := "\x1b[1;38;2;0;250;255mO\x1b[m\x1b[1;38;2;68;251;238mp\x1b[m\x1b[1;38;2;93;251;220me\x1b[m\x1b[1;38;2;110;252;203mn\x1b[m\x1b[1;38;2;122;253;185mF\x1b[m\x1b[1;38;2;132;254;167mG\x1b[m\x1b[1;38;2;139;255;149mA\x1b[m"
	if got := Gradient("OpenFGA"); got != want {
		t.Errorf("Gradient = %q", got)
	}
}

func TestPaintBgCoversEveryCellAndSurvivesResets(t *testing.T) {
	Apply(theme.Default())
	bg := lipgloss.Color("#0B0F14")
	in := "ab " + lipgloss.NewStyle().Foreground(Primary).Render("cd") + " ef\nzz"
	got := PaintBg(in, bg)
	const on = "\x1b[48;2;11;15;20m"
	for i, ln := range strings.Split(got, "\n") {
		if !strings.HasPrefix(ln, on) {
			t.Errorf("line %d does not open with the background: %q", i, ln)
		}
	}
	// The reset after the styled run must be followed by the background again.
	if !strings.Contains(got, "\x1b[m"+on+" ef") {
		t.Errorf("background not restored after a reset: %q", got)
	}
	if stripANSI(got) != stripANSI(in) {
		t.Errorf("PaintBg changed the text: %q", stripANSI(got))
	}
}

func TestPaintBgNoopUnderMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	if got := PaintBg("a\nb", lipgloss.Color("#123456")); got != "a\nb" {
		t.Errorf("mono PaintBg = %q, want untouched", got)
	}
}

func TestGlassRowsPadsEveryLineToWidth(t *testing.T) {
	Apply(theme.Default())
	got := GlassRows("one\ntwo-long", 20)
	for i, ln := range strings.Split(got, "\n") {
		if w := lipgloss.Width(ln); w != 20 {
			t.Errorf("line %d width = %d, want 20", i, w)
		}
	}
	if !strings.Contains(got, "\x1b[48;2;") {
		t.Error("glass rows must carry a background tint")
	}
	Apply(theme.Mono())
	t.Cleanup(func() { Apply(theme.Default()) })
	if strings.Contains(GlassRows("one", 8), "\x1b[") {
		t.Error("mono glass rows must not emit colour")
	}
}

func TestCardHasGradientTitleBarAndFilledBody(t *testing.T) {
	Apply(theme.Default())
	got := Card("Store", "id: 1\nname: demo", 24)
	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3", len(lines))
	}
	for i, ln := range lines {
		if w := lipgloss.Width(ln); w != 24 {
			t.Errorf("line %d width = %d, want 24", i, w)
		}
	}
	if !strings.HasPrefix(stripANSI(lines[0]), " Store") || !strings.Contains(stripANSI(lines[1]), "id: 1") {
		t.Errorf("unexpected card content %q", stripANSI(got))
	}
	// Gradient bar: the first and last header cells have different backgrounds.
	h := CardHeaderStops(24)
	if h[0] == h[23] {
		t.Error("header stops must sweep")
	}
}

func TestCardWrapsLongBodyAndMonoIsPlain(t *testing.T) {
	Apply(theme.Default())
	long := strings.Repeat("x", 60)
	got := Card("T", long, 20)
	for i, ln := range strings.Split(got, "\n") {
		if w := lipgloss.Width(ln); w != 20 {
			t.Errorf("line %d width = %d", i, w)
		}
	}
	if joined := strings.ReplaceAll(strings.ReplaceAll(stripANSI(got), "\n", ""), " ", ""); !strings.Contains(joined, long) {
		t.Error("wrapping must keep every character of the body")
	}
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	got = Card("T", "body", 20)
	if colourSGR.MatchString(got) || !strings.Contains(got, "T") || !strings.Contains(got, "body") {
		t.Errorf("mono card = %q", got)
	}
	if first := strings.SplitN(got, "\n", 2)[0]; !strings.Contains(first, ";4") && !strings.Contains(first, "[4") {
		t.Errorf("mono card title must be underlined in place of the header bar: %q", first)
	}
}

func TestSoftPillTrailKeepsWidthAndBadgeInside(t *testing.T) {
	Apply(theme.Default())
	for _, w := range []int{1, 2, 6, 14, 30} {
		got := SoftPillTrail("Stores", "[3]", w, 0)
		if lipgloss.Width(got) != w {
			t.Errorf("w=%d width = %d", w, lipgloss.Width(got))
		}
	}
	plain := stripANSI(SoftPillTrail("Stores", "12", 20, 0))
	if !strings.HasPrefix(plain, "▎Stores") || !strings.Contains(plain, "12") {
		t.Errorf("pill = %q", plain)
	}
	if !strings.HasSuffix(strings.TrimRight(plain, " "), "12") || strings.HasSuffix(plain, "12") {
		t.Errorf("badge must sit inside the pill with a trailing cell: %q", plain)
	}
}

func TestSoftPillTrailMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	for _, w := range []int{1, 4, 20} {
		if got := lipgloss.Width(SoftPillTrail("Check", "9", w, 0)); got != w {
			t.Errorf("mono width = %d, want %d", got, w)
		}
	}
}

func TestAuroraSurfaces(t *testing.T) {
	Apply(theme.Default())
	if BgBase != lipgloss.Color("#0B0F14") || BgPanel != lipgloss.Color("#070A0E") || OnAccent != lipgloss.Color("#04161A") {
		t.Errorf("aurora surfaces = %v %v %v", BgBase, BgPanel, OnAccent)
	}
	if BgCard == nil || BgCard == BgBase {
		t.Error("BgCard must be a distinct raised surface")
	}
}

func TestSoftPillTrailMonoKeepsEdgeAndText(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	got := stripANSI(SoftPillTrail("Model", "3", 20, 0))
	if !strings.HasPrefix(got, "▎") || !strings.Contains(got, "Model") || !strings.HasSuffix(strings.TrimRight(got, " "), "3") {
		t.Errorf("mono pill = %q, want the ▎ edge, label and badge", got)
	}
	if colourSGR.MatchString(SoftPillTrail("Model", "3", 20, 0)) {
		t.Error("mono pill must carry no colour")
	}
}

// colourSGR matches a colour SGR parameter (not bold, underline or reset).
var colourSGR = regexp.MustCompile(`\x1b\[[0-9;]*(?:^|;|\[)?(?:3[0-8]|4[0-8]|9[0-7]|10[0-7])[;m]`)
