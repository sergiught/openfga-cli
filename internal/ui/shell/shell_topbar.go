package shell

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// SetTop sets the pre-styled text beside the badge (left) and at the far right
// (right) of the plain top bar and the main heading's right-aligned counter.
// SetTopBar takes precedence over right.
func (s *Shell) SetTop(left, right, mainMeta string) {
	s.topLeft, s.topRight, s.mainMeta = left, right, mainMeta
}

// ConnState is the connection's state; the zero value shows none.
type ConnState int

const (
	ConnNone    ConnState = iota // no connection to show
	ConnOnline                   // green dot, breathing
	ConnOffline                  // red cross (disconnected)
	ConnLost                     // red cross (connection lost)
	ConnPending                  // amber dot (no answer yet)
)

// TopBar describes the right side of the top bar: the path of profile, store
// and model, then the connection. A program that works on a file and not under a
// profile names its File instead. Suffix trails the model ID (such as
// " (not latest)") and survives truncation of the ID itself.
type TopBar struct {
	File, Profile, Store, Model string
	Suffix                      string
	Busy                        bool
	// Conn is the connection state and ConnLabel its words ("connected"); the
	// words are the first thing the bar gives up when width runs short, the dot
	// stays. ConnPhase (0..1) drives the online dot's breathing.
	Conn      ConnState
	ConnLabel string
	ConnPhase float64
}

// connStatus is the connection: a dot, or a cross when there is none, and its
// words. short drops the words, leaving the mark to say it.
func connStatus(t *TopBar, short bool) string {
	mark, fg := icons.I().Dot, style.Red
	switch t.Conn {
	case ConnOnline:
		fg = style.Blend(style.Green, style.BgPanel, style.BreatheMix(t.ConnPhase))
	case ConnPending:
		fg = style.Amber
	default:
		mark = "✕"
		if icons.Current() == icons.ModeOff {
			mark = icons.I().Cross
		}
	}
	words := ""
	if !short && t.ConnLabel != "" {
		words = " " + t.ConnLabel
	}
	if style.Active.Name == "mono" {
		if t.Conn == ConnPending {
			mark = icons.ASCII("○") // no amber to tell it from online
		}
		return lipgloss.NewStyle().Bold(true).Render(mark) + words
	}
	return lipgloss.NewStyle().Foreground(fg).Render(mark) + lipgloss.NewStyle().Foreground(style.Muted).Render(words)
}

// SetTopBar sets the top bar's path and connection; it takes precedence over the
// plain right text of SetTop.
func (s *Shell) SetTopBar(t TopBar) {
	for _, name := range []*string{&t.File, &t.Profile, &t.Store, &t.Model} {
		*name = style.SanitizeValue(*name)
	}
	s.topBar = &t
}

// crumb is one step of the path, its icon and its name in its own colour, or
// plain faint text under mono.
func crumb(icon, text string, fg color.Color) string {
	if icon != "" {
		text = icon + " " + text
	}
	if style.Active.Name == "mono" {
		return style.Faint.Render(text)
	}
	return lipgloss.NewStyle().Foreground(fg).Render(text)
}

// topFit is one step of the top bar's shrink order: how far the right side has
// been squeezed. The zero value is the full, untruncated bar.
type topFit struct {
	modelMax, storeMax int // 0 = untruncated
	shortConn, noIcons bool
	noStore, noFirst   bool // the first step is the profile or the file
	noModel            bool
}

// topBarRightFor renders the path and the connection for one shrink step.
func (s *Shell) topBarRightFor(f topFit) string {
	t := s.topBar
	cut := func(txt string, n int) string {
		if n > 0 {
			return ansi.Truncate(txt, n, "…")
		}
		return txt
	}
	store := cut(t.Store, f.storeMax)
	if t.Busy && store != "" {
		store += " " + icons.ASCII("●")
	}
	ic := icons.I()
	if f.noIcons {
		ic = icons.Set{}
	}
	// An empty step is left out, so a caller without a profile or a store (the
	// mappings workspace) shows only the ones it has.
	var segs []string
	add := func(name, text string) { segs = append(segs, hit.Mark("crumb:"+name, text)) }
	if t.File != "" && !f.noFirst {
		// No press does anything with the file, so it is not marked as a button.
		segs = append(segs, crumb("", t.File, style.Secondary))
	}
	if t.Profile != "" && !f.noFirst {
		add("profile", crumb(ic.Profile, t.Profile, style.Secondary))
	}
	if store != "" && !f.noStore {
		add("store", crumb(ic.Store, store, style.Violet))
	}
	if t.Model != "" && !f.noModel {
		add("model", crumb(ic.Model, cutModelID(t.Model, f.modelMax)+t.Suffix, style.Orange))
	}
	sep := " › "
	if icons.Current() == icons.ModeOff {
		sep = " > " // glyphs off: plain ASCII, same width
	}
	right := strings.Join(segs, style.Faint.Render(sep))
	if t.Conn != ConnNone {
		if right != "" {
			right += "   "
		}
		right += connStatus(t, f.shortConn)
	}
	return right
}

// cliName is the command, as the badge and the versions name it.
const cliName = "ofga"

// topBarBadge is the command's name, a badge under mono. The CLI version is
// shown at the bottom of the help, not here.
func (s *Shell) topBarBadge() string {
	text := cliName
	if mark := icons.I().Brand; mark != "" {
		text = mark + " " + text
	}
	if style.Active.Name == "mono" {
		return style.Badge(text, style.Primary)
	}
	return style.Gradient(text)
}

// topBarMargin is the top bar's blank columns on each side.
const topBarMargin = 2

// TopBarRoom is the cells the top bar has for its path.
func (s *Shell) TopBarRoom() int {
	return s.width - 2*topBarMargin - lipgloss.Width(s.topBarBadge()) - 1
}

// renderTopBar is row 0: the command's name on the left, the path of profile,
// store and model and the connection on the right. When width runs short the bar
// gives up, in order: the word "connected" (the dot stays), the icons, the model
// ID down to a floor, the store name down to a floor, the store, the profile (or
// the file) and the model.
// A step is never cut mid-way, and the bar never wraps.
func (s *Shell) renderTopBar() string {
	if s.topBar == nil {
		return s.renderTopBarPlain()
	}
	bd := s.topBarBadge()
	fits := func(right string) bool { return lipgloss.Width(right) <= s.TopBarRoom() }
	right := s.topBarRightFor(topFit{})
	pick := func(f topFit) bool {
		right = s.topBarRightFor(f)
		return fits(right)
	}
	modelW := lipgloss.Width(s.topBar.Model)
	storeW := lipgloss.Width(s.topBar.Store)
	done := fits(right)
	f := topFit{shortConn: true}
	if !done {
		done = pick(f)
	}
	if !done {
		f.noIcons = true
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
		func(f *topFit) { f.noFirst = true },
		func(f *topFit) { f.noModel = true },
	} {
		if done {
			break
		}
		drop(&f)
		done = pick(f)
	}
	return s.topRow(bd, right)
}

// topRow is the top bar from its two ends.
func (s *Shell) topRow(left, right string) string {
	margin := strings.Repeat(" ", topBarMargin)
	gap := max(s.width-2*topBarMargin-lipgloss.Width(left)-lipgloss.Width(right), 1)
	row := ansi.Truncate(margin+left+filler(gap)+right+margin, s.width, "")
	return style.TintRows(row, s.width, style.BgPanel)
}

// filler is the top bar's gap of n cells: slashes with a blank at each end.
func filler(n int) string {
	if n < 3 {
		return strings.Repeat(" ", n)
	}
	return " " + widget.BrandFiller(n-2) + " "
}

// renderTopBarPlain is the bar used when SetTopBar was not called.
func (s *Shell) renderTopBarPlain() string {
	left := s.topBarBadge()
	if s.topLeft != "" {
		left += " " + s.topLeft
	}
	avail := max(s.width-2*topBarMargin-lipgloss.Width(s.topRight)-1, 1)
	return s.topRow(ansi.Truncate(left, avail, "…"), s.topRight)
}
