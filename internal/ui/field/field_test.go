package field

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	binding "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func ctrlS() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl} }

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "alt+enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	default:
		r := []rune(s)[0]
		return tea.KeyPressMsg{Code: r, Text: s}
	}
}

// The focused field is marked by a bold primary label and the bar; a label is
// never painted, only the inputs are.
func TestFocusedFieldIsACyanLabelNotABackground(t *testing.T) {
	f := NewForm(New("Alpha", "aa"), New("Beta", "bb"), NewArea("Gamma", ""))
	f.SetWidth(40)
	f.Init() // focuses "Alpha"
	out := f.View()
	for _, ln := range strings.Split(out, "\n") {
		plain := ansi.Strip(ln)
		bold := strings.Contains(ln, "\x1b[1;") || strings.Contains(ln, "\x1b[1m")
		label := strings.Contains(plain, "Alpha") || strings.Contains(plain, "Beta") || strings.Contains(plain, "Gamma")
		switch {
		case label && (strings.Contains(ln, "\x1b[48;") || strings.Contains(ln, ";48;")):
			t.Fatalf("a label is painted: %q", ln)
		case strings.Contains(plain, "Alpha") && !bold:
			t.Fatalf("the focused label should be bold: %q", ln)
		case strings.Contains(plain, "Beta") && bold:
			t.Fatalf("an unfocused label must not be bold: %q", ln)
		}
	}
}

func TestFormCompletesWithValues(t *testing.T) {
	f := NewForm(New("User", "user:anne"), New("Relation", "viewer"))
	f.SetWidth(40)
	f.Init()
	for _, k := range []string{"a", "tab", "b", "enter"} {
		f.Update(key(k))
	}
	if !f.Completed() {
		t.Fatal("form should be completed after enter with valid values")
	}
	got := f.Values()
	if got[0] != "a" || got[1] != "b" {
		t.Fatalf("values = %v, want [a b]", got)
	}
}

func TestValidationBlocksCompletion(t *testing.T) {
	f := NewForm(New("User", "").WithValidate(func(s string) error {
		if !strings.Contains(s, ":") {
			return errors.New("must be type:id")
		}
		return nil
	}))
	f.SetWidth(40)
	f.Init()
	f.Update(key("a"))
	f.Update(key("enter"))
	if f.Completed() {
		t.Fatal("form must not complete with invalid value")
	}
	if !strings.Contains(f.View(), "must be type:id") {
		t.Fatal("validation error should render in view")
	}
}

func TestSetValuesFillsFields(t *testing.T) {
	f := NewForm(New("User", ""), New("Relation", ""), New("Object", ""))
	f.SetWidth(40)
	f.Init()
	f.SetValues([]string{"user:anne", "viewer"}) // fewer vals than fields
	got := f.Values()
	if got[0] != "user:anne" || got[1] != "viewer" || got[2] != "" {
		t.Fatalf("values = %v, want [user:anne viewer \"\"]", got)
	}
}

func TestSetValuesSanitizesTerminalControls(t *testing.T) {
	f := NewForm(New("Name", ""))
	attack := "\x1b]52;c;YXR0YWNr\x07"
	f.SetValues([]string{"before" + attack + "after"})
	got := f.Values()[0]
	if strings.Contains(got, attack) || strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("field retained terminal controls: %q", got)
	}
}

// TestInsertSanitizesTerminalControls guards the same invariant as
// TestSetValuesSanitizesTerminalControls, but for Insert's own write path:
// Field.insert must run text through style.SanitizeTerminal rather than
// writing it straight into the textinput, or a Unicode bidi-override rune
// (invisible on screen, reordering what is displayed) and CSI residue that
// bubbles' own textinput leaves behind would both survive a paste.
func TestInsertSanitizesTerminalControls(t *testing.T) {
	f := NewForm(New("Name", ""))
	f.Insert(0, "doc\u202egnp")
	if got := f.Values()[0]; got != "docgnp" {
		t.Fatalf("field retained a bidi-override rune: %q", got)
	}
}

func TestFocusedInputStartsAtCursor(t *testing.T) {
	f := NewForm(New("User", "user:anne"), New("Relation", "viewer"))
	f.SetWidth(40)
	f.Init()
	lines := strings.Split(ansi.Strip(f.View()), "\n")
	if strings.Contains(lines[1], "▐▌") {
		t.Fatalf("focused input line should have no accent bar, got %q", lines[1])
	}
	for _, k := range []string{"a", "tab", "b", "enter"} {
		f.Update(key(k))
	}
	if !f.Completed() {
		t.Fatal("form should still complete")
	}
}

func TestToggleFieldFlips(t *testing.T) {
	f := NewForm(New("User", "user:anne"), NewToggle("Expect", "Allowed", "Denied", true))
	f.SetWidth(40)
	f.Init()
	f.Update(key("tab")) // focus the toggle
	if got := f.Values()[1]; got != "true" {
		t.Fatalf("toggle should start true, got %q", got)
	}
	f.Update(key(" ")) // flip
	if got := f.Values()[1]; got != "false" {
		t.Fatalf("space should flip the toggle to false, got %q", got)
	}
	f.Update(key(" ")) // flip back
	if got := f.Values()[1]; got != "true" {
		t.Fatalf("space should flip the toggle back to true, got %q", got)
	}
	if v := ansi.Strip(f.View()); !strings.Contains(v, "Allowed") || !strings.Contains(v, "Denied") {
		t.Fatalf("toggle view should show both choice labels, got %q", v)
	}
}

// TUI-16: a Secret() field must mask its input in the rendered view (no
// cleartext token on screen) while still returning the real value to the form.
func TestSecretFieldMasksButKeepsValue(t *testing.T) {
	f := NewForm(New("API token", "token").Secret())
	f.SetWidth(40)
	f.Init()
	for _, ch := range "s3cr3t" {
		f.Update(key(string(ch)))
	}
	view := ansi.Strip(f.View())
	if strings.Contains(view, "s3cr3t") {
		t.Fatalf("secret field must not echo the token in cleartext, got:\n%s", view)
	}
	if !strings.Contains(view, "••••••") {
		t.Fatalf("secret field should render a dot mask, got:\n%s", view)
	}
	if got := f.Values()[0]; got != "s3cr3t" {
		t.Fatalf("secret field should still yield its real value, got %q", got)
	}
}

func TestResetClearsState(t *testing.T) {
	f := NewForm(New("User", ""))
	f.SetWidth(40)
	f.Init()
	f.Update(key("a"))
	f.Update(key("enter"))
	f.Reset()
	if f.Completed() || f.Values()[0] != "" {
		t.Fatal("reset should clear completion and values")
	}
}

func TestResumePreservesCompletedValues(t *testing.T) {
	f := NewForm(New("User", ""))
	f.SetWidth(40)
	f.Init()
	f.Update(key("a"))
	f.Update(key("enter"))
	f.Resume()
	if f.Completed() {
		t.Fatal("resumed form should accept corrections")
	}
	if got := f.Values()[0]; got != "a" {
		t.Fatalf("resumed value = %q, want preserved input", got)
	}
}

func TestFormViewportFollowsFocusAndValidationError(t *testing.T) {
	fields := []*Field{
		New("One", ""),
		New("Two", ""),
		New("Three", "").WithValidate(func(string) error { return errors.New("three is invalid") }),
		New("Four", ""),
	}
	f := NewForm(fields...)
	f.SetWidth(30)
	f.SetHeight(2) // the minimum dialog content budget at a 40x10 terminal
	f.Init()
	f.FocusIndex(2)
	view := ansi.Strip(f.View())
	if len(strings.Split(view, "\n")) > 2 || !strings.Contains(view, "Three") {
		t.Fatalf("clamped viewport must show focused field:\n%s", view)
	}
	f.Update(key("enter")) // advance
	f.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	view = ansi.Strip(f.View())
	if len(strings.Split(view, "\n")) > 2 || !strings.Contains(view, "three is invalid") {
		t.Fatalf("validation should focus and reveal the first error:\n%s", view)
	}
}

// A12: the tuple form hides its last field unless a condition is written, and
// moveFocus wraps past hidden fields, so enter measured from the last field
// alone went round and round and never submitted.
func TestEnterOnTheLastVisibleFieldSubmits(t *testing.T) {
	f := NewForm(New("a", ""), New("b", ""), New("c", ""))
	f.SetVisible(2, false)
	f.Init()
	f.Update(key("tab"))
	f.Update(key("enter"))
	if !f.Completed() {
		t.Fatalf("focus = %d, want the form submitted from the last visible field", f.FocusedIndex())
	}
}

// A hidden field does not apply, so its value cannot hold the form back: a
// failing validator there sent focus to a field nobody could see, and enter
// never got out.
func TestAHiddenInvalidFieldDoesNotBlockTheSubmit(t *testing.T) {
	f := NewForm(
		New("a", ""),
		New("b", ""),
		New("c", "").WithValidate(func(string) error { return errors.New("c is invalid") }),
	)
	f.SetVisible(2, false)
	f.Init()
	f.Update(key("tab"))
	f.Update(key("enter"))
	if !f.Completed() {
		t.Fatalf("focus = %d, want the form submitted past the hidden invalid field", f.FocusedIndex())
	}
}

// textinput works out which part of a long value is on screen when its caret
// moves, not when its width changes, so a value set before the form had a
// width, or one windowed for a wider form, drew past the edge after a resize.
func TestAResizeRewindowsALongValue(t *testing.T) {
	long := "organization:" + strings.Repeat("x", 300)
	for _, c := range []struct {
		name  string
		first int // the width the value was set at; 0 is none yet
	}{{"filled before it had a width", 0}, {"shrunk from 120", 120}} {
		t.Run(c.name, func(t *testing.T) {
			f := NewForm(New("Object", ""))
			f.Init()
			if c.first > 0 {
				f.SetWidth(c.first)
			}
			f.SetValues([]string{long})
			f.SetCursor(0, 20)
			f.SetWidth(40)
			for i, line := range strings.Split(f.View(), "\n") {
				if w := lipgloss.Width(line); w > 40 {
					t.Fatalf("line %d is %d cells wide at width 40", i, w)
				}
			}
			if got := f.Cursor(0); got != 20 {
				t.Fatalf("caret = %d, want it left at 20", got)
			}
			if got := f.Values()[0]; got != long {
				t.Fatalf("the value changed: %d bytes, want %d", len(got), len(long))
			}
		})
	}
}

// A tab shows as a space, so the words it separates stay apart, and Source
// gives back the value as set until the user edits it.
func TestAnAreaShowsATabAsASpaceAndGivesBackItsSource(t *testing.T) {
	const when = "input.enabled\tand\tinput.admin"
	f := NewForm(NewArea("When", ""), New("Name", ""))
	f.Init()
	f.SetValues([]string{when, "r\x1b[2J"})
	if got := f.Values()[0]; got != "input.enabled and input.admin" {
		t.Fatalf("value = %q, want the tabs shown as spaces", got)
	}
	if f.Source(0) != when || f.Source(1) != "r\x1b[2J" {
		t.Fatalf("source = %q, %q; want the values as set", f.Source(0), f.Source(1))
	}
	f.SetCursor(0, 0)
	f.Insert(0, "x")
	if got := f.Source(0); got != "xinput.enabled and input.admin" {
		t.Fatalf("source = %q, want the edit", got)
	}
	// Undoing the edit gives the value as set back, not the text shown.
	f.SetCursor(0, 1)
	f.Update(key("backspace"))
	if got := f.Source(0); got != when {
		t.Fatalf("source = %q after the undo, want %q", got, when)
	}
	f.Reset()
	if got := f.Source(0); got != "" {
		t.Fatalf("source = %q after Reset", got)
	}
}

// An area keeps its line breaks, and its caret is a rune offset into the
// whole value, newlines included, like a text field's.
func TestAnAreaKeepsLinesAndInsertsAtTheCaret(t *testing.T) {
	f := NewForm(NewArea("When", ""))
	f.Init()
	f.SetValues([]string{"ab\ncd\x1b[2J"})
	if got := f.Values()[0]; got != "ab\ncd" {
		t.Fatalf("value = %q, want the lines kept and the control dropped", got)
	}
	f.SetCursor(0, 4)
	if got := f.Cursor(0); got != 4 {
		t.Fatalf("cursor = %d, want 4", got)
	}
	f.Insert(0, "X\u202e")
	if got := f.Values()[0]; got != "ab\ncXd" || f.Cursor(0) != 5 {
		t.Fatalf("value = %q, cursor = %d", got, f.Cursor(0))
	}
	f.Update(key("alt+enter"))
	f.Update(key("y"))
	if got := f.Values()[0]; got != "ab\ncX\nyd" {
		t.Fatalf("value = %q, want alt+enter to start a line", got)
	}
}

// Up and down move between an area's lines, and leave it only from its first
// or last line.
func TestUpAndDownLeaveAnAreaOnlyFromItsEdges(t *testing.T) {
	f := NewForm(New("Name", ""), NewArea("When", ""), New("After", ""))
	f.Init()
	f.SetValues([]string{"", "one\ntwo"})
	f.Update(key("down"))
	if f.FocusedIndex() != 1 {
		t.Fatalf("focus = %d, want the area", f.FocusedIndex())
	}
	f.Update(key("up"))
	if f.FocusedIndex() != 1 || f.Cursor(1) > len("one") {
		t.Fatalf("focus = %d, cursor = %d; want the area's first line", f.FocusedIndex(), f.Cursor(1))
	}
	f.Update(key("down"))
	if f.FocusedIndex() != 1 || f.Cursor(1) < len("one\n") {
		t.Fatalf("focus = %d, cursor = %d; want the area's second line", f.FocusedIndex(), f.Cursor(1))
	}
	f.Update(key("down"))
	if f.FocusedIndex() != 2 {
		t.Fatalf("focus = %d, want the field after the area", f.FocusedIndex())
	}
}

func TestFormPositionCountsVisibleFields(t *testing.T) {
	f := NewForm(New("A", ""), New("B", ""), New("C", ""))
	f.Init()
	if at, of := f.Position(); at != 1 || of != 3 {
		t.Fatalf("position = %d/%d, want 1/3", at, of)
	}
	f.SetVisible(1, false)
	f.FocusIndex(2)
	if at, of := f.Position(); at != 2 || of != 2 {
		t.Fatalf("position with a hidden field = %d/%d, want 2/2", at, of)
	}
}

// sgrParamsBefore returns the SGR parameters of the escape sequences that
// directly precede text in out (the style the text is drawn in).
func sgrParamsBefore(t *testing.T, out, text string) []string {
	t.Helper()
	i := strings.Index(out, text)
	if i < 0 {
		t.Fatalf("%q not found in %q", text, out)
	}
	run := regexp.MustCompile(`(?:\x1b\[[0-9;]*m)+$`).FindString(out[:i])
	var params []string
	for _, seq := range regexp.MustCompile(`\x1b\[([0-9;]*)m`).FindAllStringSubmatch(run, -1) {
		params = append(params, strings.Split(seq[1], ";")...)
	}
	return params
}

func hasParam(params []string, want string) bool {
	for _, p := range params {
		if p == want {
			return true
		}
	}
	return false
}

func TestPlaceholderIsItalicAndFaint(t *testing.T) {
	f := NewForm(New("User", "e.g. user:anne"))
	f.SetWidth(40)
	out := f.View() // unfocused: the placeholder is one unbroken run
	params := sgrParamsBefore(t, out, ".g. user:anne")
	if !hasParam(params, "3") {
		t.Errorf("placeholder is not italic (SGR params %v): %q", params, out)
	}
}

func TestNewExamplePrefixesEg(t *testing.T) {
	f := NewForm(NewExample("User", "user:anne"))
	f.SetWidth(40)
	f.Init()
	if !strings.Contains(ansi.Strip(f.View()), "e.g. user:anne") {
		t.Fatalf("example placeholder missing: %q", ansi.Strip(f.View()))
	}
}

func TestPlaceholderDistinguishableInMono(t *testing.T) {
	style.Apply(theme.Mono())
	t.Cleanup(func() { style.Apply(theme.Default()) })
	f := NewForm(New("User", "e.g. user:anne"))
	f.SetWidth(40)
	out := f.View()
	params := sgrParamsBefore(t, out, ".g. user:anne")
	if !hasParam(params, "2") || !hasParam(params, "3") {
		t.Errorf("mono placeholder must be faint (2) and italic (3), got SGR params %v: %q", params, out)
	}
	if hasParam(params, "38") {
		t.Errorf("mono placeholder carries a foreground colour: %v", params)
	}
}

func TestFormBlurHidesCursorUntilRefocused(t *testing.T) {
	f := NewForm(New("A", "a"), New("B", "b"))
	f.SetWidth(20)
	f.Init()
	if !strings.Contains(f.View(), "\x1b[7") {
		t.Fatalf("focused form should draw a caret: %q", f.View())
	}
	f.Blur()
	if strings.Contains(f.View(), "\x1b[7") {
		t.Fatalf("blurred form must draw no caret: %q", f.View())
	}
	if f.FocusedIndex() != 0 {
		t.Fatal("Blur must not move focus")
	}
	f.FocusIndex(0)
	if !strings.Contains(f.View(), "\x1b[7") {
		t.Fatal("FocusIndex should restore the caret")
	}
}

// A blurred form keeps its focus index but draws no label as focused, until
// something focuses it again.
func TestBlurredFormDrawsNoFocusedLabel(t *testing.T) {
	plain := func(f *Form) string {
		f.Blur()
		return f.View()
	}
	f := NewForm(New("A", "a"), New("B", "b"))
	f.SetWidth(20)
	f.Init()
	label := lipgloss.NewStyle().Foreground(style.Primary).Bold(true).Width(20).Render("A")
	muted := lipgloss.NewStyle().Foreground(style.Muted).Width(20).Render("A")
	for name, focus := range map[string]func(){
		"FocusIndex": func() { f.FocusIndex(0) },
		"Init":       func() { f.Init() },
		"Resume":     func() { f.Resume() },
	} {
		if got := plain(f); strings.Contains(got, label) || !strings.Contains(got, muted) {
			t.Fatalf("%s: blurred form draws a focused label: %q", name, got)
		}
		focus()
		if got := f.View(); !strings.Contains(got, label) {
			t.Fatalf("%s did not bring the focused label back: %q", name, got)
		}
	}
}

func TestFieldSuggestionAcceptRight(t *testing.T) {
	right := tea.KeyPressMsg{Code: tea.KeyRight}
	mk := func() (*Form, *Field) {
		fl := New("A", "")
		f := NewForm(fl, New("B", ""))
		f.SetWidth(40)
		f.Init()
		f.SetSuggestions(0, []string{"team:", "tenant:", "user:"})
		f.Insert(0, "te")
		return f, fl
	}
	f, _ := mk()
	f.Update(right)
	if got := f.Values()[0]; got != "team:" {
		t.Fatalf("right at end: value %q, want team:", got)
	}

	f, _ = mk()
	f.SetCursor(0, 1)
	f.Update(right)
	if got := f.Values()[0]; got != "te" {
		t.Fatalf("right mid-text must not accept: %q", got)
	}
	if got := f.Cursor(0); got != 2 {
		t.Fatalf("right mid-text must move the cursor: %d", got)
	}

	f, _ = mk()
	f.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	f.Update(right)
	if got := f.Values()[0]; got != "tenant:" {
		t.Fatalf("ctrl+n then right: %q, want tenant:", got)
	}
}

func TestFieldSuggestionKeysNotSwallowed(t *testing.T) {
	f := NewForm(New("A", ""), New("B", ""))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"team:", "user:"})
	km := f.fields[0].in.KeyMap
	for name, b := range map[string]binding.Binding{"accept": km.AcceptSuggestion, "next": km.NextSuggestion, "prev": km.PrevSuggestion} {
		for _, k := range []string{"tab", "shift+tab", "up", "down"} {
			for _, bk := range b.Keys() {
				if bk == k {
					t.Fatalf("%s suggestion binding must not use %q", name, k)
				}
			}
		}
	}
	f.Insert(0, "t")
	f.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if f.FocusedIndex() != 1 {
		t.Fatalf("down must move focus, at %d", f.FocusedIndex())
	}
	f.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	f.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	f.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if f.FocusedIndex() != 0 {
		t.Fatalf("tab then shift+tab must return to 0, at %d", f.FocusedIndex())
	}
	if got := f.Values()[0]; got != "t" {
		t.Fatalf("value changed to %q", got)
	}
}

func TestFieldSuggestionsClearedLeaveNoGhost(t *testing.T) {
	f := NewForm(New("A", ""))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"member", "manager"})
	f.Insert(0, "me")
	if !strings.Contains(ansi.Strip(f.View()), "mber") {
		t.Fatalf("ghost expected before clearing:\n%s", ansi.Strip(f.View()))
	}
	f.SetSuggestions(0, nil)
	if v := ansi.Strip(f.View()); strings.Contains(v, "mber") {
		t.Fatalf("stale ghost after clearing:\n%s", v)
	}
	f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := f.Values()[0]; got != "me" {
		t.Fatalf("right accepted a cleared suggestion: %q", got)
	}
}

func TestFieldWithoutSuggestionsUnchanged(t *testing.T) {
	f := NewForm(New("A", ""), New("B", ""))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(5, []string{"x"}) // out of range: no-op
	f.Insert(0, "te")
	f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := f.Values()[0]; got != "te" {
		t.Fatalf("value %q", got)
	}
}

// Accepting takes the suggestion's spelling even when the typed text is the
// same length, so a name typed in the wrong case is corrected.
func TestAcceptRecasesEqualLengthMatch(t *testing.T) {
	f := NewForm(New("Type", ""))
	f.Init()
	f.SetSuggestions(0, []string{"Document"})
	for _, r := range "document" {
		f.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if !f.HasCompletion() {
		t.Fatal("a case-only match must count as a completion")
	}
	f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := f.Values()[0]; got != "Document" {
		t.Fatalf("value = %q, want Document", got)
	}
}

// Glyphs off: a select's caps are ASCII.
func TestSelectCapsFoldWithGlyphsOff(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	icons.Apply(icons.ModeOff)
	f := NewSelect("Auth", []string{"none", "token"}, 0)
	got := ansi.Strip(f.inputView(true))
	if !strings.Contains(got, "none >") || strings.Contains(got, "›") {
		t.Errorf("select caps: %q", got)
	}
}

// labelRows maps each label to the row it is drawn on.
func labelRows(view string, labels ...string) map[string]int {
	rows := map[string]int{}
	for i, l := range strings.Split(ansi.Strip(view), "\n") {
		for _, lb := range labels {
			if strings.TrimSpace(l) == lb {
				rows[lb] = i
			}
		}
	}
	return rows
}

// A form that offers completions or validates never moves a label: every
// field reserves its candidates row and its validation row whether or not it
// has focus, shows candidates or shows an error.
func TestFormLabelsNeverMove(t *testing.T) {
	bad := func(string) error { return errors.New("must be type:id (e.g. user:anne)") }
	f := NewForm(
		New("One", "").WithValidate(bad),
		New("Two", "").WithValidate(bad),
		New("Three", ""),
	)
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"alpha:", "alto:"})
	f.SetSuggestions(2, []string{"gamma", "gem"})
	labels := []string{"One", "Two", "Three"}
	var want map[string]int
	wantH := -1
	check := func(state string) {
		t.Helper()
		v := f.View()
		got := labelRows(v, labels...)
		if len(got) != 3 {
			t.Fatalf("%s: labels missing:\n%s", state, ansi.Strip(v))
		}
		if want == nil {
			want, wantH = got, lipgloss.Height(v)
		}
		for _, l := range labels {
			if got[l] != want[l] {
				t.Fatalf("%s: label %s on row %d, want %d:\n%s", state, l, got[l], want[l], ansi.Strip(v))
			}
		}
		if h := lipgloss.Height(v); h != wantH {
			t.Fatalf("%s: height %d, want %d:\n%s", state, h, wantH, ansi.Strip(v))
		}
	}
	for i := 0; i < 3; i++ {
		f.FocusIndex(i)
		check("focus " + strconv.Itoa(i))
		f.Update(key("a")) // candidates appear
		check("typing " + strconv.Itoa(i))
	}
	// Leaving a validated field with a value raises its error on blur.
	f.FocusIndex(1)
	f.Update(key("x"))
	f.FocusIndex(2)
	if !strings.Contains(ansi.Strip(f.View()), "must be type:id") {
		t.Fatalf("expected a validation message:\n%s", ansi.Strip(f.View()))
	}
	check("error on field 1")
	f.FocusIndex(1)
	check("error field focused")
}

func TestFormWithoutSuggestionsStaysCompact(t *testing.T) {
	f := NewForm(New("One", ""), New("Two", ""), New("Three", ""))
	f.SetWidth(40)
	f.Init()
	// label+input per field, one blank row between fields.
	if h := lipgloss.Height(f.View()); h != 3*2+2 {
		t.Fatalf("height = %d, want 8:\n%s", h, ansi.Strip(f.View()))
	}
}

func TestLongValidationMessageTruncatesToOneRow(t *testing.T) {
	long := strings.Repeat("very long message ", 10)
	f := NewForm(New("One", "").WithValidate(func(string) error { return errors.New(long) }), New("Two", ""))
	f.SetWidth(30)
	f.Init()
	f.Update(key("a"))
	f.Update(key("tab"))
	for _, l := range strings.Split(ansi.Strip(f.View()), "\n") {
		if lipgloss.Width(l) > 30 {
			t.Fatalf("line wider than the form: %q", l)
		}
	}
	if !strings.Contains(ansi.Strip(f.View()), "…") {
		t.Fatalf("want an ellipsis:\n%s", ansi.Strip(f.View()))
	}
	want := lipgloss.Height(f.View())
	f.FocusIndex(1)
	f.Update(key("tab"))
	if h := lipgloss.Height(f.View()); h != want {
		t.Fatalf("height changed %d -> %d", want, h)
	}
}

// A windowed form that offers completions keeps the focused field's candidates
// row in view as long as the window can hold it.
func TestWindowedFormKeepsCandidatesRowOfAValidatedField(t *testing.T) {
	ok := func(string) error { return nil }
	for _, h := range []int{3, 4, 5} { // 2 holds only the label and the input
		f := NewForm(New("One", "").WithValidate(ok), New("Two", "").WithValidate(ok), New("Three", ""))
		f.SetWidth(40)
		f.SetHeight(h)
		f.Init()
		f.SetSuggestions(0, []string{"alpha:", "alto:"})
		f.Update(key("a"))
		v := ansi.Strip(f.View())
		if lipgloss.Height(f.View()) > h || !strings.Contains(v, "alpha:  alto:") || !strings.Contains(v, "One") {
			t.Fatalf("height %d: want the label and the candidates in the window:\n%s", h, v)
		}
	}
}

// A windowed form does not open on the blank rows left under the field above
// (its validation row, candidates row and spacer) while fields wait below.
func TestWindowedFormDoesNotOpenOnBlankRows(t *testing.T) {
	ok := func(string) error { return nil }
	for _, h := range []int{3, 4, 5, 6} {
		f := NewForm(New("One", "").WithValidate(ok), New("Two", "").WithValidate(ok), New("Three", "").WithValidate(ok), New("Four", ""))
		f.SetWidth(40)
		f.SetHeight(h)
		f.Init()
		f.SetSuggestions(0, []string{"alpha:"})
		f.FocusIndex(1)
		lines := strings.Split(ansi.Strip(f.View()), "\n")
		if strings.TrimSpace(lines[0]) == "" || !strings.Contains(strings.Join(lines, "\n"), "Two") {
			t.Errorf("height %d: the window opens on a blank row or loses the focus:\n%s", h, strings.Join(lines, "\n"))
		}
	}
}

// A one-row window shows the focused input, where the user types; two rows
// show its label as well.
func TestWindowedFormOneRowShowsTheInput(t *testing.T) {
	for _, h := range []int{1, 2} {
		f := NewForm(New("One", ""), New("Two", ""), New("Three", ""))
		f.SetWidth(40)
		f.SetHeight(h)
		f.Init()
		f.FocusIndex(1)
		f.Update(key("z"))
		f.Update(key("q"))
		v := ansi.Strip(f.View())
		if lipgloss.Height(f.View()) != h || !strings.Contains(v, "zq") {
			t.Fatalf("height %d: want %d rows with the typed text:\n%s", h, h, v)
		}
		if has := strings.Contains(v, "Two"); has != (h == 2) {
			t.Fatalf("height %d: label shown = %v:\n%s", h, has, v)
		}
	}
}

func TestWindowedFormErrorKeepsInputAndMessage(t *testing.T) {
	long := "x is not a valid user, expected type:id such as user:anne"
	for _, h := range []int{1, 2} {
		f := NewForm(New("One", "").WithValidate(func(string) error { return errors.New(long) }), New("Two", ""))
		f.SetWidth(26)
		f.SetHeight(h)
		f.Init()
		f.Update(key("z"))
		f.Update(key("q"))
		f.Update(ctrlS())
		rows := strings.Split(ansi.Strip(f.View()), "\n")
		if len(rows) != h {
			t.Fatalf("height %d: %d rows:\n%s", h, len(rows), strings.Join(rows, "\n"))
		}
		for _, r := range rows {
			if ansi.StringWidth(r) > 26 {
				t.Fatalf("height %d: row wider than the form: %q", h, r)
			}
		}
		last := rows[h-1]
		if !strings.Contains(last, "x is not") || !strings.HasSuffix(strings.TrimSpace(last), "…") {
			t.Fatalf("height %d: error row = %q, want its start cut with an ellipsis", h, last)
		}
		if h == 2 && !strings.Contains(rows[0], "zq") {
			t.Fatalf("height 2: input row = %q, want the typed text", rows[0])
		}
	}
}

func TestWindowedFormErrorWithoutWidthIsNotEmpty(t *testing.T) {
	f := NewForm(New("One", "").WithValidate(func(string) error { return errors.New("bad") }), New("Two", ""))
	f.SetHeight(2)
	f.Init()
	f.Update(key("z"))
	f.Update(ctrlS())
	rows := strings.Split(ansi.Strip(f.View()), "\n")
	if len(rows) != 2 || !strings.Contains(rows[0], "z") || !strings.Contains(rows[1], "bad") {
		t.Fatalf("rows = %q, want the input and the error", rows)
	}
}

// Every field of a validated, completing form is three rows: label, input and
// one note row that holds the error, else the matches, else nothing.
func TestFormFieldIsOneNoteRowTall(t *testing.T) {
	bad := func(string) error { return errors.New("must be type:id") }
	build := func() *Form {
		f := NewForm(New("One", "").WithValidate(bad), New("Two", "").WithValidate(bad), New("Three", "").WithValidate(bad))
		f.SetWidth(40)
		f.Init()
		for i := 0; i < 3; i++ {
			f.SetSuggestions(i, []string{"alpha:", "alto:"})
		}
		return f
	}
	labels := []string{"One", "Two", "Three"}
	f := build()
	want := labelRows(f.View(), labels...)
	if want["One"] != 0 || want["Two"] != 3 || want["Three"] != 6 {
		t.Fatalf("label rows = %v, want 0, 3, 6", want)
	}
	check := func(state string) {
		t.Helper()
		v := f.View()
		if h := lipgloss.Height(v); h != 9 {
			t.Fatalf("%s: height %d, want 9:\n%s", state, h, ansi.Strip(v))
		}
		for l, r := range labelRows(v, labels...) {
			if r != want[l] {
				t.Fatalf("%s: %s on row %d, want %d", state, l, r, want[l])
			}
		}
	}
	check("unfocused")
	f.FocusIndex(0)
	check("focused")
	f.Update(key("a"))
	check("matches")
	rows := strings.Split(ansi.Strip(f.View()), "\n")
	if !strings.HasPrefix(rows[2], "  alpha:") {
		t.Fatalf("matches row = %q, want the matches in the input's column", rows[2])
	}
	f.Update(ctrlS()) // the error replaces the matches on the same row
	check("error")
	rows = strings.Split(ansi.Strip(f.View()), "\n")
	if !strings.HasPrefix(rows[2], "  ✗ must be type:id") {
		t.Fatalf("note row = %q, want the error", rows[2])
	}
}

func TestTextFieldCapsTypingAtTheLimit(t *testing.T) {
	big := strings.Repeat("é", 1<<19)
	f := NewForm(New("Name", ""))
	f.Insert(0, big)
	if n := len([]rune(f.Values()[0])); n != 256<<10 {
		t.Fatalf("insert kept %d runes, want %d", n, 256<<10)
	}
	g := NewForm(New("Name", ""))
	g.Init()
	g.Update(tea.PasteMsg{Content: big})
	if n := len([]rune(g.Values()[0])); n != 256<<10 {
		t.Fatalf("paste kept %d runes, want %d", n, 256<<10)
	}
	a := NewForm(NewArea("Expr", ""))
	a.Insert(0, strings.Repeat("é", 5000))
	if n := len([]rune(a.Values()[0])); n != 5000 {
		t.Fatalf("area kept %d runes, want 5000", n)
	}
}

func TestSecretFieldCapsAtTheSameLimit(t *testing.T) {
	f := NewForm(New("Token", "").Secret())
	f.Init()
	f.Update(tea.PasteMsg{Content: strings.Repeat("t", 20000)})
	if n := len(f.Values()[0]); n != 20000 {
		t.Fatalf("secret kept %d runes, want 20000", n)
	}
	f.Update(tea.PasteMsg{Content: strings.Repeat("t", 1<<19)})
	if n := len(f.Values()[0]); n != 256<<10 {
		t.Fatalf("secret kept %d runes, want %d", n, 256<<10)
	}
}

// What a form is filled with is never cut: a form writes its fields back.
func TestALoadedValueLongerThanTheLimitComesBackWhole(t *testing.T) {
	long := strings.Repeat("a", 300_000)
	for _, fl := range []*Field{New("Name", ""), New("Token", "").Secret()} {
		f := NewForm(fl)
		f.SetValues([]string{long})
		if got := f.Values()[0]; got != long {
			t.Fatalf("loaded value came back with %d runes, want %d", len(got), len(long))
		}
	}
}

// The last field of a form that offers completions has no field below it and
// no validator, and still shows its matches.
func TestLastFieldShowsItsMatches(t *testing.T) {
	f := NewForm(New("One", ""), New("Two", ""))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(1, []string{"alpha", "alto"})
	f.FocusIndex(1)
	f.Update(key("a"))
	v := ansi.Strip(f.View())
	if !strings.Contains(v, "alpha") || !strings.Contains(v, "alto") {
		t.Fatalf("the last field lost its matches:\n%s", v)
	}
}

// The matches row is cut to the form's width, however many candidates there are.
func TestMatchesRowFitsTheForm(t *testing.T) {
	cands := []string{"alpha-one", "alpha-two", "alpha-three", "alpha-four", "alpha-five", "alpha-six"}
	for _, w := range []int{20, 24, 30} {
		f := NewForm(New("One", ""), New("Two", ""))
		f.SetWidth(w)
		f.Init()
		f.SetSuggestions(0, cands)
		f.Update(key("a"))
		for _, l := range strings.Split(ansi.Strip(f.View()), "\n") {
			if got := ansi.StringWidth(l); got > w {
				t.Fatalf("width %d: row is %d columns wide: %q", w, got, l)
			}
		}
	}
}

// The matches row starts in the same column as the text typed above it.
func TestMatchesRowAlignsWithTheInput(t *testing.T) {
	f := NewForm(New("User", "e.g. user:anne"))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"organization:", "repo:", "team:", "user:"})
	v := ansi.Strip(f.View())
	var row string
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "organization:") {
			row = l
		}
	}
	if row == "" {
		t.Fatalf("no matches row:\n%s", v)
	}
	if !strings.HasPrefix(row, "  organization:") {
		t.Errorf("matches row = %q, want it to start at the input's column", row)
	}
}

func TestHiddenFieldIsNotDrawn(t *testing.T) {
	f := NewForm(New("One", ""), New("Secret one", ""), New("Three", ""))
	f.SetWidth(40)
	f.Init()
	f.SetVisible(1, false)
	v := ansi.Strip(f.View())
	if strings.Contains(v, "Secret one") || !strings.Contains(v, "One") || !strings.Contains(v, "Three") {
		t.Fatalf("hidden field drawn, or a visible one missing:\n%s", v)
	}
}

// A completed form has no focused field: every label is muted.
func TestCompletedFormHasNoFocusedField(t *testing.T) {
	f := NewForm(New("One", "a"))
	f.SetWidth(40)
	f.Init()
	f.Update(key("enter"))
	if !f.Completed() {
		t.Fatal("the form did not complete")
	}
	focused := lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render("One")
	if strings.Contains(f.View(), focused) {
		t.Fatalf("a completed form still draws a focused label:\n%q", f.View())
	}
	f.Resume()
	if !strings.Contains(f.View(), focused) {
		t.Fatalf("a resumed form should draw its focus again:\n%q", f.View())
	}
}

func TestLongLabelNeverWiderThanForm(t *testing.T) {
	f := NewForm(New(strings.Repeat("long label ", 8), ""), New("Two", ""))
	f.SetWidth(24)
	f.Init()
	for _, l := range strings.Split(ansi.Strip(f.View()), "\n") {
		if got := ansi.StringWidth(l); got > 24 {
			t.Fatalf("row is %d columns wide, form is 24: %q", got, l)
		}
	}
}

// At the last field the window is exactly its height, whatever the heights of
// the blocks above it.
func TestWindowAtLastFieldIsExactlyItsHeight(t *testing.T) {
	ok := func(string) error { return nil }
	for _, validated := range []bool{false, true} {
		for h := 2; h <= 10; h++ {
			mk := func(l string) *Field {
				f := New(l, "")
				if validated {
					f = f.WithValidate(ok)
				}
				return f
			}
			f := NewForm(mk("One"), mk("Two"), mk("Three"), New("Four", ""))
			f.SetWidth(30)
			f.SetHeight(h)
			f.Init()
			f.SetSuggestions(0, []string{"alpha"})
			for i := 0; i < 4; i++ {
				f.FocusIndex(i)
				if got := lipgloss.Height(f.View()); got != h {
					t.Fatalf("validated=%v height %d, field %d: window is %d rows:\n%s", validated, h, i, got, ansi.Strip(f.View()))
				}
			}
		}
	}
}

func TestFieldErrorHasAMarker(t *testing.T) {
	for _, tc := range []struct {
		mode icons.Mode
		want string
	}{{icons.ModeNerdFont, "  ✗ bad"}, {icons.ModeOff, "  x bad"}} {
		t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
		icons.Apply(tc.mode)
		f := NewForm(New("One", ""))
		f.SetWidth(40)
		if got := ansi.Strip(f.errRow("bad")); got != tc.want {
			t.Errorf("mode %v: error row = %q, want %q", tc.mode, got, tc.want)
		}
	}
}

// The window scrolls by whole fields: an input row is never visible without
// its label row.
func TestWindowNeverShowsAnInputWithoutItsLabel(t *testing.T) {
	ok := func(string) error { return nil }
	names := []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot"}
	for n := 4; n <= 6; n++ {
		for h := 3; h <= 12; h++ {
			fs := make([]*Field, n)
			for i := range fs {
				fs[i] = New(names[i], "v-"+names[i]).WithValidate(ok)
			}
			f := NewForm(fs...)
			f.SetWidth(30)
			f.SetHeight(h)
			f.Init()
			for i := 0; i < n; i++ {
				f.FocusIndex(i)
				v := ansi.Strip(f.View())
				if got := lipgloss.Height(f.View()); got != h {
					t.Fatalf("n=%d h=%d focus=%d: %d rows", n, h, i, got)
				}
				rows := strings.Split(v, "\n")
				for r, row := range rows {
					for _, nm := range names[:n] {
						if strings.Contains(row, "v-"+nm) && (r == 0 || !strings.HasPrefix(rows[r-1], nm)) {
							t.Fatalf("n=%d h=%d focus=%d: input of %s without its label:\n%s", n, h, i, nm, v)
						}
					}
				}
			}
		}
	}
}

// At the end of a form the window does not open on the blank note row of the
// field above.
func TestWindowAtFormEndDoesNotOpenOnBlankNote(t *testing.T) {
	ok := func(string) error { return nil }
	for h := 3; h <= 8; h++ {
		f := NewForm(New("One", "").WithValidate(ok), New("Two", "").WithValidate(ok), New("Three", "").WithValidate(ok), New("Four", "").WithValidate(ok))
		f.SetWidth(30)
		f.SetHeight(h)
		f.Init()
		f.FocusIndex(3)
		rows := strings.Split(ansi.Strip(f.View()), "\n")
		if len(rows) != h || strings.TrimSpace(rows[0]) == "" {
			t.Errorf("h=%d: %d rows, opens on a blank row:\n%q", h, len(rows), rows)
		}
	}
}

// A text area with an error keeps the rows the window has, not two.
func TestTextAreaWithErrorKeepsItsRows(t *testing.T) {
	bad := func(string) error { return errors.New("bad json") }
	for _, h := range []int{3, 4, 5} {
		f := NewForm(NewArea("Body", "").WithValidate(bad), New("Two", ""))
		f.SetWidth(30)
		f.SetHeight(h)
		f.Init()
		f.Update(key("z"))
		f.Update(ctrlS())
		v := ansi.Strip(f.View())
		if got := lipgloss.Height(f.View()); got != h || !strings.Contains(v, "bad json") {
			t.Errorf("h=%d: %d rows, want %d with the error:\n%s", h, got, h, v)
		}
	}
}

func TestFocusedErrorFollowsABlockedSubmit(t *testing.T) {
	bad := errors.New("nope")
	f := NewForm(NewExample("A", "a"), NewExample("B", "b").WithValidate(func(s string) error {
		if s == "x" {
			return bad
		}
		return nil
	}))
	f.Init()
	f.SetValues([]string{"", "x"})
	if got := f.FocusedError(); got != "" {
		t.Fatalf("FocusedError before a submit = %q, want empty", got)
	}
	f.Update(ctrlS())
	if f.Completed() || f.FocusedError() != "nope" {
		t.Fatalf("completed=%v FocusedError=%q, want blocked with %q", f.Completed(), f.FocusedError(), "nope")
	}
}

// Typing in a field that already holds a value goes on after it, in whatever
// order the form was filled and focused.
func TestTypingInAFilledFieldGoesAfterItsValue(t *testing.T) {
	filled := func() *Form {
		f := NewForm(New("User", ""), New("Relation", ""), NewArea("When", ""))
		f.SetWidth(40)
		return f
	}
	vals := []string{"user:anne", "viewer", "a\nb"}
	for name, open := range map[string]func(f *Form){
		"filled, then focused": func(f *Form) { f.SetValues(vals); f.Init() },
		"focused, then filled": func(f *Form) { f.Init(); f.SetValues(vals) },
		"focused by index":     func(f *Form) { f.SetValues(vals); f.FocusIndex(0) },
	} {
		t.Run(name, func(t *testing.T) {
			f := filled()
			open(f)
			f.Update(key("x"))
			f.Update(key("tab"))
			f.Update(key("y"))
			f.Update(key("tab"))
			f.Update(key("z"))
			if got := f.Values(); got[0] != "user:annex" || got[1] != "viewery" || got[2] != "a\nbz" {
				t.Fatalf("values = %q", got)
			}
		})
	}
}

// A value wider than its field shows its end while it is edited, with a mark
// where its start is cut, and its start again once the field is left.
func TestAScrolledValueIsMarkedAndUnscrolledWhenLeft(t *testing.T) {
	f := NewForm(New("Object", ""), New("Relation", ""), New("Token", "").Secret())
	f.SetWidth(30)
	long := "organization:{{ input.data.object.organization.id }}"
	f.SetValues([]string{long, "", strings.Repeat("s", 60)})
	f.Init()
	if v := ansi.Strip(f.View()); !strings.Contains(v, "…") || !strings.Contains(v, "organization.id }}") || strings.Contains(v, "organization:{{") {
		t.Fatalf("focused:\n%s", v)
	}
	f.Update(key("home"))
	if v := ansi.Strip(f.View()); !strings.Contains(v, "organization:{{") || strings.Contains(v, "…") {
		t.Fatalf("at its start:\n%s", v)
	}
	f.Update(key("end"))
	for i, line := range strings.Split(f.View(), "\n") {
		if w := lipgloss.Width(line); w > 30 {
			t.Fatalf("line %d is %d cells wide at width 30", i, w)
		}
	}
	f.Update(key("tab"))
	if v := ansi.Strip(f.View()); !strings.Contains(v, "organization:{{") || strings.Contains(v, "…") {
		t.Fatalf("left:\n%s", v)
	}
}

// Blurring a form for a dialog and focusing the same field again leaves the
// caret where it was: what the dialog picked is inserted there.
func TestRefocusingAFieldKeepsItsCaret(t *testing.T) {
	f := NewForm(New("Object", ""))
	f.SetValues([]string{"document:"})
	f.Init()
	f.Update(key("home"))
	f.Blur()
	f.FocusIndex(0)
	f.Insert(0, "x")
	if got := f.Values()[0]; got != "xdocument:" {
		t.Fatalf("value = %q, want the insert at the caret", got)
	}
}

// SetTint colours what was typed, focused or not, and leaves the placeholder.
func TestSetTint(t *testing.T) {
	ph := New("User", "someone")
	before := ph.inputView(false)
	ph.SetTint(style.Green)
	if got := ph.inputView(false); got != before {
		t.Errorf("placeholder = %q, want %q", got, before)
	}
	f := New("User", "someone")
	f.setValue("anne")
	open, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(style.Green).Render("x"), "x")
	f.SetTint(style.Green)
	for _, focused := range []bool{false, true} {
		if focused {
			f.focus()
		}
		if got := f.inputView(focused); !strings.Contains(got, open) {
			t.Errorf("focused=%v: %q is not tinted", focused, got)
		}
	}
}

// matchesOf is the plain matches line of f's first field, trailing spaces cut.
func matchesOf(f *Form) string {
	return strings.TrimRight(ansi.Strip(f.fields[0].matchesLine(f.width)), " ")
}

// notedForm is a form of the given width whose first field suggests cands, with
// notes, and has typed in it.
func notedForm(width int, cands []string, notes map[string]string, typed string) *Form {
	f := NewForm(New("One", ""), New("Two", ""))
	f.SetWidth(width)
	f.Init()
	f.SetSuggestions(0, cands)
	f.SetSuggestionNotes(0, notes)
	for _, r := range typed {
		f.Update(key(string(r)))
	}
	return f
}

func TestMatchesRowNotesTheHighlighted(t *testing.T) {
	owner := map[string]string{"owner": "organization, repo"}
	both := map[string]string{"repo_admin": "organization", "repo_reader": "organization"}
	roles := []string{"member", "owner"}
	repos := []string{"repo_admin", "repo_reader"}
	tests := []struct {
		name  string
		cands []string
		notes map[string]string
		typed string
		next  bool
		want  string
	}{
		{"one match", roles, owner, "ow", false, "owner · organization, repo"},
		{"typed in full", roles, owner, "owner", false, "owner · organization, repo"},
		{"nothing typed", roles, owner, "", false, "member  owner"},
		{"first of two", repos, both, "repo", false, "repo_admin · organization  repo_reader"},
		{"second of two", repos, both, "repo", true, "repo_admin  repo_reader · organization"},
		{"one match without a note", roles, nil, "ow", false, ""},
		{"one match, nothing typed", []string{"repo:"}, nil, "", false, "repo:"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := notedForm(60, tc.cands, tc.notes, tc.typed)
			if tc.next {
				f.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
			}
			if got := matchesOf(f); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMatchesRowKeepsTheHighlightedInSight(t *testing.T) {
	cands := []string{"alpha-one", "alpha-two", "alpha-three", "alpha-four", "alpha-five", "alpha-six"}
	notes := map[string]string{}
	for _, c := range cands {
		notes[c] = "organization, repository, team, 組織"
	}
	for w := 2; w <= 60; w++ {
		f := notedForm(w, cands, notes, "alpha")
		for i, name := range cands {
			if i > 0 {
				f.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
			}
			got := matchesOf(f)
			if lipgloss.Width(got) > w {
				t.Fatalf("width %d, %s: line is too wide: %q", w, name, got)
			}
			if 3+len(name) <= w && !strings.Contains(got, name) {
				t.Fatalf("width %d: %s is not on the line: %q", w, name, got)
			}
			if got != "…" && !strings.HasPrefix(got, cands[0]) && !strings.HasPrefix(got, "…  ") {
				t.Fatalf("width %d, %s: a line past the first match must say so: %q", w, name, got)
			}
		}
	}
}

func TestMatchesRowCutsALongNote(t *testing.T) {
	f := notedForm(20, []string{"owner"}, map[string]string{"owner": "organization, repo"}, "ow")
	if got, want := matchesOf(f), "owner · organizatio…"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMatchesRowMarksMoreAfterACompleteNote(t *testing.T) {
	cands := []string{"alpha", "alphabetical"}
	notes := map[string]string{"alpha": "repo"}
	for width, want := range map[int]string{
		20: "alpha · repo  …",
		15: "alpha · repo  …",
		14: "alpha · re…  …", // the note gives way: hidden names are always marked
		12: "alpha  …",
		7:  "alpha…", // one cell for the mark is enough
		6:  "alpha…",
	} {
		if got := matchesOf(notedForm(width, cands, notes, "alpha")); got != want {
			t.Errorf("width %d: got %q, want %q", width, got, want)
		}
	}
}

func TestSuggestionNotesAreTakenAway(t *testing.T) {
	notes := map[string]string{"owner": "repo"}
	for name, drop := range map[string]func(*Form){
		"no notes": func(f *Form) { f.SetSuggestionNotes(0, nil) },
		"no suggestions": func(f *Form) {
			f.SetSuggestions(0, nil)
			f.SetSuggestions(0, []string{"owner"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := notedForm(40, []string{"owner"}, notes, "ow")
			height := strings.Count(f.View(), "\n")
			drop(f)
			if got := matchesOf(f); got != "" {
				t.Fatalf("note stayed: %q", got)
			}
			if got := strings.Count(f.View(), "\n"); got != height {
				t.Fatalf("form height changed: %d vs %d", got, height)
			}
		})
	}
	f := notedForm(40, []string{"owner"}, nil, "ow")
	f.SetSuggestionNotes(-1, notes)
	f.SetSuggestionNotes(9, notes)
}

// restingForm is three fields, the first able to show a matches row, the last
// with a toggle's shape.
func restingForm() *Form {
	a := New("User", "e.g. user:anne")
	b := New("Relation", "e.g. owner")
	c := NewToggle("Context", "on", "off", false)
	f := NewForm(a, b, c)
	f.SetWidth(40)
	f.SetSuggestions(0, []string{"user:anne", "user:bob"})
	return f
}

func plainRows(f *Form) []string { return strings.Split(ansi.Strip(f.View()), "\n") }

func TestRestingMarksTheFieldEnterResumes(t *testing.T) {
	f := restingForm()
	f.SetResting("enter to type")
	f.Init()
	f.FocusIndex(1)
	focused := plainRows(f)
	if v := strings.Join(focused, "\n"); strings.Contains(v, "enter to type") {
		t.Fatalf("a form being edited has no resting hint:\n%s", v)
	}
	f.Blur()
	resting := plainRows(f)
	if len(resting) != len(focused) {
		t.Fatalf("resting rows = %d, focused = %d", len(resting), len(focused))
	}
	for i, row := range resting {
		label := strings.Contains(row, "Relation")
		if got := strings.HasSuffix(row, "enter to type"); got != label {
			t.Errorf("row %d %q: hint = %v", i, row, got)
		}
		if label && lipgloss.Width(row) != 40 {
			t.Errorf("hint is not right-aligned: %q is %d wide", row, lipgloss.Width(row))
		}
		if got, want := strings.HasPrefix(row, "┃"), f.FieldAt(i) == 1 && strings.TrimSpace(row) != ""; got != want {
			t.Errorf("row %d %q: bar = %v, want %v", i, row, got, want)
		}
		// Nothing moves sideways between resting and editing.
		text := func(s string) string { return strings.TrimRight(strings.Replace(s, "┃", " ", 1), " ") }
		// The marked label carries the hint, so only where it starts can be compared.
		if label && strings.Index(text(row), "Relation") != strings.Index(text(focused[i]), "Relation") {
			t.Errorf("label moved: %q, focused %q", row, focused[i])
		}
		if want := text(focused[i]); !label && text(row) != want && !strings.Contains(want, "user:") {
			t.Errorf("row %d moved: %q, focused %q", i, row, want)
		}
	}
}

func TestRestingHintIsDroppedWhenItDoesNotFit(t *testing.T) {
	f := restingForm()
	f.SetResting("enter to type")
	f.SetWidth(20) // bar 2 + "User" 4 + space + hint 13 = 20
	f.Blur()
	if got := plainRows(f)[0]; !strings.HasSuffix(got, "enter to type") {
		t.Errorf("hint should just fit: %q", got)
	}
	f.SetWidth(19)
	if got := plainRows(f)[0]; strings.Contains(got, "enter") || !strings.Contains(got, "User") {
		t.Errorf("hint should be dropped and the label kept: %q", got)
	}
}

func TestFormWithoutRestingHasNoMargin(t *testing.T) {
	f := restingForm()
	f.Blur()
	for _, row := range plainRows(f) {
		label := strings.Contains(row, "User") || strings.Contains(row, "Relation") || strings.Contains(row, "Context")
		if label && strings.HasPrefix(row, " ") || strings.Contains(row, "┃") {
			t.Errorf("row %q is indented or barred", row)
		}
	}
}

// fieldWords says which field a drawn row's text belongs to.
func fieldWords(row string) int {
	for i, words := range [][]string{{"User", "user:anne", "user:bob"}, {"Relation", "owner"}, {"Context", "on"}} {
		for _, w := range words {
			if strings.Contains(row, w) {
				return i
			}
		}
	}
	return -1
}

func TestFieldAtNamesTheFieldOnEveryRow(t *testing.T) {
	for _, resting := range []bool{false, true} {
		for height := 0; height <= 10; height++ {
			for focus := range 3 {
				f := restingForm()
				if resting {
					f.SetResting("enter to type")
				}
				if height > 0 {
					f.SetHeight(height)
				}
				f.FocusIndex(focus)
				if resting {
					f.Blur()
				}
				rows := plainRows(f)
				for i, row := range rows {
					if got, want := f.FieldAt(i), fieldWords(row); got != want {
						t.Errorf("resting=%v height=%d focus=%d row %d %q: FieldAt = %d, want %d",
							resting, height, focus, i, row, got, want)
					}
				}
				if f.FieldAt(-1) != -1 || f.FieldAt(len(rows)) != -1 {
					t.Errorf("height=%d: a row outside the form has no field", height)
				}
			}
		}
	}
}

func TestFieldAtOnAnErrorRow(t *testing.T) {
	f := NewForm(New("A", "").WithValidate(func(string) error { return errors.New("broken") }), New("B", ""))
	f.SetWidth(40)
	f.Init()
	f.Update(key("tab"))
	for _, height := range []int{10, 1} {
		f.SetHeight(height)
		if height == 1 {
			f.FocusIndex(0)
			f.Update(ctrlS())
		}
		rows := plainRows(f)
		for i, row := range rows {
			if strings.Contains(row, "broken") && f.FieldAt(i) != 0 {
				t.Errorf("height %d: error row %d belongs to field %d", height, i, f.FieldAt(i))
			}
		}
	}
}

// A window that would end on a label leaves that row blank instead: the label
// alone reads as a field with no value.
func TestFormNeverEndsOnALabelWithoutItsInput(t *testing.T) {
	labels := []string{"Alpha", "Bravo", "Charlie", "Delta"}
	for height := 2; height <= 12; height++ {
		for focus := range labels {
			f := NewForm(New("Alpha", "one"), New("Bravo", "two"), New("Charlie", "three"), New("Delta", "four"))
			f.SetWidth(40)
			f.SetHeight(height)
			f.FocusIndex(focus)
			rows := plainRows(f)
			last := len(rows) - 1
			for last > 0 && strings.TrimSpace(rows[last]) == "" {
				last--
			}
			if slices.Contains(labels, strings.TrimSpace(rows[last])) {
				t.Errorf("height=%d focus=%d ends on a label:\n%s", height, focus, strings.Join(rows, "\n"))
			}
			if full := f.FullHeight(); full != 11 {
				t.Fatalf("FullHeight = %d, want 11", full)
			}
		}
	}
}

func TestFitHeightEndsOnAnInput(t *testing.T) {
	f := NewForm(New("Alpha", "one"), New("Bravo", "two"), New("Charlie", "three"), New("Delta", "four"))
	f.SetWidth(40)
	f.Init()
	// Rows are label, input, note; the last field has no note: 11 in all.
	for h, want := range map[int]int{1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 5, 7: 5, 8: 8, 10: 8, 11: 11, 20: 20} {
		if got := f.FitHeight(h); got != want {
			t.Errorf("FitHeight(%d) = %d, want %d", h, got, want)
		}
	}
}

// Grey text in a field that was left reads as part of its value.
func TestAFieldThatWasLeftDrawsNoCompletion(t *testing.T) {
	for name, leave := range map[string]func(*Form){
		"tab":  func(f *Form) { f.Update(key("tab")) },
		"blur": func(f *Form) { f.Blur() },
	} {
		f := NewForm(New("A", ""), New("B", ""))
		f.SetWidth(40)
		f.Init()
		f.SetSuggestions(0, []string{"can_read"})
		f.Insert(0, "can_re")
		leave(f)
		if v := ansi.Strip(f.View()); !strings.Contains(v, "can_re") || strings.Contains(v, "can_read") {
			t.Errorf("%s: %q", name, v)
		}
	}
}

func TestALabelAsTallAsTheWindowKeepsTheInput(t *testing.T) {
	f := NewForm(New("A label long enough to wrap", ""), New("B", ""))
	f.SetWidth(16)
	f.Init()
	f.Insert(0, "typed")
	for _, h := range []int{1, 2} {
		f.SetHeight(h)
		v := ansi.Strip(f.View())
		if !strings.Contains(v, "typed") || strings.Count(v, "\n") != h-1 {
			t.Errorf("height %d: %q", h, v)
		}
	}
}

// viewRows is the form's rows as plain text, without trailing blanks.
func viewRows(f *Form) []string {
	rows := strings.Split(ansi.Strip(f.View()), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}

// A suggesting field shows one hint at a time: the candidates in its empty
// input while it is focused, the example when it has none, else nothing.
func TestSuggestedFieldShowsOneHint(t *testing.T) {
	f := NewForm(NewSuggested("User", "user:anne"), NewSuggested("Object", "team:roadmap"))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"organization:", "team:", "user:"})
	if got, want := viewRows(f), []string{"User", "┃ organization:  team:  user:", "", "Object", "", ""}; !slices.Equal(got, want) {
		t.Fatalf("focused with candidates:\n got %q\nwant %q", got, want)
	}
	f.Blur()
	if got, want := viewRows(f), []string{"User", "", "", "Object", "", ""}; !slices.Equal(got, want) {
		t.Fatalf("blurred:\n got %q\nwant %q", got, want)
	}
	f.Resume()
	f.SetSuggestions(0, nil)
	if got, want := viewRows(f), []string{"User", "┃ e.g. user:anne", "", "Object", "", ""}; !slices.Equal(got, want) {
		t.Fatalf("focused without candidates:\n got %q\nwant %q", got, want)
	}
}

func TestSuggestedFieldTyping(t *testing.T) {
	f := NewForm(NewSuggested("User", "user:anne"))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"team:", "tenant:", "user:"})
	f.Update(key("t"))
	if got, want := viewRows(f), []string{"User", "┃ team:", "  team:  tenant:"}; !slices.Equal(got, want) {
		t.Fatalf("two matches:\n got %q\nwant %q", got, want)
	}
	f.Update(key("e"))
	f.Update(key("a"))
	if got, want := viewRows(f), []string{"User", "┃ team:", ""}; !slices.Equal(got, want) {
		t.Fatalf("one match:\n got %q\nwant %q", got, want)
	}
}

// The candidates are cut to the input's row, whatever cells their names take.
func TestSuggestedFieldHintFitsItsRow(t *testing.T) {
	for name, cands := range map[string][]string{
		"ascii": {"organization:", "repo:", "team:", "user:"},
		"wide":  {"组织机构:", "代码仓库:", "用户:"},
	} {
		for w := 4; w <= 40; w++ {
			f := NewForm(NewSuggested("U", "user:anne"), NewSuggested("O", "team:x"))
			f.SetResting("enter to type")
			f.SetWidth(w)
			f.Init()
			f.SetSuggestions(0, cands)
			rows := strings.Split(ansi.Strip(f.View()), "\n")
			if len(rows) != 6 {
				t.Fatalf("%s at %d: %d rows, want 6: %q", name, w, len(rows), rows)
			}
			for _, r := range rows {
				if lipgloss.Width(r) > w || strings.ContainsRune(r, 0) {
					t.Fatalf("%s at %d: row %q is %d cells", name, w, r, lipgloss.Width(r))
				}
			}
			whole := strings.Join(cands, "  ")
			if hint := strings.TrimSpace(strings.TrimPrefix(rows[1], "┃")); hint != whole && !strings.HasSuffix(hint, "…") {
				t.Fatalf("%s at %d: cut without a mark: %q", name, w, hint)
			}
		}
	}
}

func TestSuggestedFieldKeepsTheHintUnderAnError(t *testing.T) {
	f := NewForm(NewSuggested("User", "user:anne").WithSubmitCheck(func(s string) error {
		if s == "" {
			return errors.New("user required")
		}
		return nil
	}))
	f.SetWidth(40)
	f.Init()
	f.SetSuggestions(0, []string{"team:", "user:"})
	f.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if got, want := viewRows(f), []string{"User", "┃ team:  user:", "  ✗ user required"}; !slices.Equal(got, want) {
		t.Fatalf("refused submit:\n got %q\nwant %q", got, want)
	}
}

func TestSwitchTakesOneRow(t *testing.T) {
	f := NewForm(NewSwitch("Context + tuples", false))
	f.SetWidth(28)
	f.Init()
	if got, want := viewRows(f), []string{"Context + tuples  ‹ off ›"}; !slices.Equal(got, want) {
		t.Fatalf("off:\n got %q\nwant %q", got, want)
	}
	if got := f.FieldAt(0); got != 0 {
		t.Fatalf("FieldAt(0) = %d, want 0", got)
	}
	f.Update(key(" "))
	if got, want := viewRows(f), []string{"Context + tuples  ‹ on ›"}; !slices.Equal(got, want) || f.Values()[0] != "true" {
		t.Fatalf("on (%q):\n got %q\nwant %q", f.Values()[0], got, want)
	}
	// Too narrow for both: the value goes under the label, whole.
	f.SetWidth(20)
	if got, want := viewRows(f), []string{"Context + tuples", "┃ ‹ on ›"}; !slices.Equal(got, want) {
		t.Fatalf("narrow:\n got %q\nwant %q", got, want)
	}
}

// A form cut to a window keeps a switch's row whole and on screen.
func TestSwitchStaysInAShortWindow(t *testing.T) {
	f := NewForm(New("One", ""), New("Two", ""), NewSwitch("Extra", false))
	f.SetWidth(30)
	f.Init()
	f.FocusIndex(2)
	for h := 1; h <= 7; h++ {
		f.SetHeight(h)
		if v := ansi.Strip(f.View()); !strings.Contains(v, "Extra  ‹ off ›") {
			t.Errorf("height %d: the focused switch is not drawn:\n%s", h, v)
		}
		if got := strings.Count(f.View(), "\n") + 1; got > h {
			t.Errorf("height %d: drew %d rows", h, got)
		}
	}
}

func TestChevronsArePlainWithGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	f := NewForm(NewSwitch("Extra", false), NewSelect("Method", []string{"none"}, 0))
	f.SetWidth(30)
	if got, want := viewRows(f), []string{"Extra  < off >", "", "Method", "  < none >"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The names fit exactly up to one and more follow.
func TestMatchesRowAlwaysMarksHiddenNames(t *testing.T) {
	cands := []string{"admin", "maintainer", "triager", "writer"}
	exact := lipgloss.Width("admin  maintainer")
	for w := 2; w < lipgloss.Width(strings.Join(cands, "  ")); w++ {
		got := matchesOf(notedForm(w, cands, nil, ""))
		if !strings.HasSuffix(got, "…") {
			t.Errorf("width %d: names are hidden without a mark: %q", w, got)
		}
		if lipgloss.Width(got) > w {
			t.Errorf("width %d: too wide: %q", w, got)
		}
	}
	if got := matchesOf(notedForm(exact, cands, nil, "")); got != "admin…" {
		t.Errorf("exact fit: got %q", got)
	}
}

func TestCompletionKeysStepThroughAnEmptyField(t *testing.T) {
	cands := []string{"admin", "maintainer", "reader", "triager", "writer"}
	next := tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
	prev := tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	f := notedForm(20, cands, nil, "")
	for range len(cands) {
		f.Update(next)
	}
	if got := matchesOf(f); !strings.Contains(got, "writer") {
		t.Fatalf("the last one is not in sight: %q", got)
	}
	f.Update(next)
	f.Update(prev)
	f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := f.Values()[0]; got != "writer" {
		t.Fatalf("right takes the highlighted one, got %q", got)
	}
}

func TestSteppingEndsWhenTheListChanges(t *testing.T) {
	f := notedForm(40, []string{"a", "b", "c"}, nil, "")
	f.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	f.SetSuggestions(0, []string{"a", "b", "c"})
	if got := f.fields[0].step; got != 3 {
		t.Fatalf("the same list again ended the stepping: step %d", got)
	}
	f.SetSuggestions(0, []string{"a"})
	f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := f.Values()[0]; got != "" {
		t.Fatalf("right took %q from a list that was replaced", got)
	}
}
