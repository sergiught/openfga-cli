package field

// An input holds a hidden character as its mark, which is edited as the one
// character it stands for. Such a mark starts with markOpen, so text that only
// spells one out is never taken for it.

import (
	"strings"
	"unicode/utf8"

	binding "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/style"
)

// markOpen starts a mark in an input and is drawn as "<". Unicode keeps it out of
// all text, and it is one cell wide.
const markOpen = "\uFDD0"

var swapOpen = strings.NewReplacer("<", markOpen, markOpen, "<")

// held is a value as an input holds it, given what draws its marks.
func held(s string, draw func(string) string) string {
	return swapOpen.Replace(draw(swapOpen.Replace(s)))
}

// unheld is the true text of what an input holds.
func unheld(s string) string { return held(s, style.Unmark) }

// asDrawn is what an input holds as it is drawn.
func asDrawn(s string) string { return strings.ReplaceAll(s, markOpen, "<") }

// heldTyped is style.MarkTyped for text that an input holds or is about to.
func heldTyped(before, text, after string) string {
	return held(text, func(s string) string {
		return style.MarkTyped(swapOpen.Replace(before), s, swapOpen.Replace(after))
	})
}

// lineAtCaret is the line the caret is on and the caret's rune offset in it.
func (f *Field) lineAtCaret() (string, int) {
	if f.kind == kindArea {
		return strings.Split(f.area.Value(), "\n")[f.area.Line()], f.area.Column()
	}
	return f.in.Value(), f.in.Position()
}

func (f *Field) text() string {
	if f.kind == kindArea {
		return f.area.Value()
	}
	return f.in.Value()
}

// holdsMarks reports whether the input holds marks standing for characters.
func (f *Field) holdsMarks() bool { return strings.Contains(f.text(), markOpen) }

// updateMarked is the text widget's update, with hidden characters that arrive
// by paste or key drawn as marks, and each mark moved over and deleted whole.
func (f *Field) updateMarked(msg tea.Msg, widget func(tea.Msg) tea.Cmd) tea.Cmd {
	if f.kind == kindArea {
		// A selection could take a part of a mark.
		k := &f.area.KeyMap
		for _, b := range []*binding.Binding{
			&k.SelectCharacterForward, &k.SelectCharacterBackward, &k.SelectWordForward,
			&k.SelectWordBackward, &k.SelectLineUp, &k.SelectLineDown, &k.SelectAll,
		} {
			b.SetEnabled(!f.holdsMarks())
		}
	}
	line, at := f.lineAtCaret()
	head, tail := string([]rune(line)[:at]), string([]rune(line)[at:])
	times := 1
	f.roomFor("", "")
	switch m := msg.(type) {
	case tea.PasteMsg:
		m.Content = f.markPasted(head, f.fitting(m.Content), tail)
		msg = m
	case tea.KeyPressMsg:
		if m.Text != "" {
			if marked := heldTyped(head, m.Text, tail); marked != m.Text {
				if f.fitting(m.Text) != m.Text {
					return nil
				}
				f.roomFor(m.Text, marked)
				m.Text = marked
				msg = m
			}
		} else if f.holdsMarks() {
			keys := f.in.KeyMap
			back, fwd := []binding.Binding{keys.DeleteCharacterBackward, keys.CharacterBackward},
				[]binding.Binding{keys.DeleteCharacterForward, keys.CharacterForward}
			if f.kind == kindArea {
				keys := f.area.KeyMap
				back = []binding.Binding{keys.DeleteCharacterBackward, keys.CharacterBackward}
				fwd = []binding.Binding{keys.DeleteCharacterForward, keys.CharacterForward}
			}
			switch {
			case binding.Matches(m, back...):
				times = max(style.MarkBefore(swapOpen.Replace(head)), 1)
			case binding.Matches(m, fwd...):
				times = max(style.MarkAfter(swapOpen.Replace(tail)), 1)
			}
		}
	}
	before := f.text()
	var cmd tea.Cmd
	for range times {
		cmd = widget(msg)
	}
	if f.text() != before {
		f.remark()
	}
	f.snapCaret()
	return cmd
}

// markPasted marks what is pasted. A one-line input turns a tab into a space,
// so one inside the value is marked first.
func (f *Field) markPasted(head, s, tail string) string {
	tabs := s
	if f.kind == kindText {
		if core := strings.TrimSpace(s); strings.Contains(core, "\t") {
			tabs = strings.Replace(s, core, strings.ReplaceAll(core, "\t", markOpen+"U+0009>"), 1)
		}
	}
	// Line breaks and the other tabs are the widget's to handle.
	var b strings.Builder
	for i, part := range strings.SplitAfter(tabs, "\n") {
		if i > 0 {
			head = ""
		}
		body := strings.TrimRight(part, "\r\n\t ")
		// An area draws the tabs that indent a line as spaces.
		indent := 0
		if f.kind == kindArea && strings.TrimSpace(head) == "" {
			indent = len(body) - len(strings.TrimLeft(body, "\t "))
		}
		b.WriteString(body[:indent] + heldTyped(head, body[indent:], tail) + part[len(body):])
	}
	if out := b.String(); out != s {
		f.roomFor(s, out)
		return out
	}
	return s
}

// roomFor sets the input's limit so that a mark, of those it holds and of those
// in marked, which is how text goes in, counts as the one character it is.
func (f *Field) roomFor(text, marked string) {
	if f.kind != kindText {
		return
	}
	in := utf8.RuneCountInString(f.in.Value())
	extra := in - utf8.RuneCountInString(f.value()) + utf8.RuneCountInString(marked) - utf8.RuneCountInString(text)
	f.in.CharLimit = max(maxTextRunes+extra, in)
}

// fitting is as much of s as a one-line input still takes. The input would cut
// it too, but in the middle of a mark.
func (f *Field) fitting(s string) string {
	if f.kind != kindText {
		return s
	}
	room := max(maxTextRunes-utf8.RuneCountInString(f.value()), 0)
	if utf8.RuneCountInString(s) <= room {
		return s
	}
	return string([]rune(s)[:room])
}

// hold fills a one-line input with text already marked, uncut.
func (f *Field) hold(s string) {
	f.in.CharLimit = max(f.in.CharLimit, utf8.RuneCountInString(s))
	f.in.SetValue(s)
}

// remark marks hidden characters that reached the input some other way, such as
// the widget's own clipboard paste, and a joiner that turned out to join nothing.
func (f *Field) remark() {
	val := f.text()
	if f.kind == kindArea {
		lines := strings.Split(val, "\n")
		for i, l := range lines {
			lines[i] = heldTyped("", l, "")
		}
		if marked := strings.Join(lines, "\n"); marked != val {
			f.area.SetValue(marked)
		}
		return
	}
	r := []rune(val)
	at := f.in.Position()
	head, tail := string(r[:at]), string(r[at:])
	markedHead := heldTyped("", head, tail)
	marked := markedHead + heldTyped(head, tail, "")
	if marked == val {
		return
	}
	f.hold(marked)
	f.in.SetCursor(utf8.RuneCountInString(markedHead))
}

// snapCaret takes a caret that landed inside a mark back to its start.
func (f *Field) snapCaret() {
	if !f.holdsMarks() {
		return
	}
	line, at := f.lineAtCaret()
	start, _, inside := style.MarkSpan(swapOpen.Replace(line), at)
	if !inside {
		return
	}
	if f.kind == kindArea {
		f.area.SetCursorColumn(start)
		return
	}
	f.in.SetCursor(start)
}
