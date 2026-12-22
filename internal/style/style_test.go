package style

import (
	"image/color"
	"math"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style/styletest"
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

func TestGlassRowsPadsEveryLineToWidth(t *testing.T) {
	Apply(theme.Default())
	got := GlassRows("one\ntwo-long", 20)
	for i, ln := range strings.Split(got, "\n") {
		if w := lipgloss.Width(ln); w != 20 {
			t.Errorf("line %d width = %d, want 20", i, w)
		}
	}
	if strings.Contains(got, "\x1b[48;") {
		t.Error("notebook rows are flat: no background tint")
	}
	Apply(theme.Mono())
	t.Cleanup(func() { Apply(theme.Default()) })
	if strings.Contains(GlassRows("one", 8), "\x1b[") {
		t.Error("mono glass rows must not emit colour")
	}
}

func TestTintRowsFillsEveryCellAndSurvivesResets(t *testing.T) {
	Apply(theme.Default())
	bg := SelectionTint(true)
	red := lipgloss.NewStyle().Foreground(Red).Render("ab")
	got := TintRows(red+" cd\n"+red, 8, bg)
	lines := strings.Split(got, "\n")
	cv := lipgloss.NewCanvas(8, len(lines))
	cv.Compose(lipgloss.NewLayer(got))
	wr, wg, wb, _ := bg.RGBA()
	for y := range lines {
		if w := lipgloss.Width(lines[y]); w != 8 {
			t.Errorf("line %d width = %d, want 8", y, w)
		}
		for x := range 8 {
			c := cv.CellAt(x, y).Style.Bg
			if c == nil {
				t.Fatalf("cell %d,%d has no fill: %q", x, y, lines[y])
			}
			if r, g, b, _ := c.RGBA(); r != wr || g != wg || b != wb {
				t.Fatalf("cell %d,%d has another fill: %q", x, y, lines[y])
			}
		}
	}
	if fg := cv.CellAt(0, 0).Style.Fg; fg == nil {
		t.Error("the row lost its own colour")
	}
	if got := TintRows("one", 8, nil); got != "one     " {
		t.Errorf("a nil fill only pads, got %q", got)
	}
}

func TestSelectionTintIsNilUnderMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Default())
	if SelectionTint(true) == nil || SelectionTint(false) == nil {
		t.Fatal("colour themes tint the selected row")
	}
	Apply(theme.Mono())
	if SelectionTint(true) != nil || SelectionTint(false) != nil {
		t.Error("mono has no tint")
	}
}

func TestCardIsUnboxedWithATitleAndARule(t *testing.T) {
	Apply(theme.Default())
	got := Card("Store", "id: 1\nname: demo", 24)
	lines := strings.Split(stripANSI(got), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4 (title, rule, 2 body rows)", len(lines))
	}
	if lines[0] != "Store" || lines[1] != strings.Repeat("─", 24) {
		t.Errorf("want a title line then a 24-cell rule, got %q / %q", lines[0], lines[1])
	}
	if lines[2] != "id: 1" || lines[3] != "name: demo" {
		t.Errorf("unexpected body %q", lines[2:])
	}
	if strings.ContainsAny(stripANSI(got), "╭╮╰╯│") {
		t.Errorf("the card must have no border runes: %q", stripANSI(got))
	}
	if first := strings.SplitN(got, "\n", 2)[0]; !strings.HasPrefix(first, "\x1b[1m") && !strings.HasPrefix(first, "\x1b[1;") {
		t.Error("the title line must be bold")
	}
	if strings.Contains(got, "\x1b[48;") {
		t.Error("the card body is unfilled in the notebook look")
	}
}

// A focused card's title and rule carry the primary accent; an unfocused one
// keeps a plain title over a Subtle rule.
func TestCardFocusedIsPrimaryAndCardIsGrey(t *testing.T) {
	Apply(theme.Default())
	got := strings.Split(CardFocused("Tuple", "user: anne", 12), "\n")
	if want := lipgloss.NewStyle().Bold(true).Foreground(Primary).Render("Tuple"); got[0] != want {
		t.Errorf("focused title = %q, want %q", got[0], want)
	}
	if want := lipgloss.NewStyle().Foreground(Primary).Render(strings.Repeat("─", 12)); got[1] != want {
		t.Errorf("focused rule = %q, want %q", got[1], want)
	}
	got = strings.Split(Card("Tuple", "user: anne", 12), "\n")
	if want := lipgloss.NewStyle().Bold(true).Render("Tuple"); got[0] != want {
		t.Errorf("unfocused title = %q, want %q", got[0], want)
	}
	if want := lipgloss.NewStyle().Foreground(Subtle).Render(strings.Repeat("─", 12)); got[1] != want {
		t.Errorf("unfocused rule = %q, want %q", got[1], want)
	}
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	if c := CardFocused("T", "body", 12); styletest.ColourSGR.MatchString(c) {
		t.Errorf("mono focused card must not colour: %q", c)
	}
}

func TestCardWrapsLongBodyAndMonoIsPlain(t *testing.T) {
	Apply(theme.Default())
	long := strings.Repeat("x", 60)
	got := Card("T", long, 20)
	var body strings.Builder
	lines := strings.Split(stripANSI(got), "\n")
	for i, ln := range lines[2:] {
		if w := lipgloss.Width(ln); w > 20 {
			t.Errorf("body line %d width = %d", i, w)
		}
		body.WriteString(ln)
	}
	if body.String() != long {
		t.Errorf("wrapping must keep every character of the body, got %q", body.String())
	}
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	got = Card("T", "body", 20)
	if styletest.ColourSGR.MatchString(got) || !strings.Contains(got, "T") || !strings.Contains(got, "body") {
		t.Errorf("mono card = %q", got)
	}
	first := strings.SplitN(got, "\n", 2)[0]
	if !strings.Contains(first, "\x1b[1m") {
		t.Errorf("mono card title should be bold: %q", first)
	}
}

func TestAuroraSurfaces(t *testing.T) {
	Apply(theme.Default())
	if BgBase != lipgloss.Color("#0B0F14") || BgPanel != lipgloss.Color("#070A0E") || OnAccent != lipgloss.Color("#04161A") {
		t.Errorf("aurora surfaces = %v %v %v", BgBase, BgPanel, OnAccent)
	}
}

// Orange is the third accent (the model pill): every colour theme defines its
// own, a theme without one falls back to Warning (Amber), and mono has none.
func TestOrangeIsPerThemeWithWarningFallback(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	if !SetTheme("aurora") || Orange == Amber {
		t.Fatalf("aurora must define its own orange, got %v (warning %v)", Orange, Amber)
	}
	aurora := Orange
	if !SetTheme("dracula") || Orange == aurora {
		t.Fatalf("dracula's orange must come from its theme, got %v", Orange)
	}
	for _, name := range theme.Names() {
		if name == "mono" {
			continue
		}
		if !SetTheme(name) || Orange == Amber {
			t.Errorf("theme %s must define its own orange, got %v (warning %v)", name, Orange, Amber)
		}
	}
	th := theme.Default()
	th.Orange = nil
	Apply(th)
	if Orange != Amber {
		t.Fatalf("nil Orange must fall back to Amber, got %v", Orange)
	}
	if !SetTheme("mono") {
		t.Fatal("mono theme missing")
	}
	if _, isNone := Orange.(lipgloss.NoColor); !isNone {
		t.Fatalf("mono Orange must be NoColor, got %v", Orange)
	}
}

// A long identifier wraps after a separator (/ # @ :), not in the middle of a
// word: "organization" must never be cut as "organizat" / "ion".
func TestCardWrapsAtWordBoundaries(t *testing.T) {
	out := ansi.Strip(Card("Tuple", "repo:openfga/openfga#owner@organization:openfga", 22))
	lines := strings.Split(out, "\n")
	body := lines[2:]
	for i, l := range body[:len(body)-1] {
		l = strings.TrimSpace(l)
		if !strings.ContainsAny(l[len(l)-1:], "/#@:,") {
			t.Fatalf("line %d ends mid-word (%q):\n%s", i, l, out)
		}
	}
}

// Connected is the connection pill's green. It must read as a different green
// from the profile pill (Secondary) in every colour theme, a theme without one
// falls back to Success, and mono has none.
func TestConnectedIsClearlyNotSecondary(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	rgb := func(c color.Color) (float64, float64, float64) {
		r, g, b, _ := c.RGBA()
		return float64(r >> 8), float64(g >> 8), float64(b >> 8)
	}
	for _, name := range theme.Names() {
		if name == "mono" {
			continue
		}
		if !SetTheme(name) {
			t.Fatalf("theme %s missing", name)
		}
		r1, g1, b1 := rgb(Connected)
		r2, g2, b2 := rgb(Secondary)
		if d := math.Abs(r1-r2) + math.Abs(g1-g2) + math.Abs(b1-b2); d < 40 {
			t.Errorf("theme %s: connected %v is too close to secondary %v (distance %v)", name, Connected, Secondary, d)
		}
	}
	th := theme.Default()
	th.Connected = nil
	Apply(th)
	if Connected != Green {
		t.Fatalf("nil Connected must fall back to Success, got %v", Connected)
	}
	SetTheme("mono")
	if _, isNone := Connected.(lipgloss.NoColor); !isNone {
		t.Fatalf("mono Connected must be NoColor, got %v", Connected)
	}
}

func TestSetThemeUsesAppearance(t *testing.T) {
	t.Cleanup(func() { SetLight(false); Apply(theme.Default()) })
	for _, name := range []string{"aurora", "gruvbox"} {
		dark, _ := theme.GetVariant(name, false)
		light, _ := theme.GetVariant(name, true)
		SetLight(true)
		if !IsLight() {
			t.Fatal("IsLight should be true after SetLight(true)")
		}
		SetTheme(name)
		if !sameColor(BgBase, light.BgBase) {
			t.Errorf("%s with light set: BgBase is not the light variant's", name)
		}
		SetLight(false)
		SetTheme(name)
		if !sameColor(BgBase, dark.BgBase) {
			t.Errorf("%s with light cleared: BgBase is not the dark variant's", name)
		}
	}
}

func sameColor(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func TestViewBackgroundIsNilUnderMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	if c := ViewBackground(); c != nil {
		t.Errorf("mono ViewBackground = %v, want nil (no painted terminal background)", c)
	}
	Apply(theme.Default())
	if c := ViewBackground(); c == nil {
		t.Error("coloured theme ViewBackground = nil, want the base background")
	}
}
