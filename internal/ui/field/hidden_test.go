package field

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// A field draws a mark for a hidden character and hands back the true text.
func TestFieldMarksHiddenCharactersAndKeepsTheValue(t *testing.T) {
	const zoe = "user:zoe\u200b"
	for name, fill := range map[string]func(*Form){
		"set":    func(f *Form) { f.SetValues([]string{zoe, zoe}) },
		"insert": func(f *Form) { f.Insert(0, zoe); f.Insert(1, zoe) },
	} {
		t.Run(name, func(t *testing.T) {
			f := NewForm(New("User", ""), NewArea("Context", ""))
			f.SetWidth(60)
			fill(f)
			view := ansi.Strip(f.View())
			if n := strings.Count(view, "user:zoe<U+200B>"); n != 2 {
				t.Errorf("mark drawn %d times, want 2:\n%s", n, view)
			}
			for i, got := range f.Values() {
				if got != zoe {
					t.Errorf("value %d = %q, want %q", i, got, zoe)
				}
			}
		})
	}
}

// Text that only reads like a mark is the user's own and stays.
func TestFieldKeepsATypedMarkAsText(t *testing.T) {
	f := NewForm(New("User", ""))
	f.Insert(0, "a<U+200B>")
	if got := f.Values()[0]; got != "a<U+200B>" {
		t.Errorf("value = %q", got)
	}
}

func typed(f *Form, s string) {
	for _, r := range s {
		f.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// Pasted, typed and suggested text is marked like a loaded value.
func TestFieldMarksWhatIsPastedTypedAndSuggested(t *testing.T) {
	const bad = "user:zoe\u200b\u202ex"
	const mark = "user:zoe<U+200B><U+202E>x"
	for name, fill := range map[string]func(*Form){
		"paste": func(f *Form) { f.Update(tea.PasteMsg{Content: bad}) },
		"type":  func(f *Form) { typed(f, bad) },
	} {
		for kind, fl := range map[string]*Field{"text": New("User", ""), "area": NewArea("Context", "")} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				f := NewForm(fl)
				f.SetWidth(60)
				f.Init()
				fill(f)
				view := ansi.Strip(f.View())
				if !strings.Contains(view, mark) || strings.ContainsAny(view, "\u200b\u202e") {
					t.Errorf("not marked:\n%q", view)
				}
				if got := f.Values()[0]; got != bad {
					t.Errorf("value = %q, want %q", got, bad)
				}
			})
		}
	}
	t.Run("suggested", func(t *testing.T) {
		f := NewForm(NewSuggested("User", ""))
		f.SetWidth(60)
		f.Init()
		f.SetSuggestions(0, []string{"user:anne\u200b", "user:bob"})
		f.SetSuggestionNotes(0, map[string]string{"user:anne\u200b": "seen"})
		for _, keys := range []string{"", "user:"} {
			typed(f, keys)
			view := ansi.Strip(f.View())
			if !strings.Contains(view, "user:anne<U+200B>") || strings.Contains(view, "\u200b") {
				t.Errorf("after %q the candidate is not marked:\n%q", keys, view)
			}
		}
		f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if got := f.Values()[0]; got != "user:anne\u200b" {
			t.Errorf("accepted value = %q", got)
		}
	})
	t.Run("tab", func(t *testing.T) {
		f := NewForm(New("User", ""))
		f.SetWidth(60)
		f.SetValues([]string{"user:an\tne"})
		if view := ansi.Strip(f.View()); !strings.Contains(view, "user:an<U+0009>ne") {
			t.Errorf("tab not marked:\n%q", view)
		}
		if got := f.Values()[0]; got != "user:an\tne" {
			t.Errorf("value = %q", got)
		}
	})
}

// A mark is one character to the keys that move and delete.
func TestAMarkIsEditedAsOneCharacter(t *testing.T) {
	left, right := tea.KeyPressMsg{Code: tea.KeyLeft}, tea.KeyPressMsg{Code: tea.KeyRight}
	back, del := tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyDelete}
	for kind, mk := range map[string]func() *Field{
		"text": func() *Field { return New("User", "") },
		"area": func() *Field { return NewArea("Context", "") },
	} {
		for name, c := range map[string]struct {
			keys []tea.KeyPressMsg
			want string
		}{
			"backspace":      {[]tea.KeyPressMsg{back}, "ab"},
			"left backspace": {[]tea.KeyPressMsg{left, left, back}, "\u200bb"},
			"left delete":    {[]tea.KeyPressMsg{left, left, del}, "ab"},
			"right":          {[]tea.KeyPressMsg{left, left, right, back}, "ab"},
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				f := NewForm(mk())
				f.SetWidth(60)
				f.Init()
				value := "a\u200bb"
				if name == "backspace" {
					value = "ab\u200b"
				}
				f.SetValues([]string{value})
				f.SetCursor(0, 100)
				for _, k := range c.keys {
					f.Update(k)
				}
				if got := f.Values()[0]; got != c.want {
					t.Errorf("value = %q, want %q", got, c.want)
				}
			})
		}
	}
	// A click inside a mark puts the caret at its start.
	f := NewForm(New("User", ""))
	f.SetValues([]string{"a\u200bb"})
	f.SetCursor(0, 4)
	if got := f.Cursor(0); got != 1 {
		t.Errorf("cursor = %d, want 1", got)
	}
}

// A taken suggestion holds its marks like a loaded value: the caret never rests
// inside one, however it got there, and what is sent is the true text.
func TestACaretNeverRestsInAMarkOfATakenSuggestion(t *testing.T) {
	const name = "user:zoe\u200b"
	right, left := tea.KeyPressMsg{Code: tea.KeyRight}, tea.KeyPressMsg{Code: tea.KeyLeft}
	end := tea.KeyPressMsg{Code: tea.KeyEnd}
	back := tea.KeyPressMsg{Code: tea.KeyBackspace}
	word := tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
	for how, c := range map[string]struct {
		do   func(*Form)
		want string
	}{
		"backspace":    {func(f *Form) { f.Update(end); f.Update(back) }, "user:zoe"},
		"left":         {func(f *Form) { f.Update(left); f.Update(back) }, "user:zo\u200b"},
		"click":        {func(f *Form) { f.SetCursor(0, 11); typed(f, "-") }, "user:zoe-\u200b"},
		"word":         {func(f *Form) { f.Update(word); typed(f, "-") }, "-" + name},
		"loaded click": {func(f *Form) { f.SetValues([]string{name}); f.SetCursor(0, 11); typed(f, "-") }, "user:zoe-\u200b"},
		"loaded back":  {func(f *Form) { f.SetValues([]string{name}); f.SetCursor(0, 100); f.Update(back) }, "user:zoe"},
	} {
		t.Run(how, func(t *testing.T) {
			f := NewForm(NewSuggested("User", ""))
			f.SetWidth(60)
			f.Init()
			f.SetSuggestions(0, []string{name})
			typed(f, "user:z")
			f.Update(right)
			if got := f.Values()[0]; got != name {
				t.Fatalf("accepted = %q", got)
			}
			c.do(f)
			if got := f.Values()[0]; got != c.want {
				t.Errorf("value = %q, want %q", got, c.want)
			}
		})
	}
}

// Indented code pasted into an area keeps its indent as spaces: a tab at the
// start of a line is layout, not a character of a value.
func TestAnAreaPasteKeepsItsIndent(t *testing.T) {
	f := NewForm(NewArea("Expression", ""))
	f.SetWidth(60)
	f.Init()
	f.Update(tea.PasteMsg{Content: "a(\n\tb,\n\t\tc)"})
	if got := ansi.Strip(f.View()); strings.Contains(got, "<U+") {
		t.Errorf("indent drawn as a mark:\n%s", got)
	}
	if got, want := f.Values()[0], "a(\n    b,\n        c)"; got != want {
		t.Errorf("value = %q, want %q", got, want)
	}
}

// No key of an area rewrites the letters of a mark: the mark's text would be
// sent in place of the character.
func TestAnAreaKeyCannotRewriteAMark(t *testing.T) {
	const loaded = "ab\u200bcd"
	alt := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModAlt} }
	transpose := tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl}
	right := tea.KeyPressMsg{Code: tea.KeyRight}
	sel := tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}
	x := tea.KeyPressMsg{Code: 'x', Text: "x"}
	for how, keys := range map[string][]tea.KeyPressMsg{
		"transpose":  {right, right, right, transpose},
		"upper":      {alt('u')},
		"lower":      {alt('l')},
		"capitalize": {alt('c')},
		"select":     {right, right, sel, x},
	} {
		t.Run(how, func(t *testing.T) {
			f := NewForm(NewArea("Expression", ""))
			f.SetWidth(60)
			f.Init()
			f.SetValues([]string{loaded})
			f.SetCursor(0, 0)
			for _, k := range keys {
				f.Update(k)
			}
			if got := f.Values()[0]; strings.ReplaceAll(got, "x", "") != loaded {
				t.Errorf("value = %q", got)
			}
		})
	}
}

// An area draws a loaded tab as a space and sends it back as the tab it was, so
// opening and saving a value changes nothing.
func TestAnAreaKeepsLoadedTabs(t *testing.T) {
	const loaded = "a(\n\tb,\n\t\tc\td)"
	f := NewForm(NewArea("Expression", ""))
	f.SetWidth(60)
	f.Init()
	f.SetValues([]string{loaded})
	view := ansi.Strip(f.View())
	if !strings.Contains(view, "  c d)") || strings.ContainsAny(view, "\t\u1680") || strings.Contains(view, "<U+") {
		t.Errorf("view:\n%s", view)
	}
	if got := f.Values()[0]; got != loaded {
		t.Errorf("value = %q, want %q", got, loaded)
	}
	f.SetCursor(0, 0)
	typed(f, "x")
	if got := f.Values()[0]; got != "x"+loaded {
		t.Errorf("value after typing = %q", got)
	}
}

// Text that spells a mark out is never taken for one, next to a hidden
// character or with a candidate that has one.
func TestASpelledOutMarkStaysTextNextToAHiddenCharacter(t *testing.T) {
	const both = "user:<U+200B>\u200b"
	for kind, mk := range map[string]func() *Field{
		"text": func() *Field { return New("User", "") },
		"area": func() *Field { return NewArea("Context", "") },
	} {
		for how, fill := range map[string]func(*Form){
			"load":          func(f *Form) { f.SetValues([]string{both}) },
			"insert":        func(f *Form) { f.Insert(0, both) },
			"paste":         func(f *Form) { f.Update(tea.PasteMsg{Content: both}) },
			"type":          func(f *Form) { typed(f, both) },
			"load and type": func(f *Form) { f.SetValues([]string{"user:<U+200B>"}); f.SetCursor(0, 100); typed(f, "\u200b") },
		} {
			t.Run(kind+"/"+how, func(t *testing.T) {
				f := NewForm(mk())
				f.SetWidth(60)
				f.Init()
				fill(f)
				if got := f.Values()[0]; got != both {
					t.Errorf("value = %q, want %q", got, both)
				}
				if view := ansi.Strip(f.View()); !strings.Contains(view, "user:<U+200B><U+200B>") || strings.Contains(view, markOpen) {
					t.Errorf("view = %q", view)
				}
				f.SetCursor(0, 100)
				back := tea.KeyPressMsg{Code: tea.KeyBackspace}
				f.Update(back)
				if got := f.Values()[0]; got != "user:<U+200B>" {
					t.Errorf("after backspace = %q", got)
				}
				f.Update(back)
				if got := f.Values()[0]; got != "user:<U+200B" {
					t.Errorf("after a second backspace = %q", got)
				}
			})
		}
	}
	t.Run("candidate", func(t *testing.T) {
		f := NewForm(NewSuggested("User", ""))
		f.SetWidth(60)
		f.Init()
		f.SetValues([]string{"user:<U+200B>"})
		f.SetSuggestions(0, []string{"user:anne\u200b", both})
		if got := f.Values()[0]; got != "user:<U+200B>" {
			t.Errorf("value = %q", got)
		}
		if got := f.Completions(); len(got) != 1 || got[0] != "user:<U+200B><U+200B>" {
			t.Errorf("completions = %q", got)
		}
		f.SetCursor(0, 100)
		if view := ansi.Strip(f.View()); strings.Contains(view, markOpen) {
			t.Errorf("view = %q", view)
		}
		f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if got := f.Values()[0]; got != both {
			t.Errorf("accepted = %q", got)
		}
	})
}

// The limit counts the characters of the value: a mark takes the room of one,
// and brings no room for others.
func TestTheLimitCountsAMarkAsOneCharacter(t *testing.T) {
	const zero = "\u200b"
	for name, c := range map[string]struct {
		loaded, pasted, typed string
		want                  int
	}{
		"ordinary":         {pasted: strings.Repeat("a", 2*maxTextRunes), want: maxTextRunes},
		"one hidden last":  {pasted: strings.Repeat("a", 2*maxTextRunes) + zero, want: maxTextRunes},
		"one hidden first": {pasted: zero + strings.Repeat("a", 2*maxTextRunes), want: maxTextRunes},
		"after a mark":     {loaded: "a" + zero, pasted: strings.Repeat("a", 2*maxTextRunes), want: maxTextRunes},
		"typed when full":  {loaded: strings.Repeat("a", maxTextRunes), typed: zero + "b", want: maxTextRunes},
		"the last one":     {loaded: strings.Repeat("a", maxTextRunes-1), typed: zero + "b", want: maxTextRunes},
		"loaded over it":   {loaded: strings.Repeat("a", maxTextRunes+9), pasted: zero + "b", want: maxTextRunes + 9},
	} {
		t.Run(name, func(t *testing.T) {
			f := NewForm(New("User", ""))
			f.SetWidth(60)
			f.Init()
			f.SetValues([]string{c.loaded})
			f.SetCursor(0, 2*maxTextRunes)
			if c.pasted != "" {
				f.Update(tea.PasteMsg{Content: c.pasted})
			}
			typed(f, c.typed)
			got := f.Values()[0]
			if n := len([]rune(got)); n != c.want {
				t.Errorf("%d characters, want %d", n, c.want)
			}
			if strings.Contains(got, markOpen) || strings.Contains(got, "U+200B") {
				t.Error("a mark was cut")
			}
		})
	}
}
