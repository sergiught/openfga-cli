package field

// An input holds a hidden character as its mark, which is edited as the one
// character it stands for: see style.Unmark for the way back.

import (
	"strings"
	"unicode/utf8"

	binding "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/style"
)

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

// holdsMarks reports whether the input may hold marks standing for characters:
// it was filled with them, or a candidate it offers carries them.
func (f *Field) holdsMarks() bool { return f.marked || f.markedSuggest }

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
	switch m := msg.(type) {
	case tea.PasteMsg:
		m.Content = f.markPasted(head, m.Content, tail)
		msg = m
	case tea.KeyPressMsg:
		if m.Text != "" {
			if shown := style.MarkTyped(head, m.Text, tail); shown != m.Text {
				f.marked, m.Text = true, shown
				f.roomFor(shown)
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
				times = max(style.MarkBefore(head), 1)
			case binding.Matches(m, fwd...):
				times = max(style.MarkAfter(tail), 1)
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
	shown := s
	if f.kind == kindText {
		if core := strings.TrimSpace(s); strings.Contains(core, "\t") {
			shown = strings.Replace(s, core, strings.ReplaceAll(core, "\t", "<U+0009>"), 1)
		}
	}
	// Line breaks and the other tabs are the widget's to handle.
	var b strings.Builder
	for i, part := range strings.SplitAfter(shown, "\n") {
		if i > 0 {
			head = ""
		}
		body := strings.TrimRight(part, "\r\n\t ")
		// An area draws the tabs that indent a line as spaces.
		indent := 0
		if f.kind == kindArea && strings.TrimSpace(head) == "" {
			indent = len(body) - len(strings.TrimLeft(body, "\t "))
		}
		b.WriteString(body[:indent] + style.MarkTyped(head, body[indent:], tail) + part[len(body):])
	}
	if out := b.String(); out != s {
		f.marked = true
		f.roomFor(out)
		return out
	}
	return s
}

// roomFor keeps the marks in s from counting against the input's limit.
func (f *Field) roomFor(s string) {
	if f.kind == kindText {
		f.in.CharLimit = max(f.in.CharLimit, utf8.RuneCountInString(f.in.Value())+utf8.RuneCountInString(s))
	}
}

// remark marks hidden characters that reached the input some other way, such as
// the widget's own clipboard paste, and a joiner that turned out to join nothing.
func (f *Field) remark() {
	val := f.text()
	if f.kind == kindArea {
		lines := strings.Split(val, "\n")
		for i, l := range lines {
			lines[i] = style.MarkTyped("", l, "")
		}
		if shown := strings.Join(lines, "\n"); shown != val {
			f.marked = true
			f.area.SetValue(shown)
		}
		return
	}
	r := []rune(val)
	at := f.in.Position()
	head, tail := string(r[:at]), string(r[at:])
	shownHead := style.MarkTyped("", head, tail)
	shown := shownHead + style.MarkTyped(head, tail, "")
	if shown == val {
		return
	}
	f.marked = true
	f.roomFor(shown)
	f.in.SetValue(shown)
	f.in.SetCursor(utf8.RuneCountInString(shownHead))
}

// snapCaret takes a caret that landed inside a mark back to its start.
func (f *Field) snapCaret() {
	if !f.holdsMarks() {
		return
	}
	line, at := f.lineAtCaret()
	start, _, inside := style.MarkSpan(line, at)
	if !inside {
		return
	}
	if f.kind == kindArea {
		f.area.SetCursorColumn(start)
		return
	}
	f.in.SetCursor(start)
}
