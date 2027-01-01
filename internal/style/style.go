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
	IconCheck  = "✓"
	IconCross  = "✗"
	IconBullet = "•"
	IconArrow  = "→"
	IconCaret  = "❯"
	IconDot    = "●"
	IconCircle = "○"
	IconSpark  = "✦"
)

// Active is the currently applied theme.
var Active = theme.Default()

// Colors (reassigned by Apply).
var (
	Primary   color.Color
	Secondary color.Color
	Accent    color.Color
	Keyword   color.Color
	Violet    color.Color // second accent: types in the model and the store name
	Magenta   color.Color // second accent: selection + palette highlights
	Orange    color.Color // third accent: POST and numbers in a log

	// The three parts of a tuple, wherever one is drawn.
	TupleUser, TupleRelation, TupleObject color.Color

	Fg          color.Color
	Muted       color.Color
	Faintc      color.Color
	BgBase      color.Color
	BgPanel     color.Color // sidebar, rail, side panel
	BgRaised    color.Color // fields, buttons, command bar
	BgHighlight color.Color // buttons, chips, selected row, under the pointer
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
	TableHeader = lipgloss.NewStyle().Foreground(Faintc)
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
// Joiners, direction marks and other unseen characters are judged by what is
// around them (see hidden).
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
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
				continue
			}
			writeShown(&b, r, b.String(), s[i:])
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

// SanitizeTerminal removes escape sequences and control characters from
// untrusted text before it is styled for an interactive terminal, and writes
// hidden and text-direction characters as a visible <U+XXXX> mark, so two
// names that differ by one never look alike. It is for drawing: what is sent or
// copied stays the original text (see Unmark).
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
		writeShown(&b, r, b.String(), s)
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

// Gradient renders s in bold, its runes fading from the active theme's
// GradStartHex to its GradEndHex. Under the mono theme it returns the text
// unstyled; a theme without a gradient fades from Primary to Secondary.
func Gradient(s string) string {
	from, to, ok := GradientEnds()
	if !ok {
		return s
	}
	return GradientBetween(s, from, to)
}

// GradientBetween is Gradient from one colour to another (Lab space).
func GradientBetween(s string, from, to color.Color) string {
	if Active.Name == "mono" {
		return s
	}
	c1, ok1 := colorful.MakeColor(from)
	c2, ok2 := colorful.MakeColor(to)
	if !ok1 || !ok2 {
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

// Badge is a reverse-video label: dark text on the accent (reverse under mono).
func Badge(text string, bg color.Color) string {
	if Active.Name == "mono" {
		return lipgloss.NewStyle().Bold(true).Reverse(true).Render(" " + text + " ")
	}
	return Chip(text, OnAccent, bg)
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

// SubLabel is a plain dim label for a block inside a pane ("Result", "Recent"):
// the notebook look rules only the pane's own heading, so inner blocks carry no
// rule. tint colours it (Faintc for the ordinary label), width cuts it.
func SubLabel(text string, width int, tint color.Color) string {
	return lipgloss.NewStyle().Foreground(tint).Render(ansi.Truncate(text, max(width, 1), "…"))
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
		return Blend(BgBase, Primary, 0.20)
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
func WrapID(s string, width int) string {
	// A word that exactly fills a line leaves its closing separator alone on the
	// next one, so ask for less until none is, if any width manages that.
	out := lipgloss.Wrap(s, width, wrapBreaks)
	if !loneSeparator(out) {
		return out
	}
	for w := width - 1; w > 0; w-- {
		// Too narrow for a wide character, a wrap overruns even width.
		if try := lipgloss.Wrap(s, w, wrapBreaks); !loneSeparator(try) && lipgloss.Width(try) <= width {
			return try
		}
	}
	return out
}

// loneSeparator is whether a line of s holds separators and nothing else.
func loneSeparator(s string) bool {
	for line := range strings.SplitSeq(ansi.Strip(s), "\n") {
		if line = strings.TrimSpace(line); line != "" && strings.Trim(line, wrapBreaks) == "" {
			return true
		}
	}
	return false
}

// CutMiddle cuts s to w cells with a "…" in its middle: names often differ only
// at the end, so both ends stay.
func CutMiddle(s string, w int) string {
	n := lipgloss.Width(s)
	if n <= w {
		return s
	}
	head := max(w, 1) / 2
	tail := max(w-1-head, 0)
	end := ""
	// A wide character astride the cut would overrun by one.
	for skip := n - tail; ; skip++ {
		if end = ansi.TruncateLeft(s, skip, ""); lipgloss.Width(end) <= tail {
			break
		}
	}
	return ansi.Truncate(s, head, "") + "…" + end
}

// BreatheMix is how far a breathing dot has faded at phase 0..1: 0 at phase 0,
// peaking at 0.55 halfway round.
func BreatheMix(phase float64) float64 { return 0.55 * (0.5 - 0.5*math.Cos(2*math.Pi*phase)) }

// ViewBackground is the colour a full-screen view asks the terminal to paint
// behind the frame. Mono (NO_COLOR) paints nothing: nil leaves the terminal's
// own background, so its default foreground stays readable.
func ViewBackground() color.Color {
	if Active.Name == "mono" {
		return nil
	}
	return BgBase
}

// sixteenColours is whether the terminal shows only its own 16 colours.
var sixteenColours bool

// SetSixteenColours records whether the terminal has only 16 colours.
func SetSixteenColours(on bool) { sixteenColours = on }

// PaintScreen gives every cell of a full-screen frame the theme's background,
// and its text colour to text that has none: not every terminal takes the ones
// a view asks for. Mono keeps the terminal's own colours, and so do 16 colours,
// where the nearest one can be far off (Gruvbox's cream becomes bright yellow).
func PaintScreen(s string, width, height int) string {
	bg := ViewBackground()
	if bg == nil || sixteenColours {
		return s
	}
	if short := height - lipgloss.Height(s); short > 0 {
		s += strings.Repeat("\n", short)
	}
	fg, back := sgrParams(lipgloss.NewStyle().Foreground(Fg)), sgrParams(lipgloss.NewStyle().Background(bg))
	seen := map[string]string{} // a screen has few colours and many cells
	paint := func(params string) string {
		out, ok := seen[params]
		if !ok {
			out = paintSGR(params, fg, back)
			seen[params] = out
		}
		return out
	}
	lines := strings.Split(GlassRows(s, width), "\n")
	for i, line := range lines {
		lines[i] = "\x1b[" + fg + ";" + back + "m" + rewriteSGR(line, paint) + "\x1b[m"
	}
	return strings.Join(lines, "\n")
}

// paintSGR is one colour sequence with fg and bg, themselves parameters, where
// it goes back to the terminal's own.
func paintSGR(params, fg, bg string) string {
	p := strings.Split(params, ";")
	out := make([]string, 0, len(p)+2)
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case "38", "48", "58": // the numbers after it are its colour
			size := 1
			if i+1 < len(p) {
				size = max(map[string]int{"2": 5, "5": 3}[p[i+1]], 1)
			}
			end := min(i+size, len(p))
			out = append(out, p[i:end]...)
			i = end - 1
		case "", "0":
			out = append(out, "0", fg, bg)
		case "39":
			out = append(out, fg)
		case "49":
			out = append(out, bg)
		default:
			out = append(out, p[i])
		}
	}
	return "\x1b[" + strings.Join(out, ";") + "m"
}
