package shell

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// SetTop sets the pre-styled text beside the badge (left) and at the far right
// (right) of the plain top bar and the main heading's right-aligned counter.
// SetTopBar's pills take precedence over right.
func (s *Shell) SetTop(left, right, mainMeta string) {
	s.topLeft, s.topRight, s.mainMeta = left, right, mainMeta
}

// TopSeg is one top-bar pill: an icon and its text.
type TopSeg struct{ Icon, Text string }

// ConnState is the connection pill's state; the zero value shows no pill.
type ConnState int

const (
	ConnNone    ConnState = iota // no connection pill
	ConnOnline                   // green pill, the dot breathes
	ConnOffline                  // red pill (disconnected)
	ConnLost                     // red pill (connection lost)
	ConnPending                  // amber pill (no answer yet)
)

// TopBar describes the right side of the top bar as pills: profile, store and
// model, then the connection pill. Suffix trails the model ID (such as
// " (latest)") and survives truncation of the ID itself.
type TopBar struct {
	Profile, Store, Model TopSeg
	Suffix                string
	Busy                  bool
	// Conn is the connection state and ConnLabel its words ("connected"); the
	// words are the first thing the pill gives up when width runs short, the
	// dot stays. ConnPhase (0..1) drives the online dot's breathing.
	Conn      ConnState
	ConnLabel string
	ConnPhase float64
}

// connPill is the connection pill: dark text on the theme's green (online),
// amber (no answer yet) or red, plain faint text under mono. short drops the words, leaving the dot.
func connPill(t *TopBar, short bool) string {
	collapsed := short || t.ConnLabel == ""
	mark := icons.I().Dot
	if collapsed && t.Conn != ConnOnline && t.Conn != ConnPending {
		// Collapsed to the mark alone, the mark itself says the state; glyphs
		// off already gives the dot and the cross their ASCII forms.
		mark = "✕"
		if icons.Current() == icons.ModeOff {
			mark = icons.I().Cross
		}
	}
	rest := " "
	if !collapsed {
		rest = " " + t.ConnLabel + " "
	}
	if style.Active.Name == "mono" {
		if t.Conn == ConnOnline {
			return lipgloss.NewStyle().Reverse(true).Render(" " + mark + rest)
		}
		return style.Faint.Render(" " + mark + rest)
	}
	bg := style.Red
	switch t.Conn {
	case ConnOnline:
		bg = style.Connected
	case ConnPending:
		bg = style.Amber
	}
	base := lipgloss.NewStyle().Bold(true).Foreground(style.OnAccent).Background(bg)
	dot := base
	if t.Conn == ConnOnline {
		// The dark dot fades toward the pill so the breathing stays visible.
		dot = dot.Foreground(style.Blend(style.OnAccent, bg, style.BreatheMix(t.ConnPhase)))
	}
	return base.Render(" ") + dot.Render(mark) + base.Render(rest)
}

// SetTopBar sets the pill-based top bar; it takes precedence over the plain
// right text of SetTop.
func (s *Shell) SetTopBar(t TopBar) { s.topBar = &t }

// crumb is a breadcrumb segment: "icon text" in the segment's colour, or plain
// faint text under mono.
func crumb(seg TopSeg, fg color.Color) string {
	text := strings.TrimSpace(seg.Icon + " " + seg.Text)
	if style.Active.Name == "mono" {
		return style.Faint.Render(text)
	}
	return lipgloss.NewStyle().Foreground(fg).Render(text)
}

// topFit is one step of the top bar's shrink order: how far the right side has
// been squeezed. The zero value is the full, untruncated bar.
type topFit struct {
	modelMax, storeMax int // 0 = untruncated
	shortConn          bool
	noStore, noProfile bool
	noModel            bool
}

// topBarRightFor renders the breadcrumb and connection pill for one shrink step.
func (s *Shell) topBarRightFor(f topFit) (string, []crumbSpan) {
	t := s.topBar
	cut := func(txt string, n int) string {
		if n > 0 {
			return ansi.Truncate(txt, n, "…")
		}
		return txt
	}
	store := TopSeg{t.Store.Icon, cut(t.Store.Text, f.storeMax)}
	if t.Busy && store.Text != "" {
		store.Text += " " + icons.ASCII("●")
	}
	// A segment with no text is left out, so a caller without a profile or a
	// store (the mappings workspace) shows only the pills it has.
	var segs []string
	var spans []crumbSpan
	x := 0
	add := func(name, text string) {
		if len(segs) > 0 {
			x += 3 // the " › " separator
		}
		w := lipgloss.Width(text)
		spans = append(spans, crumbSpan{name: name, start: x, end: x + w})
		x += w
		segs = append(segs, text)
	}
	if t.Profile.Text != "" && !f.noProfile {
		add("profile", crumb(t.Profile, style.Secondary))
	}
	if store.Text != "" && !f.noStore {
		add("store", crumb(store, style.Violet))
	}
	if t.Model.Text != "" && !f.noModel {
		add("model", crumb(TopSeg{t.Model.Icon, cutModelID(t.Model.Text, f.modelMax) + t.Suffix}, style.Orange))
	}
	sep := " › "
	if icons.Current() == icons.ModeOff {
		sep = " > " // glyphs off: plain ASCII, same width
	}
	right := strings.Join(segs, style.Faint.Render(sep))
	if t.Conn != ConnNone {
		if right != "" {
			right += " "
		}
		right += connPill(t, f.shortConn)
	}
	return right, spans
}

// crumbSpan is one rendered breadcrumb segment's columns, relative to the
// start of the bar's right side.
type crumbSpan struct {
	name       string
	start, end int
}

// BreadcrumbHit returns which top-bar segment ("profile", "store" or "model")
// is at screen cell (x, y), or "" when the click missed or the segment was
// dropped for width. It reads the layout renderTopBar draws.
func (s *Shell) BreadcrumbHit(x, y int) string {
	if y != 0 || s.topBar == nil {
		return ""
	}
	_, spans, origin := s.layoutTopBar()
	for _, sp := range spans {
		if x >= origin+sp.start && x < origin+sp.end {
			return sp.name
		}
	}
	return ""
}

// cliName is the command, as the badge and the versions name it.
const cliName = "ofga"

// topBarBadge is the app badge. The CLI version is shown at the bottom of the
// sidebar, not here.
func (s *Shell) topBarBadge() string {
	text := cliName
	if mark := icons.I().Brand; mark != "" {
		text = mark + " " + text
	}
	return style.Badge(text, style.Primary)
}

// BadgeWidth is the width of the top bar's app badge.
func (s *Shell) BadgeWidth() int { return lipgloss.Width(s.topBarBadge()) }

// renderTopBar is row 0: the app badge on the left and the profile, store and
// model pills plus connection status on the right. When width runs short the
// bar gives up, in order: the word "connected" (the dot stays), the model ID down to a floor, the store name
// down to a floor, the store pill, the profile pill and the model pill. A pill
// is never cut mid-way, and the bar never wraps.
func (s *Shell) renderTopBar() string {
	if s.topBar == nil {
		return s.renderTopBarPlain()
	}
	line, _, _ := s.layoutTopBar()
	return line
}

// layoutTopBar renders the pill bar and returns its line, the breadcrumb
// segment spans and the screen column where the right side starts. Drawing and
// hit-testing both go through it, so they cannot drift.
func (s *Shell) layoutTopBar() (string, []crumbSpan, int) {
	room := s.width - 2 // one margin column each side
	bd := s.topBarBadge()
	fits := func(right string) bool { return lipgloss.Width(bd)+1+lipgloss.Width(right) <= room }
	right, spans := s.topBarRightFor(topFit{})
	pick := func(f topFit) bool {
		right, spans = s.topBarRightFor(f)
		return fits(right)
	}
	modelW := lipgloss.Width(s.topBar.Model.Text)
	storeW := lipgloss.Width(s.topBar.Store.Text)
	done := fits(right)
	f := topFit{shortConn: true}
	if !done {
		done = pick(f)
	}
	for f.modelMax = modelW - 1; !done && f.modelMax >= 9; f.modelMax-- {
		done = pick(f)
	}
	if !done {
		f.modelMax = min(modelW, 9)
	}
	for f.storeMax = storeW - 1; !done && f.storeMax >= 4; f.storeMax-- {
		done = pick(f)
	}
	for _, drop := range []func(*topFit){
		func(f *topFit) { f.noStore = true },
		func(f *topFit) { f.noProfile = true },
		func(f *topFit) { f.noModel = true },
	} {
		if done {
			break
		}
		drop(&f)
		done = pick(f)
	}
	gap := max(room-lipgloss.Width(bd)-lipgloss.Width(right), 1)
	line := ansi.Truncate(" "+bd+strings.Repeat(" ", gap)+right+" ", s.width, "")
	return line, spans, 1 + lipgloss.Width(bd) + gap
}

// renderTopBarPlain is the pill-less bar used when SetTopBar was not called.
func (s *Shell) renderTopBarPlain() string {
	right := s.topRight
	rw := lipgloss.Width(right)
	avail := max(s.width-rw-3, 1)
	rest := ""
	if s.topLeft != "" {
		rest = " " + s.topLeft
	}
	left := s.topBarBadge() + rest
	left = ansi.Truncate(left, avail, "…")
	gap := max(s.width-1-lipgloss.Width(left)-rw, 1)
	return ansi.Truncate(" "+left+strings.Repeat(" ", gap-1)+right+" ", s.width, "")
}
