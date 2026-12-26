package field

import (
	"strings"
	"testing"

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
