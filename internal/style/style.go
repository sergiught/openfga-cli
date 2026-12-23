// Package style centralizes the lipgloss palette and reusable styles. All
// values are derived from the active theme.Theme and can be swapped at runtime
// via Apply — this is what powers live theme switching in the TUI. Existing
// callers reference the package-level vars directly; Apply reassigns them.
package style

import (
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	colorful "github.com/lucasb-eyer/go-colorful"

	"github.com/sergiught/openfga-cli/internal/theme"
)

// Icons used across the CLI and TUI (Crush-inspired).
const (
	IconCheck    = "✓"
	IconCross    = "✗"
	IconBullet   = "•"
	IconArrow    = "→"
	IconCaret    = "❯"
	IconDot      = "●"
	IconCircle   = "○"
	IconStore    = "▣"
	IconModel    = "◈"
	IconTuple    = "≡"
	IconChange   = "⇅"
	IconQuery    = "?"
	IconAssert   = "✦"
	IconGear     = "✱"
	IconSpark    = "✦"
	EdgeDirect   = "←"
	EdgeComputed = "="
	EdgeTTU      = "⇡"
)

// Active is the currently applied theme.
var Active = theme.Default()

// Colors (reassigned by Apply).
var (
	Primary   color.Color
	Secondary color.Color
	Accent    color.Color
	Keyword   color.Color
	Violet    color.Color // second accent: mode chips, dialog borders/titles
	Magenta   color.Color // second accent: selection + palette highlights
	Orange    color.Color // third accent: the model pill
	Connected color.Color // the connection pill's green, distinct from Secondary

	// The three parts of a tuple, wherever one is drawn.
	TupleUser, TupleRelation, TupleObject color.Color

	Fg          color.Color
	Muted       color.Color
	Faintc      color.Color
	BgBase      color.Color
	BgPanel     color.Color // sidebar column
	BgRaised    color.Color // main pane, cards (old BgPanel call sites move here)
	BgHighlight color.Color // chips, badges, keycaps
	BgOverlay   color.Color // dialog scrim/shadow
	Subtle      color.Color
	Green       color.Color
	Amber       color.Color
	Red         color.Color
	Info        color.Color
	OnAccent    color.Color

	// Back-compat aliases kept for existing call sites.
	Indigo color.Color // == Secondary
	Pink   color.Color // == Keyword
	Cyan   color.Color // == Accent
)

// Styles (reassigned by Apply).
var (
	Title    lipgloss.Style
	Heading  lipgloss.Style
	Subtitle lipgloss.Style
	Key      lipgloss.Style
	Value    lipgloss.Style
	Faint    lipgloss.Style
	Bold     lipgloss.Style
	Success  lipgloss.Style
	Failure  lipgloss.Style
	Warn     lipgloss.Style

	AllowedBadge lipgloss.Style
	DeniedBadge  lipgloss.Style
	TableHeader  lipgloss.Style
	Panel        lipgloss.Style
	ActivePanel  lipgloss.Style
)

func init() { Apply(theme.Default()) }

// Apply rebuilds every color and style from the given theme.
func Apply(t theme.Theme) {
	Active = t

	Primary, Secondary, Accent, Keyword = t.Primary, t.Secondary, t.Accent, t.Keyword
	Fg, Muted, Faintc = t.FgBase, t.FgSubtle, t.FgFaint
	BgBase, BgRaised, Subtle = t.BgBase, t.BgRaised, t.Separator
	BgPanel, BgHighlight, BgOverlay = t.BgPanel, t.BgHighlight, t.BgOverlay
	if BgPanel == nil {
		BgPanel = t.BgBase
	}
	if BgHighlight == nil {
		BgHighlight = t.BgRaised
	}
	if BgOverlay == nil {
		BgOverlay = t.BgBase
	}
	Green, Amber, Red, Info = t.Success, t.Warning, t.Error, t.Info
	OnAccent = t.OnAccent

	Violet, Magenta = t.Violet, t.Magenta
	if Violet == nil {
		Violet = t.Keyword
	}
	if Magenta == nil {
		Magenta = t.Secondary
	}

	// Some light themes use one colour for both Primary and Violet.
	TupleUser, TupleRelation, TupleObject = Primary, Fg, Violet
	if TupleObject == TupleUser {
		TupleObject = Keyword
	}

	Orange = t.Orange
	if Orange == nil {
		Orange = t.Warning
	}

	Connected = t.Connected
	if Connected == nil {
		Connected = t.Success
	}

	Indigo, Pink, Cyan = Secondary, Keyword, Accent

	Title = lipgloss.NewStyle().Bold(true).Foreground(Primary)
	Heading = lipgloss.NewStyle().Bold(true).Foreground(Secondary)
	Subtitle = lipgloss.NewStyle().Foreground(Muted)
	Key = lipgloss.NewStyle().Foreground(Accent)
	Value = lipgloss.NewStyle().Foreground(Fg)
	Faint = lipgloss.NewStyle().Foreground(Faintc)
	Bold = lipgloss.NewStyle().Bold(true).Foreground(Fg)
	Success = lipgloss.NewStyle().Bold(true).Foreground(Green)
	Failure = lipgloss.NewStyle().Bold(true).Foreground(Red)
	Warn = lipgloss.NewStyle().Foreground(Amber)

	AllowedBadge = lipgloss.NewStyle().Bold(true).Foreground(OnAccent).Background(Green).Padding(0, 1)
	DeniedBadge = lipgloss.NewStyle().Bold(true).Foreground(OnAccent).Background(Red).Padding(0, 1)
	TableHeader = lipgloss.NewStyle().Bold(true).Foreground(Primary)
	Panel = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Subtle).Padding(0, 1)
	ActivePanel = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Primary).Padding(0, 1)
}

// light records whether themes resolve to their light variant. It is set once
// at startup from the appearance setting, so later SetTheme calls (the config
// theme command, the playground palette preview) keep it.
var light bool

// SetLight selects light (true) or dark (false) theme variants for SetTheme.
func SetLight(l bool) { light = l }

// IsLight reports whether SetTheme resolves light variants.
func IsLight() bool { return light }

// SetTheme applies a theme by name in the current appearance; returns false if
// unknown.
func SetTheme(name string) bool {
	t, ok := theme.GetVariant(name, light)
	if !ok {
		return false
	}
	Apply(t)
	return true
}

// Allowed returns a styled ALLOWED/DENIED badge for a boolean outcome.
func Allowed(ok bool) string {
	if ok {
		return AllowedBadge.Render(IconCheck + " ALLOWED")
	}
	return DeniedBadge.Render(IconCross + " DENIED")
}

// Bullet returns a primary-colored bullet prefix.
func Bullet() string { return lipgloss.NewStyle().Foreground(Primary).Render(IconBullet) }

// spoofingRune reports whether r can make displayed text disagree with the
// bytes behind it, independently of ANSI escapes.
//
// The first group is Unicode's explicit bidirectional formatting: the
// embeddings/overrides U+202A-U+202E and the isolates U+2066-U+2069. A store or
// tuple name carrying these renders in an order other than its byte order — the
// Trojan Source class (CVE-2021-42574) — so `document:txt.gnp` can be drawn for
// a name that actually reads `document:png.txt`.
//
// The second group is the zero-width characters with no shaping role: U+200B
// (zero-width space) and U+FEFF (zero-width no-break space), which can hide a
// difference between two otherwise identical-looking identifiers.
//
// Deliberately NOT included: U+200C/U+200D (ZWNJ/ZWJ) and U+200E/U+200F
// (LRM/RLM). Those carry real linguistic meaning — emoji ZWJ sequences and
// Indic/Persian shaping depend on them, and the marks only nudge direction
// rather than opening an override scope — so removing them would corrupt
// legitimate names to defend against a weaker attack than the overrides allow.
func spoofingRune(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) ||
		r == 0x200B || r == 0xFEFF
}

// SanitizeTerminalKeepSGR removes everything SanitizeTerminal does *except*
// SGR sequences (CSI … m), which only choose colors and weights.
//
// It exists for lines the CLI composes itself and deliberately styles — the
// success/info/warning printers are handed values already wrapped in
// style.Bold.Render — where stripping every escape would silently discard that
// styling. Sequences that can act rather than merely paint (OSC clipboard and
// title writes, cursor movement, screen clears), raw control characters and
// bidi overrides are still removed, so a hostile value interpolated into such a
// line cannot do anything beyond changing its own colour.
//
// Use SanitizeTerminal for text that arrives from the server or a file, where
// no styling is expected in the first place.
func SanitizeTerminalKeepSGR(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			r, size := utf8.DecodeRuneInString(s[i:])
			i += size
			if r == utf8.RuneError && size == 1 {
				b.WriteRune(utf8.RuneError)
				continue
			}
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || spoofingRune(r) {
				continue
			}
			b.WriteRune(r)
			continue
		}
		seq, final, n := scanEscape(s[i:])
		i += n
		// Keep only SGR: ESC [ <params> m. Every other escape is dropped.
		if final == 'm' && strings.HasPrefix(seq, "\x1b[") {
			b.WriteString(seq)
		}
	}
	return b.String()
}

// scanEscape reads one escape sequence starting at s[0] (which must be ESC) and
// returns the raw sequence, its final byte (0 if malformed or truncated) and
// how many bytes were consumed.
func scanEscape(s string) (seq string, final byte, n int) {
	if len(s) < 2 {
		return "", 0, len(s)
	}
	switch s[1] {
	case '[': // CSI: params 0x30-0x3F, intermediates 0x20-0x2F, final 0x40-0x7E
		for j := 2; j < len(s); j++ {
			c := s[j]
			if c >= 0x30 && c <= 0x3f || c >= 0x20 && c <= 0x2f {
				continue
			}
			if c >= 0x40 && c <= 0x7e {
				return s[:j+1], c, j + 1
			}
			return s[:j], 0, j // malformed; drop what we scanned
		}
		return s, 0, len(s)
	case ']': // OSC: runs to BEL or ST (ESC \)
		for j := 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return s[:j+1], 0, j + 1
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return s[:j+2], 0, j + 2
			}
		}
		return s, 0, len(s)
	default:
		// Two-byte escape (or a lone ESC at end of input).
		return s[:2], 0, 2
	}
}

// SanitizeTerminal removes escape sequences, control characters and
// text-direction spoofing characters from untrusted text before it is styled
// for an interactive terminal.
func SanitizeTerminal(s string) string {
	s = ansi.Strip(s)
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		if r == utf8.RuneError && size == 1 {
			b.WriteRune(utf8.RuneError)
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			continue
		}
		if spoofingRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// DotState selects the color of a status dot.
type DotState int

const (
	DotOnline  DotState = iota // mint
	DotBusy                    // amber
	DotError                   // coral
	DotOffline                 // faint
)

// Dot returns a colored ● for the given state.
func Dot(state DotState) string {
	return lipgloss.NewStyle().Foreground(dotColor(state)).Render(IconDot)
}

func dotColor(state DotState) color.Color {
	switch state {
	case DotOnline:
		return Green
	case DotBusy:
		return Amber
	case DotError:
		return Red
	}
	return Faintc
}

// Blend returns the color k of the way (in Lab space) from a to b. k=0 is a,
// k=1 is b. Falls back to a when either color can't be converted, or under
// the mono theme (no color blending).
func Blend(a, b color.Color, k float64) color.Color {
	if Active.Name == "mono" {
		return a
	}
	ca, ok1 := colorful.MakeColor(a)
	cb, ok2 := colorful.MakeColor(b)
	if !ok1 || !ok2 {
		return a
	}
	return lipgloss.Color(ca.BlendLab(cb, k).Clamped().Hex())
}

// Gradient renders s with a per-rune color blend between the active theme's
// GradStartHex and GradEndHex (Lab space). Under the mono theme it returns the
// text unstyled; when the theme defines no gradient it falls back to a solid
// bold Primary.
func Gradient(s string) string {
	if Active.Name == "mono" {
		return s
	}
	if Active.GradStartHex == "" || Active.GradEndHex == "" {
		return lipgloss.NewStyle().Bold(true).Foreground(Primary).Render(s)
	}
	c1, err1 := colorful.Hex(Active.GradStartHex)
	c2, err2 := colorful.Hex(Active.GradEndHex)
	if err1 != nil || err2 != nil {
		return lipgloss.NewStyle().Bold(true).Foreground(Primary).Render(s)
	}
	runes := []rune(s)
	n := len(runes)
	var b strings.Builder
	for i, r := range runes {
		t := 0.0
		if n > 1 {
			t = float64(i) / float64(n-1)
		}
		c := c1.BlendLab(c2, t).Clamped()
		b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.Hex())).Render(string(r)))
	}
	return b.String()
}

// Chip renders a small filled label: bold fg on bg with 1-col padding.
func Chip(text string, fg, bg color.Color) string {
	return lipgloss.NewStyle().Bold(true).Foreground(fg).Background(bg).Padding(0, 1).Render(text)
}

// Keycap renders a dim key hint pill (e.g. "q", "↵") on the raised surface.
func Keycap(k string) string {
	return lipgloss.NewStyle().Foreground(Muted).Background(BgRaised).Padding(0, 1).Render(k)
}

// SectionHeader renders a crush-style section header: a mid-tone bold title
// followed by a faint hairline rule filling the remaining width. This is the
// flat UI's structural primitive — panels are delimited by headers and
// whitespace, not borders.
func SectionHeader(title string, width int) string {
	return SectionHeaderTinted(title, width, Faintc)
}

// SectionHeaderTinted is SectionHeader with an explicit rule color, used for
// the one-frame verdict flash on the query Result header.
func SectionHeaderTinted(title string, width int, tint color.Color) string {
	return sectionHeader(title, width, Muted, tint)
}

// SectionHeaderNoted is SectionHeader with a note set into the right-hand end
// of the rule, the way a scrollbar's readout rides its own track: the title
// says what the section is, the note says which part of it you are looking at.
//
// Notes are offered longest first and the first that fits is the one set, so a
// caller with more to say than a narrow rule can hold says the shortest true
// version of it rather than nothing. A note is dropped rather than crushed when
// the rule has no room to hold it with a cell of daylight on either side,
// without which it reads as a ragged end to the title rather than as a marker
// on the rule.
func SectionHeaderNoted(title string, width int, notes ...string) string {
	rule := lipgloss.NewStyle().Foreground(Faintc)
	for _, note := range notes {
		rem := width - lipgloss.Width(title) - lipgloss.Width(note) - 4
		if note == "" || rem < 1 {
			continue
		}
		return lipgloss.NewStyle().Bold(true).Foreground(Muted).Render(title) +
			" " + rule.Render(strings.Repeat("─", rem)) +
			" " + rule.Render(note) + " " + rule.Render("─")
	}
	return SectionHeader(title, width)
}

// SubLabel is a plain dim label for a block inside a pane ("Result", "Recent"):
// the notebook look rules only the pane's own heading, so inner blocks carry no
// rule. tint colours it (Faintc for the ordinary label), width cuts it.
func SubLabel(text string, width int, tint color.Color) string {
	return lipgloss.NewStyle().Foreground(tint).Render(ansi.Truncate(text, max(width, 1), "…"))
}

// SubLabelNoted is SubLabel with the first of notes that fits set against the
// right-hand edge, a cell of daylight (two when it can) between the two.
func SubLabelNoted(title string, width int, notes ...string) string {
	for _, note := range notes {
		gap := width - lipgloss.Width(title) - lipgloss.Width(note)
		if note == "" || gap < 2 {
			continue
		}
		return lipgloss.NewStyle().Foreground(Muted).Render(title) + strings.Repeat(" ", gap) +
			lipgloss.NewStyle().Foreground(Faintc).Render(note)
	}
	return lipgloss.NewStyle().Foreground(Muted).Render(ansi.Truncate(title, max(width, 1), "…"))
}

// SectionHeaderFocused renders the header with both the title and rule in the
// Primary accent, marking the main panel as the focused region.
func SectionHeaderFocused(title string, width int) string {
	return sectionHeader(title, width, Primary, Primary)
}

// sectionHeader is the shared body: a bold titleColor title followed by a
// ruleColor hairline rule filling the remaining width.
func sectionHeader(title string, width int, titleColor, ruleColor color.Color) string {
	t := lipgloss.NewStyle().Bold(true).Foreground(titleColor).Render(title)
	rem := width - lipgloss.Width(t) - 1
	if rem < 1 {
		t = ansi.Truncate(t, width, "…")
		if pad := width - lipgloss.Width(t); pad > 0 {
			t += strings.Repeat(" ", pad)
		}
		return t
	}
	return t + " " + lipgloss.NewStyle().Foreground(ruleColor).Render(strings.Repeat("─", rem))
}

// GradientEnds returns the brand gradient's end colors: the theme's
// GradStartHex/GradEndHex when both parse, else Primary and Secondary. ok is
// false under the mono theme, which has no gradients.
func GradientEnds() (start, end color.Color, ok bool) {
	if Active.Name == "mono" {
		return Primary, Secondary, false
	}
	c1, err1 := colorful.Hex(Active.GradStartHex)
	c2, err2 := colorful.Hex(Active.GradEndHex)
	if err1 != nil || err2 != nil {
		return Primary, Secondary, true
	}
	return lipgloss.Color(c1.Hex()), lipgloss.Color(c2.Hex()), true
}

// GlassRows pads every line of s to width, without any fill.
func GlassRows(s string, width int) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		if gap := width - lipgloss.Width(ln); gap > 0 {
			lines[i] = ln + strings.Repeat(" ", gap)
		}
	}
	return strings.Join(lines, "\n")
}

// SelectionTint is the soft fill behind a selected row, fainter when its pane
// has no focus. It is nil under mono.
func SelectionTint(focused bool) color.Color {
	if Active.Name == "mono" {
		return nil
	}
	if focused {
		return Blend(BgBase, Primary, 0.13)
	}
	return Blend(BgBase, Subtle, 0.28)
}

// TintRows pads every line of s to width and fills it with bg, keeping the fill
// across the resets styled segments emit. A nil bg only pads.
func TintRows(s string, width int, bg color.Color) string {
	s = GlassRows(s, width)
	if bg == nil {
		return s
	}
	pre, _, _ := strings.Cut(lipgloss.NewStyle().Background(bg).Render("x"), "x")
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		for _, reset := range []string{"\x1b[m", "\x1b[0m"} {
			ln = strings.ReplaceAll(ln, reset, reset+pre)
		}
		lines[i] = pre + ln + "\x1b[m"
	}
	return strings.Join(lines, "\n")
}

// wrapBreaks are the characters an identifier (user:anne, repo:a/b#owner@x)
// may wrap after, so a long one breaks at a separator and not mid-word.
const wrapBreaks = "/#@:,"

// WrapID wraps s to width cells, preferring to break an identifier after one of
// its separators (/ # @ : ,) and never cutting it mid-word unless it must.
func WrapID(s string, width int) string { return ansi.Wrap(s, width, wrapBreaks) }

// Card renders a titled detail card exactly width cells wide: a bold title
// line, a thin Subtle rule under it, then the body. There is no box. Long body
// lines wrap to the card width. Narrower than 6 cells it falls back to the
// plain title and body.
func Card(title, body string, width int) string {
	return card(title, body, width, nil, Subtle)
}

// CardFocused is Card with the title and rule in the Primary accent, marking
// the detail pane as the focused region.
func CardFocused(title, body string, width int) string {
	return card(title, body, width, Primary, Primary)
}

// card is the shared body of Card and CardFocused; a nil titleColor keeps the
// terminal's own foreground.
func card(title, body string, width int, titleColor, ruleColor color.Color) string {
	if width < 6 {
		return lipgloss.NewStyle().Bold(true).Underline(true).Render(title) + "\n" + body
	}
	hs := lipgloss.NewStyle().Bold(true)
	if titleColor != nil {
		hs = hs.Foreground(titleColor)
	}
	head := hs.Render(ansi.Truncate(SanitizeTerminal(title), width, "…"))
	rule := lipgloss.NewStyle().Foreground(ruleColor).Render(strings.Repeat("─", width))
	// Wrap, never cut: a long ID or URL in a detail card must stay readable.
	return head + "\n" + rule + "\n" + ansi.Wrap(body, width, wrapBreaks)
}

// BreatheMix is how far a breathing dot has faded at phase 0..1: 0 at phase 0,
// peaking at 0.55 halfway round.
func BreatheMix(phase float64) float64 { return 0.55 * (0.5 - 0.5*math.Cos(2*math.Pi*phase)) }

// Breathe returns the status dot with its color pulsing toward Faintc as
// phase loops 0..1. Phase 0 is identical to Dot(state).
func Breathe(state DotState, phase float64) string {
	c := Blend(dotColor(state), Faintc, BreatheMix(phase))
	return lipgloss.NewStyle().Foreground(c).Render(IconDot)
}

// ViewBackground is the colour a full-screen view asks the terminal to paint
// behind the frame. Mono (NO_COLOR) paints nothing: nil leaves the terminal's
// own background, so its default foreground stays readable.
func ViewBackground() color.Color {
	if Active.Name == "mono" {
		return nil
	}
	return BgBase
}
