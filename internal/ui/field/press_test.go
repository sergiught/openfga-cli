package field

import (
	"errors"
	"image/color"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// drawn is the form's last view as a person sees it, with what can be pressed.
func drawn(f *Form) ([]string, hit.Map) {
	view, m := hit.Scan(f.View(), "", nil)
	return strings.Split(ansi.Strip(view), "\n"), m
}

// press presses a cell of the form as drawn.
func press(t *testing.T, f *Form, x, y int) {
	t.Helper()
	rows, m := drawn(f)
	h, ok := m.Press(x, y)
	require.True(t, ok, "nothing to press at %d,%d in %q", x, y, rows)
	_, ok = f.Press(h)
	require.True(t, ok, "the form did not take %q", h.ID)
}

// cellOf is the cell where text is first drawn.
func cellOf(t *testing.T, f *Form, text string) (int, int) {
	t.Helper()
	rows, _ := drawn(f)
	for y, row := range rows {
		if i := strings.Index(row, text); i >= 0 {
			return lipgloss.Width(row[:i]), y
		}
	}
	t.Fatalf("%q is not drawn in %q", text, rows)
	return 0, 0
}

// pressOn presses cell d of text and types a ^ there.
func pressOn(t *testing.T, f *Form, text string, d int) {
	t.Helper()
	x, y := cellOf(t, f, text)
	press(t, f, x+d, y)
	f.Update(key("^"))
}

func named(fields ...*Field) *Form {
	f := NewForm(fields...)
	f.SetName("t")
	f.SetWidth(30)
	f.Init()
	return f
}

func TestAPressPutsTheCaretOnTheLetter(t *testing.T) {
	long := "organization:openfga#member-of-the-team"
	for name, tc := range map[string]struct {
		value, on string
		d         int
		want      string
	}{
		"a letter":         {"user:anne", "anne", 2, "user:an^ne"},
		"past the end":     {"user:anne", "anne", 9, "user:anne^"},
		"the bar's column": {"user:anne", "user", -2, "^user:anne"},
		"wide letters":     {"组织:anne", "织", 1, "组^织:anne"},
		"after wide ones":  {"组织:anne", "nn", 0, "组织:a^nne"},
	} {
		t.Run(name, func(t *testing.T) {
			f := named(New("User", ""), New("Other", ""))
			f.SetValues([]string{tc.value})
			f.FocusIndex(1)
			pressOn(t, f, tc.on, tc.d)
			assert.Equal(t, tc.want, f.Values()[0])
			assert.Zero(t, f.FocusedIndex())
		})
	}

	t.Run("a value scrolled out of sight at its start", func(t *testing.T) {
		f := named(New("User", ""))
		f.SetValues([]string{long}) // focused, so it shows the end
		f.Update(key("x"))
		f.Update(key("y"))
		pressOn(t, f, "team", 1)
		assert.Equal(t, strings.Replace(long, "team", "t^eam", 1)+"xy", f.Values()[0])
	})
	t.Run("a long value that was not being edited", func(t *testing.T) {
		f := named(New("First", ""), New("User", ""))
		f.SetValues([]string{"", long})
		before, _ := cellOf(t, f, "openfga")
		pressOn(t, f, "openfga", 4)
		assert.Equal(t, strings.Replace(long, "openfga", "open^fga", 1), f.Values()[1])
		after, _ := cellOf(t, f, "open^")
		assert.Equal(t, before, after, "the value stayed where it was")
	})
	t.Run("wide letters scrolled out of sight", func(t *testing.T) {
		wide := strings.Repeat("组", 30)
		for on, want := range map[string]string{"物": "织^物:x", "x": "织物:^x"} {
			f := named(New("User", ""))
			f.SetValues([]string{wide + "织物:x"})
			pressOn(t, f, on, 0)
			assert.Equal(t, wide+want, f.Values()[0])
		}
	})
	t.Run("a secret", func(t *testing.T) {
		f := named(New("Token", "").Secret())
		f.SetValues([]string{"s3cr3t"})
		x, y := cellOf(t, f, "••••••")
		press(t, f, x+2, y)
		f.Update(key("^"))
		assert.Equal(t, "s3^cr3t", f.Values()[0])
	})
}

func TestAPressPutsTheCaretInAnArea(t *testing.T) {
	value := "first line\nsecond one\nthird"
	f := named(New("Name", ""), NewArea("When", ""))
	f.SetValues([]string{"", value})
	pressOn(t, f, "second", 3)
	assert.Equal(t, strings.Replace(value, "second", "sec^ond", 1), f.Values()[1])
	pressOn(t, f, "third", 20)
	assert.Equal(t, strings.Replace(value, "second", "sec^ond", 1)+"^", f.Values()[1])

	t.Run("wrapped and scrolled", func(t *testing.T) {
		var words []string
		for _, w := range strings.Fields("aa bb cc dd ee ff gg hh ii jj kk ll mm nn oo pp qq rr") {
			words = append(words, strings.Repeat(w, 5))
		}
		value := strings.Join(words, " ")
		f := named(NewArea("When", ""))
		f.SetWidth(24)
		f.SetValues([]string{value})
		drawn(f)
		f.Update(key("!")) // typed at the end, so the last rows show
		before, _ := drawn(f)
		pressOn(t, f, "oooooooooo", 3)
		assert.Equal(t, strings.Replace(value, "oooooooooo", "ooo^ooooooo", 1)+"!", f.Values()[0])
		after, _ := drawn(f)
		assert.Equal(t, before[1][:4], after[1][:4], "the area did not scroll")
	})
	t.Run("wide letters", func(t *testing.T) {
		f := named(NewArea("When", ""))
		f.SetValues([]string{"组织 == x"})
		pressOn(t, f, "==", 0)
		assert.Equal(t, "组织 ^== x", f.Values()[0])
	})
}

func TestAPressOnALabelOnlyFocuses(t *testing.T) {
	f := named(New("User", ""), New("Object", ""), NewSelect("Method", []string{"a", "b"}, 0))
	f.SetValues([]string{"user:anne", "doc:1"})
	f.FocusIndex(1)
	f.SetCursor(1, 2)
	x, y := cellOf(t, f, "Object")
	press(t, f, x, y)
	assert.Equal(t, 2, f.Cursor(1), "the caret stays where it was")
	press(t, f, 1, 0)
	assert.Equal(t, 0, f.FocusedIndex())
	x, y = cellOf(t, f, "Method")
	press(t, f, x, y)
	assert.Equal(t, "a", f.Values()[2])
}

func TestAPressFlipsASwitchAndMovesASelectOn(t *testing.T) {
	f := named(New("User", ""), NewSwitch("Context", false), NewSelect("Method", []string{"none", "token"}, 0), NewToggle("Expect", "Allowed", "Denied", true))
	x, y := cellOf(t, f, "Context")
	press(t, f, x, y)
	assert.Equal(t, "true", f.Values()[1])
	assert.Equal(t, 1, f.FocusedIndex())
	for _, want := range []string{"token", "none"} {
		x, y = cellOf(t, f, "‹ "+f.Values()[2])
		press(t, f, x, y)
		assert.Equal(t, want, f.Values()[2])
	}
	x, y = cellOf(t, f, "Allowed")
	press(t, f, x, y)
	assert.Equal(t, "false", f.Values()[3])
}

func TestAPressTakesAShownCompletion(t *testing.T) {
	cands := []string{"team:", "tenant:", "user:"}
	form := func() *Form {
		f := named(NewSuggested("User", "user:anne"), New("Other", ""))
		f.SetSuggestions(0, cands)
		return f
	}
	t.Run("not from the empty input", func(t *testing.T) {
		f := form()
		for _, c := range cands {
			x, y := cellOf(t, f, c)
			press(t, f, x+1, y)
			assert.Empty(t, f.Values()[0], "the press on %q only places the caret", c)
		}
		f.Update(key("x"))
		assert.Equal(t, "x", f.Values()[0])
	})
	t.Run("from the matches line", func(t *testing.T) {
		f := form()
		f.Update(key("t"))
		assert.Equal(t, []string{"team:", "tenant:"}, f.Completions())
		rows, _ := drawn(f)
		x := lipgloss.Width(rows[2][:strings.Index(rows[2], "tenant:")])
		press(t, f, x, 2)
		assert.Equal(t, "tenant:", f.Values()[0])
		assert.Empty(t, f.Completions())
	})
	t.Run("from the ghost text", func(t *testing.T) {
		f := form()
		f.Update(key("u"))
		x, y := cellOf(t, f, "user:")
		press(t, f, x+1, y)
		assert.Equal(t, "u", f.Values()[0], "the cell after the value is the caret's")
		press(t, f, x+3, y)
		assert.Equal(t, "user:", f.Values()[0])
	})
	t.Run("drawn by the caller", func(t *testing.T) {
		f := form()
		_, ok := f.Press(hit.Hit{ID: "fill:t:2"})
		assert.True(t, ok)
		assert.Equal(t, "user:", f.Values()[0])
	})
}

func TestAFormTakesOnlyItsOwnRegions(t *testing.T) {
	f := named(New("User", ""))
	for _, id := range []string{"field:other:0", "field:t:7", "fill:t:0", "key:t", "field:t:x"} {
		_, ok := f.Press(hit.Hit{ID: id})
		assert.False(t, ok, id)
	}

	plain := NewForm(NewSuggested("User", ""), NewSwitch("Context", false))
	plain.SetWidth(30)
	plain.Init()
	plain.SetSuggestions(0, []string{"team:", "user:"})
	_, m := drawn(plain)
	assert.Empty(t, m.IDs())
}

func TestDirty(t *testing.T) {
	f := NewForm(New("User", ""), NewSwitch("Context", true), NewSelect("Method", []string{"a", "b"}, 1))
	f.Init()
	assert.False(t, f.Dirty())
	f.Update(key("x"))
	assert.True(t, f.Dirty())
	f.SetValues([]string{"user:anne"})
	assert.False(t, f.Dirty())
	f.FocusIndex(1)
	f.Update(key(" "))
	assert.True(t, f.Dirty())
	f.Update(key(" "))
	assert.False(t, f.Dirty())
}

func TestWheelScrollsWithoutMovingTheFocus(t *testing.T) {
	f := named(New("One", ""), New("Two", ""), New("Three", ""), New("Four", ""))
	f.SetHeight(5)
	top, _ := drawn(f)
	f.Wheel(3)
	rows, _ := drawn(f)
	assert.Equal(t, "Two", strings.TrimSpace(rows[0]))
	assert.Len(t, rows, 5)
	assert.Equal(t, 0, f.FocusedIndex())
	f.Wheel(100)
	rows, _ = drawn(f)
	assert.Contains(t, strings.Join(rows, "\n"), "Four")

	// A press leaves the window where it is.
	x, y := cellOf(t, f, "Three")
	press(t, f, x, y)
	after, _ := drawn(f)
	assert.Equal(t, y, strings.Count(strings.Join(after[:y+1], "\n"), "\n"))
	assert.Equal(t, "Three", strings.TrimSpace(after[y]))

	f.Wheel(-100)
	rows, _ = drawn(f)
	assert.Equal(t, strings.TrimSpace(top[0]), strings.TrimSpace(rows[0]))
	f.Update(key("a"))
	rows, _ = drawn(f)
	assert.Contains(t, strings.Join(rows, "\n"), "▎ a", "typing brings the field back")
}

func TestAPressInAScrolledWindowFindsTheRow(t *testing.T) {
	f := named(New("One", ""), NewArea("When", ""))
	f.SetValues([]string{"", "aaa\nbbb\nccc"})
	f.SetHeight(3)
	f.FocusIndex(1)
	f.Wheel(5) // the label is above the window
	pressOn(t, f, "bbb", 1)
	assert.Equal(t, "aaa\nb^bb\nccc", f.Values()[1])
}

func TestSetRowDrawsFieldsSideBySide(t *testing.T) {
	f := NewForm(New("User", "user:anne"), New("Relation", "viewer"), New("Object", "doc:1").WithValidate(vNever), NewSwitch("Context", false))
	f.SetName("t")
	f.SetRow(1, 1, 1)
	f.SetWidth(90)
	f.Init()
	rows, _ := drawn(f)
	require.Len(t, rows, 4, "%q", rows)
	assert.Regexp(t, `^ +User +Relation +Object *$`, rows[0])
	assert.Regexp(t, `^▎ user:anne +viewer +doc:1 *$`, rows[1])
	for i, label := range []string{"User", "Relation", "Object"} { // columns of 28, 28 and 30
		mid := lipgloss.Width(rows[0][:strings.Index(rows[0], label)]) + len(label)/2
		assert.InDelta(t, i*30+14, mid, 1, "%s stands over the middle of its column", label)
	}

	x, y := cellOf(t, f, "viewer")
	press(t, f, x, y)
	f.Update(key("r"))
	assert.Equal(t, "r", f.Values()[1])
	drawn(f)
	assert.Equal(t, 1, f.FieldAt(y))

	f.SetValues([]string{"user:bob", "owner", "doc:2"})
	pressOn(t, f, "doc:2", 2)
	assert.Equal(t, "do^c:2", f.Values()[2])
	f.Update(key("tab"))
	rows, _ = drawn(f)
	assert.Contains(t, rows[2], "✗ no", "the error sits under its own field")
	assert.Greater(t, lipgloss.Width(rows[2][:strings.Index(rows[2], "✗")]), 58)
	for _, row := range rows {
		assert.LessOrEqual(t, lipgloss.Width(row), 90, row)
	}

	// Three columns of 18 and two gaps need 58.
	f.SetWidth(58)
	rows, _ = drawn(f)
	assert.Contains(t, rows[0], "Object")
	f.SetWidth(57)
	rows, _ = drawn(f)
	assert.NotContains(t, rows[0], "Relation")
	assert.Regexp(t, `^User *$`, rows[0], "a label over a field of its own stands at its left")
}

// The shares say how wide each field is, and the row folds up as soon as the
// narrowest would get too little.
func TestSetRowSharesOutTheWidth(t *testing.T) {
	f := NewForm(New("User", ""), New("Relation", ""), New("Object", ""))
	f.SetName("t")
	f.SetRow(30, 20, 32)
	f.Init()
	f.SetWidth(86) // two gaps, and one column a share
	assert.Equal(t, []int{30, 20, 32}, []int{f.columnWidth(0), f.columnWidth(1), f.columnWidth(2)})
	for width := 1; width <= 200; width++ {
		f.SetWidth(width)
		sum := 0
		for i := range 3 {
			sum += f.columnWidth(i)
		}
		require.Equal(t, width-2*columnGap, sum, "width %d", width)
		rows, _ := drawn(f)
		beside := strings.Contains(rows[0], "Relation")
		require.Equal(t, f.columnWidth(1) >= columnMin, beside, "width %d", width)
		if width < columnMin {
			continue
		}
		for _, row := range rows {
			require.LessOrEqual(t, lipgloss.Width(row), width, "width %d: %q", width, row)
		}
	}
}

func TestInputsAreFilledAcrossTheirWidth(t *testing.T) {
	f := NewForm(New("User", "user:anne"), NewArea("When", ""), New("Object", ""))
	f.SetWidth(30)
	f.Init()
	view := f.View()
	for i, row := range strings.Split(view, "\n") {
		filled := strings.Contains(row, "48;2;")
		if input := i == 1 || i == 4 || i == 7; input {
			assert.True(t, filled, "row %d", i)
			assert.Equal(t, 30, lipgloss.Width(row), "row %d", i)
		} else {
			assert.False(t, filled, "row %d: %q", i, row)
		}
	}
}

// The input being typed in is a step brighter than the others.
func TestTheFocusedInputIsBrighter(t *testing.T) {
	f := NewForm(New("User", "user:anne"), New("Object", "repo:x"))
	f.SetWidth(30)
	f.Init()
	painted := func(c color.Color) string {
		pre, _, _ := strings.Cut(lipgloss.NewStyle().Background(c).Render("x"), "x")
		return pre
	}
	rows := strings.Split(f.View(), "\n")
	assert.Contains(t, rows[1], painted(style.BgHighlight))
	assert.NotContains(t, rows[1], painted(style.BgRaised))
	assert.Contains(t, rows[4], painted(style.BgRaised))
	assert.NotContains(t, rows[4], painted(style.BgHighlight))

	f.Blur()
	assert.NotContains(t, f.View(), painted(style.BgHighlight), "a resting form has no brighter input")
}

func TestMonoBracketsTheInputs(t *testing.T) {
	style.Apply(theme.Mono())
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() {
		style.Apply(theme.Default())
		icons.Apply(icons.ModeNerdFont)
	})
	f := NewForm(New("User", ""), New("Object", ""))
	f.SetWidth(20)
	f.Init()
	f.SetValues([]string{"user:anne", "doc:1"})
	rows, _ := drawn(f)
	assert.Equal(t, "|[user:anne        ]", rows[1])
	assert.Equal(t, " [doc:1            ]", rows[4])
}

func TestAPressOnTheFocusedFieldKeepsItsError(t *testing.T) {
	for name, rest := range map[string]bool{"being edited": false, "resting": true} {
		t.Run(name, func(t *testing.T) {
			f := named(New("User", "").WithValidate(vNever))
			f.Update(key("enter"))
			if rest {
				f.Blur()
			}
			for _, y := range []int{0, 1} {
				press(t, f, 3, y)
				rows, _ := drawn(f)
				assert.Contains(t, strings.Join(rows, "\n"), "✗ no", "row %d", y)
			}
		})
	}
}

func TestAPressOnARestingFormTakesTheKeyboard(t *testing.T) {
	f := named(New("User", ""), New("Object", ""))
	f.SetValues([]string{"user:anne", "doc:1"})
	f.Blur()
	pressOn(t, f, "anne", 2)
	assert.Equal(t, "user:an^ne", f.Values()[0])
}

func TestALabelPressEntersAFieldAsTabDoes(t *testing.T) {
	f := named(New("Other", ""), New("User", ""), NewArea("When", ""))
	f.SetValues([]string{"", "user:anne", "a\nb"})
	for label, want := range map[string]string{"User": "user:anne^", "When": "a\nb^"} {
		x, y := cellOf(t, f, label)
		press(t, f, x, y)
		f.Update(key("^"))
		assert.Equal(t, want, f.Values()[f.FocusedIndex()], label)
	}
}

func TestOnlyADrawnCompletionIsTaken(t *testing.T) {
	long := strings.Repeat("a", 40)
	f := named(NewSuggested("User", ""))
	f.SetSuggestions(0, []string{long})
	for range 26 { // fills the input
		f.Update(key("a"))
	}
	require.True(t, f.HasGhost())
	press(t, f, 29, 1) // the cell that closes the box
	assert.Equal(t, long[:26], f.Values()[0])
}

// The list of an empty field is all text: cut or whole, none of it is taken.
func TestTheEllipsisIsNoCandidate(t *testing.T) {
	for name, cands := range map[string][]string{
		"a list cut short":      {"team:", "organization:", "user:"},
		"the first one cut too": {"organization:of-the-team", "user:"},
	} {
		t.Run(name, func(t *testing.T) {
			f := named(NewSuggested("User", ""))
			f.SetWidth(20)
			f.SetSuggestions(0, cands)
			x, y := cellOf(t, f, "…")
			press(t, f, x, y)
			assert.Empty(t, f.Values()[0])
			press(t, f, x-1, y)
			assert.Empty(t, f.Values()[0], "nor do the letters before it")
		})
	}
}

func TestANewSizeEndsThePin(t *testing.T) {
	form := func() *Form {
		f := named(New("One", ""), New("Two", ""), New("Three", ""), New("Four", ""))
		f.SetHeight(5)
		drawn(f)
		f.Wheel(100)
		return f
	}
	focusShown := func(f *Form) bool {
		rows, _ := drawn(f)
		return slices.ContainsFunc(rows, func(r string) bool { return strings.TrimSpace(r) == "One" })
	}

	f := form()
	f.SetWidth(30)
	f.SetHeight(1 << 20) // measuring between two frames
	drawn(f)
	f.SetHeight(5)
	assert.False(t, focusShown(f), "the same size again keeps the window")

	f.SetHeight(6)
	assert.True(t, focusShown(f))
	f = form()
	f.SetWidth(40)
	assert.True(t, focusShown(f))
}

func TestMarkDirtyOutlivesPuttingTextBack(t *testing.T) {
	f := NewForm(New("User", ""))
	f.SetValues([]string{"user:anne"})
	f.MarkDirty()
	f.Init()
	assert.True(t, f.Dirty())
	f.SetValues([]string{"user:bob"})
	assert.False(t, f.Dirty())
	f.MarkDirty()
	f.Reset()
	assert.False(t, f.Dirty())
}

func vNever(string) error { return errors.New("no") }

func TestAPressOnALoneCompletionsNoteTakesIt(t *testing.T) {
	f := named(New("Relation", ""))
	f.SetSuggestions(0, []string{"writer", "reader"})
	f.SetSuggestionNotes(0, map[string]string{"writer": "repo"})
	for _, r := range "wri" {
		f.Update(key(string(r)))
	}
	x, y := cellOf(t, f, "repo")
	press(t, f, x+1, y)
	assert.Equal(t, "writer", f.Values()[0])
}

// A press on a mark puts the caret before it, never among its letters.
func TestAPressOnAMarkPutsTheCaretBeforeIt(t *testing.T) {
	for kind, fl := range map[string]*Field{"text": New("User", ""), "area": NewArea("Context", "")} {
		t.Run(kind, func(t *testing.T) {
			f := NewForm(fl)
			f.SetWidth(60)
			f.Init()
			f.SetName("f")
			f.SetValues([]string{"ab\u200bcd"})
			x, y := cellOf(t, f, "U+200B")
			press(t, f, x+2, y)
			assert.Equal(t, 2, f.Cursor(0))
			typed(f, "-")
			assert.Equal(t, "ab-\u200bcd", f.Values()[0])
		})
	}
}

// Widths of a sentence go by place, and enter follows the places too.
func TestASentenceInAnotherOrder(t *testing.T) {
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	build := func() *Form {
		f := NewForm(New("User", ""), New("Object", ""), New("Relation", ""))
		f.SetWidth(80)
		f.SetSentence([]string{"", " is ", " of ", ""}, []int{20, 10, 30}, 0, 2, 1)
		f.Init()
		return f
	}
	f := build()
	assert.Equal(t, 30-4, f.fields[1].in.Width(), "the object is drawn last")
	assert.Equal(t, 10-4, f.fields[2].in.Width(), "the relation is drawn second")

	for i, want := range []int{2, 1} {
		f.Update(enter)
		assert.Equal(t, want, f.focus)
		at, of := f.Position()
		assert.Equal(t, []int{i + 2, 3}, []int{at, of})
		assert.False(t, f.Completed())
	}
	f.Update(enter)
	assert.True(t, f.Completed(), "enter on the field drawn last submits")
}

func TestAPressOnACompletionKeepsItsHiddenCharacter(t *testing.T) {
	f := NewForm(NewSuggested("User", ""))
	f.SetWidth(60)
	f.SetName("f")
	f.SetSuggestions(0, []string{"user:anne\u200b", "user:bob"})
	f.Init()
	_, ok := f.Press(hit.Hit{ID: "fill:f:0"})
	assert.True(t, ok)
	assert.Equal(t, "user:anne\u200b", f.Values()[0])
}
