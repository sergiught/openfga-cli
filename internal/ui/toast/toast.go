// Package toast renders transient status messages that auto-expire: a short one
// as a line for the status row, the others as bottom-right chips.
// Multiple toasts stack; errors linger longer. Long text wraps, and outside an
// error a word longer than a row, such as an ID, is cut in the middle.
package toast

import (
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// Level selects the toast's icon and color.
type Level int

const (
	Info Level = iota
	Success
	Error
	// Warn is for what went otherwise than asked, without failing.
	Warn
)

const (
	maxToasts   = 4  // stack cap; oldest drop off
	wrapWidth   = 40 // text wrap width (content columns)
	chromeWidth = 5  // bar, icon block and right padding around the text
	infoDwell   = 3 * time.Second
	errorDwell  = 12 * time.Second // errors linger longer so they can be read, then clear
)

var word = regexp.MustCompile(`\S+`)

type expireMsg struct{ id int }

type entry struct {
	sticky bool
	id     int
	text   string
	level  Level
	key    string   // a keyed toast replaces the live one with the same key
	act    string   // something to press under the text, drawn and marked by the caller
	keys   []string // words of the text that name keys, coloured as such
	tied   string   // words of the text that stay on one row
}

// Model holds a stack of active toasts (newest at the bottom).
type Model struct {
	nextID int
	items  []entry
	width  int // terminal width the chips must fit; 0 = unconstrained
}

// New returns an empty toast model.
func New() Model { return Model{} }

// Push adds a toast and returns the command that expires it. Errors dwell
// longer than info/success so a failure can be read, but every toast eventually
// auto-expires so none linger on screen indefinitely. When the stack is full the
// oldest toast that is not sticky drops off.
func (m *Model) Push(l Level, text string) tea.Cmd { return m.push("", l, text) }

// PushKeyed is Push for a toast that replaces the live toast with the same key
// instead of stacking beside it.
func (m *Model) PushKeyed(key string, l Level, text string) tea.Cmd { return m.push(key, l, text) }

// PushSticky is PushKeyed for a toast that stays until Drop.
func (m *Model) PushSticky(key string, l Level, text string) {
	m.push(key, l, text) // its timer is not run
	m.nextID++           // nor would it find the toast if it were
	m.items[len(m.items)-1].id, m.items[len(m.items)-1].sticky = m.nextID, true
}

// PushAction is PushKeyed for a toast with something to press under its text.
// It stays as long as an error, to leave time to reach it.
func (m *Model) PushAction(key string, l Level, text, action string) tea.Cmd {
	m.push(key, l, text) // its shorter timer is not run
	m.items[len(m.items)-1].act = action
	id := m.nextID
	return tea.Tick(errorDwell, func(time.Time) tea.Msg { return expireMsg{id: id} })
}

// Light colours the words of the live toast with key that name keys to press.
// Each is the last place it stands, after any count or name said before it.
func (m *Model) Light(key string, keys ...string) {
	for i := range m.items {
		if m.items[i].key == key {
			m.items[i].keys = keys
		}
	}
}

// Tie keeps phrase, in the live toast with key, on one row: a key is not parted
// from what it does.
func (m *Model) Tie(key, phrase string) {
	for i := range m.items {
		if m.items[i].key == key {
			m.items[i].tied = phrase
		}
	}
}

// Has reports whether a toast with key is showing.
func (m Model) Has(key string) bool {
	return slices.ContainsFunc(m.items, func(t entry) bool { return t.key == key })
}

// Drop removes the live toast with key, if any.
func (m *Model) Drop(key string) {
	if key == "" {
		return
	}
	m.items = slices.DeleteFunc(m.items, func(t entry) bool { return t.key == key })
}

// SetWidth sets the terminal width the chips must fit in.
func (m *Model) SetWidth(w int) { m.width = w }

func (m *Model) push(key string, l Level, text string) tea.Cmd {
	m.Drop(key)
	// A toast often carries an error, which can quote an address with a secret
	// in it. All of them come through here.
	text = apilog.RedactText(text)
	// A repeat of a toast already showing moves it to newest and restarts its
	// dwell; the old timer no-ops because its id is gone.
	for i, t := range m.items {
		if !t.sticky && t.level == l && t.text == text {
			m.items = append(m.items[:i], m.items[i+1:]...)
			break
		}
	}
	m.nextID++
	id := m.nextID
	m.items = append(m.items, entry{id: id, text: text, level: l, key: key})
	if last := len(m.items) - 1; last >= maxToasts {
		if i := slices.IndexFunc(m.items[:last], func(t entry) bool { return !t.sticky }); i >= 0 {
			m.items = slices.Delete(m.items, i, i+1)
		}
	}
	dwell := infoDwell
	if l == Error {
		dwell = errorDwell
	}
	return tea.Tick(dwell, func(time.Time) tea.Msg { return expireMsg{id: id} })
}

// Update removes a toast when its own timer fires (stale timers no-op).
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	if e, ok := msg.(expireMsg); ok {
		for i, t := range m.items {
			if t.id == e.id {
				m.items = append(m.items[:i], m.items[i+1:]...)
				break
			}
		}
	}
	return nil
}

// Active reports whether any toast is showing.
func (m Model) Active() bool { return len(m.items) > 0 }

// Levels returns the level of each toast currently showing, oldest first.
func (m Model) Levels() []Level {
	ls := make([]Level, len(m.items))
	for i, t := range m.items {
		ls[i] = t.level
	}
	return ls
}

// Line is the newest toast as one row of text for the status row, or "" when
// a showing toast needs its chip: an error, a sticky one, which a newer text
// would hide here, or one too long for half the terminal.
func (m Model) Line() string {
	line := ""
	for _, t := range m.items {
		text := t.said()
		if t.level == Error || t.sticky || m.width > 0 && lipgloss.Width(text+t.act)+4 > m.width/2 {
			return ""
		}
		switch t.level {
		case Success:
			line = lipgloss.NewStyle().Foreground(style.Green).Render(icons.I().Check + " " + text)
		case Warn:
			line = style.Warn.Render("! " + text)
		default:
			line = lipgloss.NewStyle().Foreground(style.Muted).Render(text)
		}
		if t.act != "" {
			line += "  " + t.act
		}
	}
	return line
}

// View renders the stack of chips, or "" when empty.
func (m Model) View() string {
	if len(m.items) == 0 {
		return ""
	}
	chips := make([]string, 0, len(m.items)*2)
	for i, t := range m.items {
		if i > 0 {
			chips = append(chips, "") // 1-row gap between chips
		}
		chips = append(chips, chip(t, m.textWidth()))
	}
	return lipgloss.JoinVertical(lipgloss.Right, chips...)
}

// lead is a message's first word when it is a plain one, not a name or a path.
var lead = regexp.MustCompile(`^[a-z]+( |$)`)

// Named is the key of a toast that begins with a name from the person's data,
// which keeps its own case. One such toast replaces another.
const Named = "named"

func (t entry) said() string {
	if t.key == Named {
		return style.SanitizeTerminal(t.text)
	}
	return said(t.text)
}

// said is a toast's text as it is shown: a sentence, safe to print.
func said(text string) string {
	text = style.SanitizeTerminal(text)
	if lead.MatchString(text) {
		text = strings.ToUpper(text[:1]) + text[1:]
	}
	return text
}

// textWidth is the chip's text column: wrapWidth, narrowed so the bar, icon and
// padding around it (5 columns) still fit the terminal.
func (m Model) textWidth() int {
	if m.width <= 0 {
		return wrapWidth
	}
	return min(wrapWidth, max(m.width-chromeWidth, 1))
}

// lit is text with each of keys in the footer's key colour. Only the foreground
// changes, so the chip's fill runs on behind it.
func lit(text string, keys []string) string {
	on, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(style.Primary).Render("x"), "x")
	off, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(style.Fg).Render("x"), "x")
	for _, k := range keys {
		// A key may be held to its words by a non-breaking space.
		if i := max(strings.LastIndex(text, k+" "), strings.LastIndex(text, k+"\u00a0")); i >= 0 {
			text = text[:i] + on + k + off + text[i+len(k):]
		}
	}
	return text
}

// chip renders one toast: a level-coloured bar column, the icon, then wrapped
// text, on a background tinted toward the level colour with one column of right padding. Under mono
// the bar is a plain "│" and there is no fill.
func chip(t entry, textW int) string {
	ic, c := icons.I().Dot, style.Info
	switch t.level {
	case Success:
		ic, c = icons.I().Check, style.Green
	case Error:
		ic, c = icons.I().Cross, style.Red
	case Warn:
		ic, c = "!", style.Amber
	}
	mono := style.Active.Name == "mono"
	bg := lipgloss.NewStyle()
	bar := icons.Bar()
	if mono {
		bar = "│"
	} else {
		bg = bg.Background(style.Blend(style.BgRaised, c, 0.14))
	}
	text := t.said()
	if t.level != Error {
		text = word.ReplaceAllStringFunc(text, func(w string) string {
			n := lipgloss.Width(w)
			if n <= textW {
				return w
			}
			head := (textW - 1) / 2
			return ansi.Truncate(w, head, "") + "…" + ansi.TruncateLeft(w, n-(textW-1-head), "")
		})
	}
	// Only now: the text above marks a non-breaking space as a hidden character.
	if t.tied != "" {
		text = strings.ReplaceAll(text, t.tied, strings.ReplaceAll(t.tied, " ", "\u00a0"))
	}
	body := bg.Foreground(style.Fg).Width(textW).Render(lit(text, t.keys))
	if t.act != "" {
		body = lipgloss.JoinVertical(lipgloss.Left, body, bg.Width(textW).Align(lipgloss.Right).Render(t.act))
	}
	h := lipgloss.Height(body)
	// The bar and icon blocks span the body's full height so a wrapped error
	// keeps them aligned down the left edge.
	barCol := bg.Foreground(c).Render(strings.TrimRight(strings.Repeat(bar+"\n", h), "\n"))
	icon := bg.Foreground(c).Height(h).Render(" " + ic + " ")
	pad := bg.Height(h).Render(" ")
	return lipgloss.JoinHorizontal(lipgloss.Top, barCol, icon, body, pad)
}
