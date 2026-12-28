// Package field provides a minimal themed form: labeled text inputs with an
// accent bar on focus, inline validation, tab-cycled focus, and enter-to-submit.
// It replaces huh, which pinned bubbletea v1 and capped the visual ceiling.
package field

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	binding "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
)

type fieldKind int

const (
	kindText fieldKind = iota
	kindToggle
	kindSelect
	kindArea
)

// areaMaxRows caps how tall an area grows before it scrolls.
const areaMaxRows = 6

// Field is one labeled input: a text entry, a multi-line text area, a
// two-choice toggle, or a cycle-through select.
type Field struct {
	kind   fieldKind
	marked bool // holds hidden characters as their marks
	// candidates hold marks too, so one taken is read back the same way.
	markedSuggest bool
	label         string
	in            textinput.Model // kindText
	area          textarea.Model  // kindArea
	tabbed        bool            // the area holds tabStand for loaded tabs
	on            bool            // kindToggle value
	onLabel       string          // kindToggle labels for the two choices
	offLabel      string
	options       []string // kindSelect choices
	sel           int      // kindSelect index
	validate      func(string) error
	atSubmit      func(string) error // checked on submit only, never on blur
	err           string
	suggest       []string          // kindText candidates; nil means suggestions are off
	notes         map[string]string // what the matches line says after a highlighted candidate
	seed          string            // what the last SetValues or Reset gave it
	set           string            // value() right after that
	atFocus       string            // value() when the focus last came; see AtFocus
	entered       bool              // the caret is placed for editing, not at the start for reading
	oneHint       bool              // kindText: an empty input shows its candidates (see NewSuggested)
	inline        bool              // kindToggle: drawn beside its label (see NewSwitch)
	base          string            // value() as Dirty compares it
	step          int               // kindText: the candidate stepped to in an empty field, from 1
	below         bool              // kindText: its candidates are listed under it, never inside
	fill          string            // the start of its completions' region IDs; "" marks none
	taken         string            // kindText: a type put in whole, until something else is typed over it
	// masked is what an unfocused text field draws in place of its value.
	masked func(string) string
}

// maxTextRunes caps what can be typed or pasted into a single-line field,
// masked or not; text areas are not capped. It is far above any real value,
// because a field cuts without a word and forms write their values back.
const maxTextRunes = 256 << 10

// New returns a text field with the given label and placeholder.
func New(label, placeholder string) *Field {
	in := NewInput(placeholder)
	st := in.Styles()
	st.Focused.Text, st.Blurred.Text = st.Focused.Text.Bold(true), st.Blurred.Text.Bold(true)
	in.SetStyles(st)
	return &Field{kind: kindText, label: label, in: in}
}

// NewInput is a bare one-line input in the theme's colours.
func NewInput(placeholder string) textinput.Model {
	in := textinput.New()
	in.Placeholder = placeholder
	in.Prompt = ""
	// A single-line value is a name, id or path; a megabyte of keys or paste
	// would make every redraw re-window it.
	in.CharLimit = maxTextRunes
	StyleInput(&in)
	return in
}

// StyleInput gives in the colours of the theme in use: the library's defaults
// leak a 256-color placeholder gray and a white cursor.
func StyleInput(in *textinput.Model) {
	st := in.Styles()
	text := lipgloss.NewStyle().Foreground(style.Fg)
	ph := PlaceholderStyle()
	st.Focused.Text, st.Focused.Placeholder = text, ph
	st.Blurred.Text, st.Blurred.Placeholder = text, ph
	st.Focused.Suggestion, st.Blurred.Suggestion = ph.Italic(false), ph.Italic(false)
	st.Cursor.Color = style.Primary
	in.SetStyles(st)
}

// NewExample is New for a placeholder that is an example value: it reads
// "e.g. <example>" so it can't be mistaken for typed text.
func NewExample(label, example string) *Field {
	return New(label, "e.g. "+example)
}

// NewSuggested is NewExample for a field given candidates by SetSuggestions. It
// shows one hint at a time: while it is empty and focused, the candidates in the
// input itself, or the example when it has none. Empty and not focused, it is
// blank.
func NewSuggested(label, example string) *Field {
	f := NewExample(label, example)
	f.oneHint = true
	return f
}

// PlaceholderStyle renders placeholders faint and italic, so they stay
// distinguishable from typed text without colour (the mono theme).
func PlaceholderStyle() lipgloss.Style {
	st := lipgloss.NewStyle().Foreground(style.Faintc).Italic(true)
	if style.Active.Name == "mono" {
		st = st.Faint(true)
	}
	return st
}

// NewArea returns a multi-line text field, for values such as expressions whose
// line breaks are part of what was written: a text field would join the lines.
// alt+enter (or shift+enter, ctrl+j) starts a new line; enter moves on, as in
// every other field. It grows with its value, up to areaMaxRows rows.
func NewArea(label, placeholder string) *Field {
	a := textarea.New()
	a.Placeholder = placeholder
	a.Prompt = ""
	a.ShowLineNumbers = false
	a.DynamicHeight = true
	a.MaxHeight = areaMaxRows
	// Without it the area refuses a line past MaxHeight, so a longer value
	// would be cut short; MaxHeight should only bound what is on screen.
	a.MaxContentHeight = 10000
	a.KeyMap.InsertNewline = binding.NewBinding(binding.WithKeys("alt+enter", "shift+enter", "ctrl+j"))
	// These rewrite letters in place, those of a mark too.
	for _, b := range []*binding.Binding{
		&a.KeyMap.UppercaseWordForward, &a.KeyMap.LowercaseWordForward,
		&a.KeyMap.CapitalizeWordForward, &a.KeyMap.TransposeCharacterBackward,
	} {
		b.SetEnabled(false)
	}
	f := &Field{kind: kindArea, label: label, area: a}
	f.styleArea()
	return f
}

// styleArea themes an area like New themes a text input.
func (f *Field) styleArea() { StyleArea(&f.area) }

// StyleArea gives an area the colours of the theme in use: the library's
// defaults paint a gray bar under a placeholder of the same gray. A gutter,
// where the area has one, is faint.
func StyleArea(a *textarea.Model) {
	text := lipgloss.NewStyle().Foreground(style.Fg)
	placeholder := PlaceholderStyle()
	focused := lipgloss.NewStyle()
	gutter := lipgloss.NewStyle().Foreground(style.Faintc)
	st := a.Styles()
	st.Focused = textarea.StyleState{Base: focused, Text: text, CursorLine: text, Placeholder: placeholder, EndOfBuffer: focused,
		Prompt: gutter, LineNumber: gutter, CursorLineNumber: gutter}
	plain := lipgloss.NewStyle().Foreground(style.Fg)
	st.Blurred = textarea.StyleState{Text: plain, CursorLine: plain, Placeholder: placeholder,
		Prompt: gutter, LineNumber: gutter, CursorLineNumber: gutter}
	st.Cursor.Color = style.Primary
	a.SetStyles(st)
}

// NewToggle returns a two-choice toggle field (◉ on / ○ off). Space or ←→ flip
// the choice; its value is "true"/"false".
func NewToggle(label, onLabel, offLabel string, on bool) *Field {
	return &Field{kind: kindToggle, label: label, onLabel: onLabel, offLabel: offLabel, on: on}
}

// NewSwitch is an on/off toggle that shows only its current value, on the label's
// row when both fit there.
func NewSwitch(label string, on bool) *Field {
	f := NewToggle(label, "on", "off", on)
	f.inline = true
	return f
}

// NewSelect returns a field that cycles through options with ←→ or space; its
// value is the selected option string.
func NewSelect(label string, options []string, initial int) *Field {
	if initial < 0 || initial >= len(options) {
		initial = 0
	}
	return &Field{kind: kindSelect, label: label, options: options, sel: initial}
}

// WithValidate attaches a validation function, run on submit.
func (f *Field) WithValidate(fn func(string) error) *Field {
	f.validate = fn
	return f
}

// WithSubmitCheck attaches a check that runs on submit only, never when
// leaving the field: for rules an empty value breaks, so that navigating past
// an empty field never nags.
func (f *Field) WithSubmitCheck(fn func(string) error) *Field {
	f.atSubmit = fn
	return f
}

// Masked draws mask(value) while the field is not focused: the value itself
// stays what is edited, returned and saved.
func (f *Field) Masked(mask func(string) string) *Field {
	f.masked = mask
	return f
}

// Secret marks a text field as sensitive: its value is echoed as a dot mask
// while typing so API tokens and client secrets are never shown in cleartext.
// No-op on non-text fields.
func (f *Field) Secret() *Field {
	if f.kind == kindText {
		f.in.EchoMode = textinput.EchoPassword
		f.in.EchoCharacter = '•'
	}
	return f
}

// SetTint colours a text field's typed text, focused or not; the placeholder
// and the suggestion keep theirs. No-op on other fields.
func (f *Field) SetTint(c color.Color) {
	if f.kind != kindText {
		return
	}
	st := f.in.Styles()
	st.Focused.Text = st.Focused.Text.Foreground(c)
	st.Blurred.Text = st.Blurred.Text.Foreground(c)
	f.in.SetStyles(st)
}

// --- per-field behavior, dispatched on kind ---

func (f *Field) focus() tea.Cmd {
	f.err = "" // clear any inline error while the user edits; re-checked on blur
	f.step = 0
	f.atFocus = f.value()
	switch f.kind {
	case kindText:
		return f.in.Focus()
	case kindArea:
		return f.area.Focus()
	}
	return nil
}

// enter focuses the field. The first time, its caret goes after the value, so
// typing adds to it; a caret already placed stays where it is.
func (f *Field) enter() tea.Cmd {
	if !f.entered {
		f.entered = true
		f.caretToEdge()
	}
	return f.focus()
}

// leave blurs the field and shows its value from the start again.
func (f *Field) leave() {
	f.blur()
	f.entered = false
	// A joiner still waiting for its next letter joins nothing now.
	if f.kind == kindText {
		if v := f.in.Value(); style.MarkTyped("", v, " ") != v {
			f.marked = true
			f.in.SetValue(style.MarkTyped("", v, " "))
		}
	}
	f.caretToEdge()
}

// caretToEdge puts the caret after the value while the field is edited and
// before it otherwise, which scrolls a value wider than the field to the edge
// that matters.
func (f *Field) caretToEdge() {
	switch {
	case f.kind == kindArea && f.entered:
		f.area.MoveToEnd()
	case f.kind == kindArea:
		f.area.MoveToBegin()
	case f.kind == kindText && f.entered:
		f.in.CursorEnd()
	case f.kind == kindText:
		f.in.SetCursor(0)
	}
}

func (f *Field) blur() {
	f.step = 0
	switch f.kind {
	case kindText:
		f.in.Blur()
	case kindArea:
		f.area.Blur()
	}
	// Validate on tab-off so a bad value is flagged inline before submit.
	if f.validate != nil {
		if err := f.validate(f.value()); err != nil {
			f.err = err.Error()
		} else {
			f.err = ""
		}
	}
}

func (f *Field) update(msg tea.Msg) tea.Cmd {
	switch f.kind {
	case kindToggle:
		if k, ok := msg.(tea.KeyPressMsg); ok {
			switch k.String() {
			case " ", "space", "left", "right":
				f.on = !f.on
			}
		}
		return nil
	case kindSelect:
		if k, ok := msg.(tea.KeyPressMsg); ok && len(f.options) > 0 {
			switch k.String() {
			case "right", " ", "space":
				f.sel = (f.sel + 1) % len(f.options)
			case "left":
				f.sel = (f.sel - 1 + len(f.options)) % len(f.options)
			}
		}
		return nil
	case kindArea:
		return f.updateMarked(msg, func(msg tea.Msg) (cmd tea.Cmd) {
			f.area, cmd = f.area.Update(msg)
			return cmd
		})
	}
	if f.suggest != nil {
		// right accepts the shown suggestion only at the end of the text;
		// mid-text it keeps moving the cursor.
		atEnd := f.in.Position() >= len([]rune(f.in.Value()))
		f.in.KeyMap.AcceptSuggestion.SetEnabled(atEnd)
		// Accepting takes the suggestion whole, so a name typed in another case
		// ends up spelled as the model has it.
		if k, ok := msg.(tea.KeyPressMsg); ok && atEnd && binding.Matches(k, f.in.KeyMap.AcceptSuggestion) {
			if s := f.in.CurrentSuggestion(); offersCompletion(s, f.in.Value()) {
				f.in.SetValue(s)
				f.in.CursorEnd()
				return nil
			}
		}
	}
	// The input steps through completions only once something is typed.
	if k, ok := msg.(tea.KeyPressMsg); ok && f.suggest != nil && f.in.Value() == "" {
		n := len(f.suggest)
		switch {
		case binding.Matches(k, f.in.KeyMap.NextSuggestion):
			f.step = f.step%n + 1
			return nil
		case binding.Matches(k, f.in.KeyMap.PrevSuggestion):
			f.step = (max(f.step, 1)+n-2)%n + 1
			return nil
		case f.step > 0 && k.String() == "right":
			f.in.SetValue(f.suggest[f.step-1])
			f.in.CursorEnd()
			f.step = 0
			return nil
		}
	}
	cmd := f.updateMarked(msg, func(msg tea.Msg) (cmd tea.Cmd) {
		f.in, cmd = f.in.Update(msg)
		return cmd
	})
	if f.in.Value() != "" {
		f.step = 0
	}
	return cmd
}

// matchesLine is the faint line of candidates matching the field's value, cut
// to width with an ellipsis; the ghost candidate is bold and followed by its
// note, and leading candidates are dropped to keep it in sight. It is empty
// unless the field is a focused, suggestion-enabled text field with something
// to show.
func (f *Field) matchesLine(width int) string {
	if f.kind != kindText || len(f.suggest) == 0 || !f.in.Focused() || width < 2 {
		return ""
	}
	val := f.in.Value()
	if val == "" && f.oneHint && !f.below && f.step == 0 {
		return "" // the input itself lists them
	}
	matches := f.matches()
	cur := f.step - 1
	if val != "" {
		cur = f.in.CurrentSuggestionIndex()
	}
	note := ""
	if cur >= 0 && cur < len(matches) && f.notes[matches[cur]] != "" {
		note = " · " + f.notes[matches[cur]]
	}
	// With something typed, one match is already the ghost text.
	if len(matches) == 0 || len(matches) == 1 && note == "" && val != "" {
		return ""
	}
	faint := lipgloss.NewStyle().Foreground(style.Faintc)
	if style.Active.Name == "mono" {
		faint = faint.Faint(true)
	}
	const skipped = "…  "
	// The cells the mark takes after candidate i when more follow it: set apart
	// after a note, or it would read as part of the note.
	mark := func(i int) int {
		switch {
		case i == len(matches)-1:
			return 0
		case i == cur && note != "":
			return lipgloss.Width("  …")
		}
		return 1
	}
	// The first candidate shown: the first of all, unless the highlighted one
	// and its note would then end past the width.
	start := 0
	if cur > 0 && cur < len(matches) && width >= lipgloss.Width(skipped) {
		end := lipgloss.Width(strings.Join(matches[:cur+1], "  ")+note) + mark(cur)
		for end > width && start < cur {
			end -= lipgloss.Width(matches[start] + "  ")
			if start == 0 {
				end += lipgloss.Width(skipped)
			}
			start++
		}
	}
	var b strings.Builder
	used := 0
	if start > 0 {
		b.WriteString(faint.Render(skipped))
		used = lipgloss.Width(skipped)
	}
	for i := start; i < len(matches); i++ {
		s := matches[i]
		w := lipgloss.Width(s)
		sep := 0
		if i > start {
			sep = 2
		}
		// A name goes in only if what says more follow still fits after it.
		need := w
		// The highlighted one does without where the line already starts with
		// the mark: it matters more than a second one.
		if i < len(matches)-1 && (i != cur || start == 0) {
			need++
		}
		if used+sep+need > width {
			if used+1 <= width {
				b.WriteString(faint.Render("…"))
			}
			break
		}
		if sep > 0 {
			b.WriteString(faint.Render("  "))
		}
		st := faint
		if i == cur {
			// Mono cannot rely on faint+bold (many terminals cancel it out).
			if style.Active.Name == "mono" {
				st = faint.Underline(true)
			} else {
				st = faint.Bold(true)
			}
		}
		b.WriteString(f.mark(i, st.Render(s)))
		used += sep + w
		if i == cur && note != "" {
			cut := ansi.Truncate(note, max(width-used-mark(i), 0), "…")
			// Cut to its separator, a note says nothing.
			if cut != note && lipgloss.Width(cut) <= lipgloss.Width(" · …") {
				cut = ""
			}
			// The note is about this name, so a press on it takes the name too.
			b.WriteString(f.mark(i, faint.Render(cut)))
			used += lipgloss.Width(cut)
			if i == len(matches)-1 {
				break
			}
			next := 2 + lipgloss.Width(matches[i+1])
			if i+1 < len(matches)-1 {
				next++
			}
			if cut != note || used+next > width {
				switch {
				case used+lipgloss.Width("  …") <= width:
					b.WriteString(faint.Render("  …"))
				case used+1 <= width:
					b.WriteString(faint.Render("…"))
				}
				break
			}
		}
	}
	// A lone candidate has the line to itself, so its note takes it too.
	if len(matches) == 1 {
		return f.mark(0, b.String())
	}
	return b.String()
}

// leaves reports whether moving the caret by d lines (±1) leaves the field:
// always for a one-line field, and from an area's first or last line only.
func (f *Field) leaves(d int) bool {
	if f.kind != kindArea {
		return true
	}
	if d < 0 {
		return f.area.Line() == 0
	}
	return f.area.Line() >= f.area.LineCount()-1
}

func (f *Field) value() string {
	switch f.kind {
	case kindToggle:
		return strconv.FormatBool(f.on)
	case kindSelect:
		if len(f.options) == 0 {
			return ""
		}
		return f.options[f.sel]
	case kindArea:
		v := f.area.Value()
		if f.tabbed {
			v = strings.ReplaceAll(v, tabStand, "\t")
		}
		return f.unmarked(v)
	}
	return f.unmarked(f.in.Value())
}

// unmarked gives the true text back for a value that was filled with hidden
// characters, which the input holds as their marks.
func (f *Field) unmarked(s string) string {
	if !f.holdsMarks() {
		return s
	}
	return style.Unmark(s)
}

// tabStand holds a loaded tab's place in an area, whose widget would turn the
// tab into spaces. It counts as a space to word movement and is drawn as one.
const tabStand = "\u1680"

// sanitizeLines is style.SanitizeTerminal for each line of s: it keeps the
// line breaks an area shows and drops every other control. A tab becomes a
// space, as dropping it would join the words it separates.
func sanitizeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = style.SanitizeTerminal(strings.ReplaceAll(l, "\t", " "))
	}
	return strings.Join(lines, "\n")
}

func (f *Field) setValue(s string) {
	switch f.kind {
	case kindToggle:
		f.on = s == "true" || s == "allowed" || s == "Allowed" || s == "t"
		return
	case kindSelect:
		for i, o := range f.options {
			if o == s {
				f.sel = i
				return
			}
		}
		return
	case kindArea:
		f.marked = style.HasHidden(s)
		f.tabbed = strings.Contains(s, "\t") && !strings.Contains(s, tabStand)
		if f.tabbed {
			s = strings.ReplaceAll(s, "\t", tabStand)
		}
		f.area.SetValue(sanitizeLines(s))
		f.caretToEdge()
		return
	}
	f.marked = style.HasHidden(s)
	clean := style.SanitizeValue(s)
	f.taken = "" // a loaded value was not taken
	// A loaded value is never cut, whatever its length.
	f.in.CharLimit = max(maxTextRunes, utf8.RuneCountInString(clean))
	f.in.SetValue(clean)
	f.caretToEdge()
}

// setWidth sizes the input to a field w columns wide and re-windows its value.
// textinput works out which part of a value wider than itself is on screen when
// its caret moves, not when its width changes, so a value set before the field had a width, or
// windowed for a wider one, would draw past the edge. Moving the caret to the
// end and back makes it measure again; the caret and the value stay as they
// were.
func (f *Field) setWidth(w int) {
	if f.kind == kindArea {
		// The bar and the gap before it, and the cell that closes the box.
		f.area.SetWidth(max(w-3, 1))
		return
	}
	// The input draws one cell more than its width, for the caret.
	w = max(w-4, 1)
	if f.kind != kindText || f.in.Width() == w {
		return
	}
	pos := f.in.Position()
	f.in.SetWidth(w)
	f.in.CursorEnd()
	f.in.SetCursor(pos)
}

// setCursor moves the caret within the field's text. No-op on non-text fields.
func (f *Field) setCursor(pos int) {
	f.entered = true
	switch f.kind {
	case kindText:
		f.in.SetCursor(pos)
	case kindArea:
		// The area moves by row and column, so find pos's line. CursorDown
		// steps through wrapped rows too, so it goes until the line is reached.
		row, col := 0, max(pos, 0)
		for _, l := range strings.Split(f.area.Value(), "\n") {
			n := len([]rune(l))
			if col <= n || row == f.area.LineCount()-1 {
				break
			}
			col -= n + 1
			row++
		}
		f.area.MoveToBegin()
		for f.area.Line() < row {
			f.area.CursorDown()
		}
		f.area.SetCursorColumn(col)
	}
	f.snapCaret()
}

// cursor is the caret's rune offset within the field's text. Non-text fields
// have no caret and report 0.
func (f *Field) cursor() int {
	switch f.kind {
	case kindText:
		return f.in.Position()
	case kindArea:
		pos := f.area.Column()
		for _, l := range strings.Split(f.area.Value(), "\n")[:f.area.Line()] {
			pos += len([]rune(l)) + 1
		}
		return pos
	}
	return 0
}

// insert splices text into the field's value at its caret, leaving the caret
// after the inserted text. No-op on non-text fields.
func (f *Field) insert(text string) {
	f.marked = f.marked || style.HasHidden(text)
	if f.kind == kindArea {
		f.area.InsertString(sanitizeLines(text))
		return
	}
	if f.kind != kindText {
		return
	}
	clean := []rune(style.SanitizeValue(text))
	pos := f.in.Position()
	val := []rune(f.in.Value())
	f.in.SetValue(string(val[:pos]) + string(clean) + string(val[pos:]))
	f.in.SetCursor(pos + len(clean))
}

// textView is the input's window on its value, with an ellipsis over the first
// cell when the start is scrolled out of sight: "ization:{{ … }}" on its own
// reads as a corrupted value. The caret is never covered.
func (f *Field) textView() string {
	in := f.in
	// The input draws its completion with or without the focus, so the copy
	// drawn here is given none to match.
	if !in.Focused() && in.ShowSuggestions {
		in.SetSuggestions(nil)
	}
	view, val := in.View(), in.Value()
	if f.in.EchoMode != textinput.EchoNormal || lipgloss.Width(val) <= f.in.Width() {
		return view
	}
	shown := strings.TrimRight(ansi.Strip(view), " ")
	if strings.HasPrefix(val, shown) || strings.HasPrefix(string([]rune(val)[f.in.Position():]), shown) {
		return view
	}
	// A wide letter goes whole, so the ones after it stay where the input has them.
	n, dots := 1, "…"
	if lipgloss.Width(string([]rune(shown)[:1])) == 2 {
		n, dots = 2, "… "
	}
	return ansi.TruncateLeft(view, n, lipgloss.NewStyle().Foreground(style.Faintc).Render(dots))
}

// hintView is the input of an empty NewSuggested field: its candidates, cut to
// the row with an ellipsis and with the caret on the first cell, or its example,
// or nothing.
func (f *Field) hintView(focused bool) string {
	in := f.in
	if !focused || !in.Focused() {
		in.Placeholder = ""
		return in.View()
	}
	if len(f.suggest) == 0 {
		return in.View()
	}
	if f.below || f.step > 0 { // they are listed under it
		in.Placeholder = ""
		return in.View()
	}
	hint := []rune(ansi.Truncate(strings.Join(f.suggest, "  "), max(in.Width(), 0)+1, "…"))
	// The input counts a placeholder in runes, which wide names overrun, so it
	// draws only the caret's cell.
	in.Placeholder = string(hint[:1])
	in.SetWidth(0)
	// None of the names takes a press: a press in an empty field is for the caret.
	return in.View() + PlaceholderStyle().Render(string(hint[1:]))
}

// inputView renders the field's input line (no label), honoring focus.
func (f *Field) inputView(focused bool) string {
	switch f.kind {
	case kindText:
		if f.oneHint && f.in.Value() == "" {
			return f.hintView(focused)
		}
		if !focused && f.masked != nil {
			if m := f.masked(f.in.Value()); m != f.in.Value() {
				shown := *f
				shown.in.SetValue(m)
				return shown.textView()
			}
		}
		return f.textView()
	case kindArea:
		return strings.ReplaceAll(f.area.View(), tabStand, " ")
	}
	base := lipgloss.NewStyle()
	if f.kind == kindSelect || f.inline {
		cur := ""
		switch {
		case f.inline && f.on:
			cur = f.onLabel
		case f.inline:
			cur = f.offLabel
		case len(f.options) > 0:
			cur = f.options[f.sel]
		}
		c := style.Fg
		if focused {
			c = style.Primary
		}
		capSt := base.Foreground(style.Faintc)
		return capSt.Render(icons.ASCII("‹ ")) + base.Bold(true).Foreground(c).Render(cur) + capSt.Render(icons.ASCII(" ›"))
	}
	choice := func(sel bool, label string) string {
		mark, st := "○", base.Foreground(style.Faintc)
		if icons.Current() == icons.ModeOff {
			mark = "( )"
		}
		if sel {
			mark = "◉"
			if icons.Current() == icons.ModeOff {
				mark = "(*)"
			}
			c := style.Fg
			if focused {
				c = style.Primary
			}
			st = base.Bold(true).Foreground(c)
		}
		return st.Render(mark + " " + label)
	}
	return choice(f.on, f.onLabel) + base.Render("   ") + choice(!f.on, f.offLabel)
}

// Form owns focus order and completion state for its fields.
type Form struct {
	// StayOnEmpty keeps enter on a blank field that has a submit check, with
	// what that check says under it.
	StayOnEmpty bool

	fields    []*Field
	focus     int
	completed bool
	blurred   bool     // no field has the keyboard, so none draws as focused
	width     int      // content width of the labels
	height    int      // maximum rendered rows; 0 means unconstrained
	visible   []bool   // per-field visibility; nil means every field is visible
	offers    bool     // some field has offered completions; every field then gets a note row
	wrapErrs  bool     // errors wrap instead of being cut; see WrapErrors
	drawn     []int    // the field on each row of the last View, -1 for none
	name      string   // names the regions; "" draws none
	order     []int    // the fields in the order SetSentence draws them; nil is their own
	words     []string // the words of SetSentence
	widths    []int    // the width of each field of SetSentence; nil stacks them
	after     string   // what ends the line of SetSentence
	shares    []int    // how the fields drawn side by side share the width
	start     int      // the first row of the last View
	pinned    bool     // the window stays at held and does not follow the focus
	held      int
	heldW     int // the size held was chosen at; at any other the window follows the focus
	heldH     int
	dirty     bool // see MarkDirty
	short     bool // see SetShort
	counts    bool // see CountHidden
	spreads   bool // see SpreadPaste
}

// NewForm builds a form; the first field takes focus on Init.
func NewForm(fields ...*Field) *Form {
	f := &Form{fields: fields}
	f.rebase()
	return f
}

// SetWidth sizes every input to the available content width.
func (f *Form) SetWidth(w int) {
	f.width = w
	f.resize()
}

func (f *Form) resize() {
	for i, fl := range f.fields {
		w := f.width
		if f.inRow(i) {
			w = f.columnWidth(i)
		}
		if i < len(f.widths) {
			w = f.widths[i]
		}
		fl.setWidth(w)
	}
}

const (
	columnGap = 2
	columnMin = 18
)

// SetRow draws the first len(shares) fields side by side, the width shared out
// between them, when each then gets at least columnMin columns, and one under
// another otherwise.
func (f *Form) SetRow(shares ...int) {
	f.shares = shares
	if f.width > 0 {
		f.resize()
	}
}

// columnWidth is the columns of field i of the row. The last takes what
// rounding leaves.
func (f *Form) columnWidth(i int) int {
	room, all := f.width-(len(f.shares)-1)*columnGap, 0
	for _, n := range f.shares {
		all += n
	}
	if i < len(f.shares)-1 {
		return room * f.shares[i] / all
	}
	left := room
	for j := range i {
		left -= f.columnWidth(j)
	}
	return left
}

// inRow reports whether field i is drawn beside others.
func (f *Form) inRow(i int) bool {
	if i >= len(f.shares) {
		return false
	}
	for j := range f.shares {
		if f.columnWidth(j) < columnMin {
			return false
		}
	}
	return true
}

// SpreadPaste makes a paste of a whole tuple, "user relation object", into the
// first field fill the first three.
func (f *Form) SpreadPaste() { f.spreads = true }

// spread shares a tuple pasted into the first field out between the first three,
// and goes on to the first field still empty, else the third. It returns nil when
// there was no tuple to share out.
func (f *Form) spread() tea.Cmd {
	if !f.spreads || f.focus != 0 {
		return nil
	}
	parts := strings.Fields(f.fields[0].value())
	// A first word without a ":" names no user, so it is not a tuple.
	if len(parts) != 3 || !strings.Contains(parts[0], ":") {
		return nil
	}
	for i, p := range parts {
		f.fields[i].setValue(p)
		f.fields[i].err = "" // what it said was about the old value
	}
	next := 2
	for i := 3; i < len(f.fields); i++ {
		if f.Visible(i) && f.fields[i].value() == "" {
			next = i
			break
		}
	}
	return f.FocusIndex(next)
}

// SetShort drops the blank row under each input, for a window with no rows to
// spare. A row with an error or the matches on it stays.
func (f *Form) SetShort(short bool) { f.short = short }

// CountHidden makes a form too tall for its height say how many fields are
// above and below what it shows.
func (f *Form) CountHidden() { f.counts = true }

// marked reports whether rows of a form h rows high go to counting the hidden
// fields: not where that would leave too little for a label and its input.
func (f *Form) marked(h int) bool { return f.counts && h >= 4 }

// SetHeight clamps the rendered form to a scrolling window. The window follows
// the focused field, including its inline validation error when possible.
func (f *Form) SetHeight(h int) {
	if h < 1 {
		h = 1
	}
	f.height = h
}

// Init focuses the first field.
func (f *Form) Init() tea.Cmd {
	if len(f.fields) == 0 {
		return nil
	}
	f.focus, f.blurred, f.pinned = 0, false, false
	f.rebase()
	return f.fields[0].enter()
}

// Update routes keys: tab/down and shift+tab/up cycle, enter submits,
// everything else edits the focused field.
func (f *Form) Update(msg tea.Msg) tea.Cmd {
	if len(f.fields) == 0 || f.completed {
		return nil
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		f.pinned = false
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "down":
			if f.fields[f.focus].leaves(1) {
				return f.moveFocus(1)
			}
		case "up":
			if f.fields[f.focus].leaves(-1) {
				return f.moveFocus(-1)
			}
		case "tab":
			return f.moveFocus(1)
		case "shift+tab":
			return f.moveFocus(-1)
		case "enter":
			// Enter advances to the next field; on the last visible field it
			// submits. The last field can be hidden, and moveFocus wraps past
			// hidden fields, so measuring from the last field alone never
			// submitted.
			if fl := f.fields[f.focus]; f.StayOnEmpty && fl.atSubmit != nil && strings.TrimSpace(fl.value()) == "" {
				if err := fl.atSubmit(fl.value()); err != nil {
					fl.err = err.Error()
					return nil
				}
			}
			last := len(f.fields) - 1
			for last > 0 && !f.Visible(last) {
				last--
			}
			if f.placeOf(f.focus) >= f.placeOf(last) {
				f.submit()
				return nil
			}
			return f.moveFocus(1)
		case "ctrl+s", "ctrl+enter":
			// Submit from any field (e.g. skip optional trailing fields). ctrl+s
			// is the portable binding; ctrl+enter also works where the terminal
			// can distinguish it.
			f.submit()
			return nil
		}
	}
	fl := f.fields[f.focus]
	before := fl.value()
	typed := fl.in.Value()
	cmd := fl.update(msg)
	if fl.kind == kindText {
		dropped := fl.replaceTaken(typed, msg)
		// A paste is what changes a value without being a key press: the
		// terminal's, or what the input read from the clipboard itself.
		if _, key := msg.(tea.KeyPressMsg); !key && fl.value() != before && (typed == "" || dropped) {
			if next := f.spread(); next != nil {
				return next
			}
		}
	}
	if fl.err != "" && fl.value() != before {
		fl.err = "" // an error shows after leaving a field or on submit, never while typing
	}
	return cmd
}

// fieldAt is the field drawn in place p, and placeOf the place field i is in.
func (f *Form) fieldAt(p int) int {
	if p < len(f.order) {
		return f.order[p]
	}
	return p
}

func (f *Form) placeOf(i int) int {
	if p := slices.Index(f.order, i); p >= 0 {
		return p
	}
	return i
}

func (f *Form) moveFocus(d int) tea.Cmd {
	next, at := f.focus, f.placeOf(f.focus)
	for i := 0; i < len(f.fields); i++ {
		at = (at + d + len(f.fields)) % len(f.fields)
		next = f.fieldAt(at)
		if f.Visible(next) {
			break
		}
	}
	if next == f.focus {
		return nil // nowhere to go: leave the field, and any error it shows, alone
	}
	f.fields[f.focus].leave()
	f.focus, f.blurred, f.pinned = next, false, false
	return f.fields[f.focus].enter()
}

// Blur drops the caret and the focused label from the focused field without
// moving focus, so a form that is not being edited shows none. FocusIndex, Init
// or Resume refocuses it.
func (f *Form) Blur() {
	if len(f.fields) > 0 {
		f.fields[f.focus].blur()
		f.blurred = true
	}
}

// FocusIndex focuses the field at index i (clamped), blurring the current one.
// Used to keep the cursor on a control across a form rebuild.
func (f *Form) FocusIndex(i int) tea.Cmd {
	if len(f.fields) == 0 {
		return nil
	}
	if i < 0 {
		i = 0
	}
	if i >= len(f.fields) {
		i = len(f.fields) - 1
	}
	if i == f.focus {
		f.fields[i].blur()
	} else {
		f.fields[f.focus].leave()
	}
	f.focus, f.blurred, f.pinned = i, false, false
	return f.fields[i].enter()
}

// FieldAt is the index of the field drawn on the given row of the last View, or
// -1 when the row shows none: a blank row between fields, or one outside it. A
// row that holds fields side by side is the focused one's, else the first's.
func (f *Form) FieldAt(row int) int {
	if row < 0 || row >= len(f.drawn) {
		return -1
	}
	return f.drawn[row]
}

// SetSuggestions opts text field i into completion from s: faint ghost text
// after the cursor and a matches line under the field while it is focused.
// right at the end of the text accepts the ghost; ctrl+n and ctrl+p cycle the
// matches. tab, shift+tab, up and down keep moving through the form. It does
// nothing for other field kinds or an out-of-range i, and a nil or empty s
// turns suggestions off again.
func (f *Form) SetSuggestions(i int, s []string) {
	if i < 0 || i >= len(f.fields) || f.fields[i].kind != kindText {
		return
	}
	fl := f.fields[i]
	if len(s) > 0 {
		f.offers = true
	}
	shown := make([]string, len(s))
	for j, c := range s {
		shown[j] = style.SanitizeValue(c)
		fl.markedSuggest = fl.markedSuggest || shown[j] != c
	}
	s = shown
	// The playground sets them after each key, so only another list ends the
	// stepping.
	if !slices.Equal(fl.suggest, s) {
		fl.step = 0
	}
	if len(s) == 0 {
		// Clear the matches while ShowSuggestions is still on: the input skips
		// its refresh once it is off, which would leave a stale ghost behind.
		fl.suggest, fl.notes = nil, nil
		fl.in.SetSuggestions(nil)
		fl.in.ShowSuggestions = false
		fl.in.KeyMap.AcceptSuggestion.SetEnabled(false)
		return
	}
	if fl.suggest == nil {
		fl.in.ShowSuggestions = true
		fl.in.KeyMap.AcceptSuggestion = binding.NewBinding(binding.WithKeys("right"))
		fl.in.KeyMap.NextSuggestion = binding.NewBinding(binding.WithKeys("ctrl+n"))
		fl.in.KeyMap.PrevSuggestion = binding.NewBinding(binding.WithKeys("ctrl+p"))
	}
	fl.suggest = s
	fl.in.SetSuggestions(fl.suggest)
}

// SetSuggestionNotes gives the candidates of text field i a note each, shown
// after the one that is highlighted on the matches line. Like SetSuggestions it
// does nothing for other field kinds or an out-of-range i; nil takes them away.
func (f *Form) SetSuggestionNotes(i int, notes map[string]string) {
	if i < 0 || i >= len(f.fields) || f.fields[i].kind != kindText {
		return
	}
	f.fields[i].notes = nil
	for c, note := range notes {
		if f.fields[i].notes == nil {
			f.fields[i].notes = make(map[string]string, len(notes))
		}
		f.fields[i].notes[style.SanitizeValue(c)] = note
	}
}

// HasCompletion reports whether the focused field is showing a completion
// ghost that right (at the end of the text) would accept.
func (f *Form) HasCompletion() bool {
	fl := f.fields[f.focus]
	if fl.kind != kindText || fl.suggest == nil || !fl.in.Focused() {
		return false
	}
	val := []rune(fl.in.Value())
	return fl.in.Position() >= len(val) && offersCompletion(fl.in.CurrentSuggestion(), fl.in.Value())
}

// HasGhost reports whether the focused field draws completion text after the
// cursor. A completion that only changes the case draws none.
func (f *Form) HasGhost() bool {
	if !f.HasCompletion() {
		return false
	}
	in := f.fields[f.focus].in
	return len([]rune(in.CurrentSuggestion())) > len([]rune(in.Value()))
}

// offersCompletion reports whether accepting suggestion s changes value: it is
// longer, or spelled in another case.
func offersCompletion(s, value string) bool {
	return len([]rune(s)) > len([]rune(value)) || (len([]rune(s)) == len([]rune(value)) && s != value && s != "")
}

// FocusedIndex returns the index of the currently focused field. Used to
// capture focus before a form rebuild so it can be restored via FocusIndex.
func (f *Form) FocusedIndex() int { return f.focus }

// AtFocus is what field i held when it last got the focus.
func (f *Form) AtFocus(i int) string {
	if i < 0 || i >= len(f.fields) {
		return ""
	}
	return f.fields[i].atFocus
}

// FocusedError returns the validation error the focused field shows, or "". A
// blocked submit moves focus to the first invalid field, so after one this is
// the message the user needs to act on.
func (f *Form) FocusedError() string {
	if len(f.fields) == 0 {
		return ""
	}
	return f.fields[f.focus].err
}

// FocusedMultiLine reports whether the focused field is a text area, the only
// kind where alt+enter starts a new line.
func (f *Form) FocusedMultiLine() bool {
	return len(f.fields) > 0 && f.fields[f.focus].kind == kindArea
}

// FocusedLabel returns the label of the focused field.
func (f *Form) FocusedLabel() string { return f.fields[f.focus].label }

// SetVisible shows or hides a field. Hidden fields are skipped by focus
// movement and omitted from View, but keep their value so unhiding restores it.
func (f *Form) SetVisible(i int, visible bool) {
	if i < 0 || i >= len(f.fields) {
		return
	}
	f.ensureVisible()
	f.visible[i] = visible
}

// Visible reports whether a field is shown.
func (f *Form) Visible(i int) bool {
	if i < 0 || i >= len(f.fields) || f.visible == nil {
		return i >= 0 && i < len(f.fields)
	}
	return f.visible[i]
}

// Position is the focused field's place among the visible ones, 1-based, and
// how many fields are visible.
func (f *Form) Position() (at, of int) {
	for i := range f.fields {
		if !f.Visible(i) {
			continue
		}
		of++
		if i <= f.focus {
			at++
		}
	}
	return max(at, 1), of
}

// SetCursor moves the caret within a field's text.
func (f *Form) SetCursor(i, pos int) {
	if i < 0 || i >= len(f.fields) {
		return
	}
	f.fields[i].setCursor(pos)
}

// Cursor reports the caret's rune offset within field i, so a caller can see
// what it is about to Insert into. Non-text fields have no caret and report 0.
func (f *Form) Cursor(i int) int {
	if i < 0 || i >= len(f.fields) {
		return 0
	}
	return f.fields[i].cursor()
}

// Insert splices text into field i at its caret, leaving the caret after the
// inserted text so the user can keep typing where they left off.
func (f *Form) Insert(i int, text string) {
	if i < 0 || i >= len(f.fields) {
		return
	}
	f.fields[i].insert(text)
}

// Carets reports every field's caret, in field order: -1 for a field that is
// not being edited, 0 for one without a caret. Pair it with SetCarets to carry
// the caret across a rebuild.
func (f *Form) Carets() []int {
	out := make([]int, len(f.fields))
	for i, fl := range f.fields {
		if out[i] = -1; fl.entered {
			out[i] = fl.cursor()
		}
	}
	return out
}

// SetCarets restores carets saved by Carets, in field order. Each one is
// clamped to its field's current value; extra entries are ignored, and missing
// or negative ones leave the field's caret where it is.
func (f *Form) SetCarets(carets []int) {
	for i, fl := range f.fields {
		if i < len(carets) && carets[i] >= 0 {
			fl.setCursor(carets[i])
		}
	}
}

func (f *Form) ensureVisible() {
	if f.visible == nil {
		f.visible = make([]bool, len(f.fields))
		for i := range f.visible {
			f.visible[i] = true
		}
	}
}

func (f *Form) submit() {
	ok := true
	firstInvalid := -1
	for p := range f.fields {
		i := f.fieldAt(p)
		fl := f.fields[i]
		fl.err = ""
		// A hidden field does not apply, so it cannot fail the submit: focus
		// would move to a field nobody can see, and every enter after it would
		// fail the same way.
		if !f.Visible(i) {
			continue
		}
		var err error
		if fl.validate != nil {
			err = fl.validate(fl.value())
		}
		if err == nil && fl.atSubmit != nil {
			err = fl.atSubmit(fl.value())
		}
		if err != nil {
			fl.err = err.Error()
			ok = false
			if firstInvalid < 0 {
				firstInvalid = i
			}
		}
	}
	f.completed, f.pinned = ok, false
	if !ok && firstInvalid >= 0 && firstInvalid != f.focus {
		f.fields[f.focus].leave()
		f.focus = firstInvalid
		fl := f.fields[f.focus]
		err := fl.err // focusing clears it, and it is what the user has to read
		fl.enter()
		fl.err = err
	}
}

// Completed reports whether a submit passed validation.
func (f *Form) Completed() bool { return f.completed }

// Resume reopens a completed form without discarding its values, allowing
// application-level validation errors to be corrected in place.
func (f *Form) Resume() {
	f.completed, f.blurred, f.pinned = false, false, false
	if len(f.fields) > 0 {
		f.fields[f.focus].focus()
	}
}

// Values returns every field's current value, in field order (toggles as
// "true"/"false").
func (f *Form) Values() []string {
	vals := make([]string, len(f.fields))
	for i, fl := range f.fields {
		vals[i] = fl.value()
	}
	return vals
}

// SetValues fills each field with the corresponding entry in vals, in field
// order. Bounds-safe: extra vals are ignored, missing ones leave the field
// untouched.
func (f *Form) SetValues(vals []string) {
	f.dirty = false
	for i, fl := range f.fields {
		if i < len(vals) {
			fl.setValue(vals[i])
			fl.seed, fl.set, fl.base = vals[i], fl.value(), fl.value()
		}
	}
}

// Source is field i's value to write back: what SetValues gave it until the
// user edits it, then what it holds. A field shows its value sanitized, so
// writing back what it shows would rewrite text nobody touched.
func (f *Form) Source(i int) string {
	if i < 0 || i >= len(f.fields) {
		return ""
	}
	fl := f.fields[i]
	if v := fl.value(); v != fl.set {
		return v
	}
	return fl.seed
}

// Reset clears values, errors, and completion, refocusing the first field.
func (f *Form) Reset() {
	for _, fl := range f.fields {
		fl.setValue("")
		fl.seed, fl.set = "", fl.value()
		fl.err = ""
		fl.leave()
	}
	f.completed, f.blurred, f.pinned = false, false, false
	f.rebase()
	f.dirty = false
	f.focus = 0
	if len(f.fields) > 0 {
		f.fields[0].enter()
	}
}

// WrapErrors shows a validation message that is wider than the form on as many
// rows as it takes, for messages that must be read whole.
func (f *Form) WrapErrors() *Form {
	f.wrapErrs = true
	return f
}

// errRow is the validation row: err in red, cut to one row with an ellipsis
// when it is wider than the form, or blank when there is no error.
func (f *Form) errRow(err string) string {
	if err == "" {
		return ""
	}
	// The marker says "error" without colour. The matches row sits in the
	// same slot.
	mark := "✗ "
	if icons.Current() == icons.ModeOff {
		mark = "x "
	}
	msg := "  " + mark + err // under the typed text
	switch {
	case f.wrapErrs && f.width > 4:
		// Later rows start under the message, past the marker.
		msg = "  " + mark + strings.ReplaceAll(ansi.Wrap(err, f.width-4, ""), "\n", "\n    ")
	case f.width > 0:
		msg = ansi.Truncate(msg, f.width, "…")
	}
	return lipgloss.NewStyle().Foreground(style.Red).Render(msg)
}

// hasNoteRow reports whether field i keeps a row under its input. It is there
// whenever a message could appear (and between fields), so labels never move as
// one comes or goes.
func (f *Form) hasNoteRow(i int) bool {
	fl := f.fields[i]
	last := i
	if f.inRow(i) {
		last = len(f.shares) - 1
	}
	// A switch shows no message, so as the last field it needs no row under
	// it: the one that parts it from the list above is over it.
	if i > 0 && f.listsOverSwitch(i-1) && !f.hasVisibleAfter(i) {
		return false
	}
	return f.hasVisibleAfter(last) || fl.validate != nil || fl.atSubmit != nil || fl.err != "" || f.offers
}

// EndsWithNoteRow reports whether the whole form's last row is a note row,
// which already parts the last input from whatever follows.
func (f *Form) EndsWithNoteRow() bool {
	for i := len(f.fields) - 1; i >= 0; i-- {
		if f.Visible(i) {
			// Fields side by side share one note row.
			for j := i; j >= 0 && f.inRow(i) && f.inRow(j); j-- {
				if f.Visible(j) && f.hasNoteRow(j) {
					return true
				}
			}
			return f.hasNoteRow(i)
		}
	}
	return false
}

// listsOverSwitch reports whether field i is one that lists candidates under
// itself, right over a switch. In a sentence a blank row then parts the two; in
// a column the switch keeps the distance the fields have. The row is there
// wherever the caret is, or the switch would move with it. The candidates are set
// only once a field has the caret, so this asks how the field was made.
func (f *Form) listsOverSwitch(i int) bool {
	if !f.fields[i].oneHint {
		return false
	}
	for i++; i < len(f.fields); i++ {
		if f.Visible(i) {
			return f.fields[i].kind == kindToggle && f.fields[i].inline // a NewSwitch
		}
	}
	return false
}

// hasVisibleAfter reports whether a visible field follows field i.
func (f *Form) hasVisibleAfter(i int) bool {
	for j := i + 1; j < len(f.fields); j++ {
		if f.Visible(j) {
			return true
		}
	}
	return false
}

// stacked is every visible field's rows before SetHeight's window: the rows,
// the field each belongs to, and where each field and its input start.
type stacked struct {
	blocks            [][]string
	starts, labelRows []int
	inputEnds         []int // the row after each field's input, within its block
	lines             []string
	owners            []int // the field each of lines belongs to, -1 for none
}

// FullHeight is the rows View would draw with no height limit.
func (f *Form) FullHeight() int { return len(f.stack().lines) }

// FitHeight is the most rows, up to h, at which a form too tall for h ends on
// an input rather than on a blank row or a label left without one. It keeps
// room for one field's label, input and message, and gives h when no such
// height does.
func (f *Form) FitHeight(h int) int {
	s := f.stack()
	// The count of hidden fields takes whatever row a field would leave blank.
	if len(s.lines) <= h || f.marked(h) {
		return h
	}
	for n := h; n >= 3; n-- {
		for i := range s.blocks {
			if row := n - 1 - s.starts[i]; s.blocks[i] != nil && row >= s.labelRows[i] && row < s.inputEnds[i] {
				return n
			}
		}
	}
	return h
}

func (f *Form) stack() stacked {
	blocks := make([][]string, len(f.fields))
	starts := make([]int, len(f.fields))
	labelRows := make([]int, len(f.fields))
	inputEnds := make([]int, len(f.fields))
	var lines []string
	var owners []int
	first := len(f.widths)
	if first > 0 {
		block, owner := f.sentence()
		for j := range first {
			blocks[j], labelRows[j], inputEnds[j] = block, 1, 2
		}
		lines, owners = block, owner
	}
	for i := first; i < len(f.fields); {
		n := 1
		if i == 0 && f.inRow(i) {
			n = len(f.shares)
		}
		var cells []cell
		labels := 0
		for j := i; j < i+n; j++ {
			starts[j] = len(lines)
			if f.Visible(j) {
				w := f.width
				if n > 1 {
					w = f.columnWidth(j)
				}
				cells = append(cells, f.cell(j, w))
				labels = max(labels, cells[len(cells)-1].labelRows)
			}
		}
		i += n
		if len(cells) == 0 {
			continue
		}
		block, owner, input := f.join(cells, labels, n > 1)
		for _, c := range cells {
			blocks[c.field], labelRows[c.field], inputEnds[c.field] = block, labels, input
		}
		lines = append(lines, block...)
		owners = append(owners, owner...)
	}
	return stacked{blocks, starts, labelRows, inputEnds, lines, owners}
}

// cell is one field's rows: its label, its input and its note row.
type cell struct {
	field, labelRows int
	w                int // its columns
	input            int // the row after the input
	lines            []string
	note             bool // the last row is a note row with something on it
}

// cell draws field i in w columns.
func (f *Form) cell(i, w int) cell {
	fl := f.fields[i]
	focused := i == f.focus && !f.completed && !f.blurred
	// The focused field is a bold primary label; the others are muted.
	// Width: a label longer than the form's width otherwise renders at its
	// natural size and pushes whatever the caller draws around the form (a
	// frame, a neighbouring pane) wider than the space the form was given.
	labelSt := lipgloss.NewStyle().Foreground(style.Muted).Width(w)
	if focused {
		labelSt = labelSt.Bold(true).Foreground(style.Primary)
	}
	if f.inRow(i) {
		labelSt = labelSt.Align(lipgloss.Center)
	}
	value := strings.TrimRight(fl.inputView(focused), "\n")
	c := cell{field: i, w: w}
	if fl.inline && (w <= 0 || lipgloss.Width(fl.label)+2+lipgloss.Width(value) <= w) {
		c.lines = []string{labelSt.UnsetWidth().Render(fl.label) + "  " + value}
	} else {
		c.lines = strings.Split(labelSt.Render(fl.label), "\n")
		c.labelRows = len(c.lines)
		c.lines = append(c.lines, fl.box(value, w, focused)...)
	}
	c.input = len(c.lines)
	// The note row under the input holds the field's error, else the focused
	// field's matches, else nothing.
	if f.hasNoteRow(i) {
		note := f.errRow(fl.err)
		// A field beside others has less room than the form.
		if note != "" && w > 0 && !f.wrapErrs {
			note = ansi.Truncate(note, w, "…")
		}
		if fl.err == "" && focused && f.offers {
			// In the column the typed text starts in.
			if m := fl.matchesLine(max(w-2, 0)); m != "" {
				note = "  " + m
			}
		}
		c.note = note != ""
		if c.note || !f.short {
			c.lines = append(c.lines, strings.Split(note, "\n")...)
		}
	}
	return c
}

// box puts the input's rows behind the bar's column. Text inputs are filled
// across the width, the focused one a step brighter; mono, which paints
// nothing, brackets them instead.
func (f *Field) box(value string, w int, focused bool) []string {
	bar, bg := " ", style.BgRaised
	if focused {
		bar, bg = lipgloss.NewStyle().Foreground(style.Primary).Render(focusBar()), style.BgHighlight
	}
	lines := strings.Split(value, "\n")
	if f.kind != kindText && f.kind != kindArea {
		for i, l := range lines {
			lines[i] = bar + " " + l
		}
		return lines
	}
	open, shut := " ", " "
	if style.Active.Name == "mono" {
		open, shut, bg = "[", "]", nil
	}
	for i, l := range lines {
		if w <= 0 {
			lines[i] = bar + open + l + shut
			continue
		}
		inner := max(w-3, 2) // the input draws two cells at its narrowest
		l = ansi.Truncate(l, inner, "")
		l += strings.Repeat(" ", max(inner-lipgloss.Width(l), 0))
		lines[i] = style.ReadableRows(ansi.Truncate(bar+open+l+shut, w, ""), w, bg)
	}
	return lines
}

// join puts cells side by side, their inputs level, and marks what can be
// pressed. owner is the field of each row, -1 for a row that only parts fields.
func (f *Form) join(cells []cell, labels int, beside bool) (block []string, owner []int, input int) {
	height := 0
	for i := range cells {
		c := &cells[i]
		if pad := labels - c.labelRows; pad > 0 {
			c.lines = append(make([]string, pad), c.lines...)
			c.input += pad
		}
		height = max(height, len(c.lines))
		input = max(input, c.input)
	}
	block, owner = make([]string, height), make([]int, height)
	for row := range block {
		owner[row] = -1
		parts := make([]string, len(cells))
		for k, c := range cells {
			line := ""
			if row < len(c.lines) {
				line = c.lines[row]
			}
			// A blank note row only parts the fields: it is nobody's.
			mine := row < c.input || c.note && row < len(c.lines)
			if mine && (owner[row] < 0 || c.field == f.focus) {
				owner[row] = c.field
			}
			if beside {
				line += strings.Repeat(" ", max(c.w-lipgloss.Width(line), 0))
			}
			if row < c.input {
				line = hit.Mark(f.id("field", c.field), line)
			}
			parts[k] = line
		}
		block[row] = strings.Join(parts, strings.Repeat(" ", columnGap))
	}
	return block, owner, input
}

// View renders fields stacked: label, input, and a note row for an error or
// the matches. The focused field's label is bold and primary; the others are
// muted, so only the active field is emphasized.
func (f *Form) View() string {
	if !f.marked(f.height) || f.FullHeight() <= f.height {
		return f.view()
	}
	return f.countedView()
}

// countedView is view with a "more" line for the fields above and below the
// window, which gives up the rows those lines take.
func (f *Form) countedView() string {
	height, held := f.height, f.heldH
	defer func() { f.height, f.heldH = height, held }()
	var rows []string
	var above, below int
	// One line is usually enough; fields hidden both ways need two.
	for marks := 1; marks <= 2; marks++ {
		f.height = height - marks
		if held == height {
			f.heldH = f.height // the window stays where it was held
		}
		rows = strings.Split(f.view(), "\n")
		s := f.stack()
		above, below = 0, 0
		for i := range s.blocks {
			fields := 1
			if i == 0 && f.inRow(0) {
				fields = len(f.shares)
			}
			switch input := s.starts[i] + s.labelRows[i]; {
			case s.blocks[i] == nil:
			case input < f.start:
				above += fields
			case input >= f.start+f.height:
				below += fields
			}
		}
		if min(above, 1)+min(below, 1) <= marks {
			break
		}
	}
	drawn := f.drawn
	// The count follows the last field shown, not the padding under it.
	for len(rows) > 0 && drawn[len(rows)-1] < 0 { // an empty input is a field's
		rows, drawn = rows[:len(rows)-1], drawn[:len(rows)-1]
	}
	drawn = slices.Clone(drawn)
	if above > 0 {
		rows, drawn = append([]string{picker.MoreMark("↑", above)}, rows...), append([]int{-1}, drawn...)
	}
	if below > 0 {
		rows, drawn = append(rows, picker.MoreMark("↓", below)), append(drawn, -1)
	}
	for len(rows) < height {
		rows, drawn = append(rows, ""), append(drawn, -1)
	}
	f.drawn = drawn
	return strings.Join(rows, "\n")
}

// view is View without the count of hidden fields.
func (f *Form) view() string {
	s := f.stack()
	blocks, starts, labelRows, lines, owners := s.blocks, s.starts, s.labelRows, s.lines, s.owners
	f.drawn = owners
	windowed := f.height > 0 && len(lines) > f.height
	// Sizes are compared here, not in the setters: a caller may measure at one
	// height and draw at another on every frame.
	if windowed && f.pinned && f.width == f.heldW && f.height == f.heldH {
		f.start = min(f.held, len(lines)-f.height)
		return strings.Join(f.window(s, f.start, f.start+f.height), "\n")
	}
	f.start = 0
	if windowed && blocks[f.focus] != nil {
		focusBlock := blocks[f.focus]
		if f.fields[f.focus].err != "" && len(focusBlock) > f.height {
			// The message wins over the label. Rows are cut, never wrapped, so
			// the window keeps its height inside a narrow box.
			cut := func(s string) string {
				if f.width <= 0 {
					return s
				}
				return ansi.Truncate(s, f.width, "…")
			}
			end := starts[f.focus] + len(focusBlock)
			f.drawn = owners[end-f.height : end]
			f.start = end - f.height
			if f.height == 1 {
				return cut(focusBlock[len(focusBlock)-1])
			}
			// The block's last rows: the input's tail and the message.
			rows := focusBlock[len(focusBlock)-f.height:]
			for i := range rows {
				rows[i] = cut(rows[i])
			}
			return strings.Join(rows, "\n")
		}
		start := starts[f.focus]
		end := start + len(blocks[f.focus])
		if f.height >= 3 && end-start <= f.height {
			// Scroll by whole fields: the window opens on a field's label row.
			var begins []int
			for i := range blocks {
				if blocks[i] != nil {
					begins = append(begins, starts[i])
				}
			}
			ideal := start - (f.height-(end-start))/2
			best, fits := -1, false
			for _, b := range begins {
				if b > start || b+f.height < end {
					continue
				}
				whole := b+f.height <= len(lines)
				if whole != fits && fits {
					continue
				}
				if best < 0 || (whole && !fits) || (whole == fits && abs(b-ideal) < abs(best-ideal)) {
					best, fits = b, whole
				}
			}
			end = min(best+f.height, len(lines))
			f.start = best
			win := f.window(s, best, end)
			for len(win) < f.height {
				win = append(win, "")
				f.drawn = append(f.drawn, -1)
			}
			return strings.Join(win, "\n")
		}
		if f.height <= labelRows[f.focus] && f.fields[f.focus].err == "" {
			// No room for the whole label and the input: the input, where the
			// user types, under as much of the label as fits.
			end := start + labelRows[f.focus] + 1
			f.drawn = owners[end-f.height : end]
			f.start = end - f.height
			return strings.Join(lines[end-f.height:end], "\n")
		}
		if end-start >= f.height {
			end = start + f.height
		} else {
			padding := (f.height - (end - start)) / 2
			start -= padding
			if start < 0 {
				start = 0
			}
			end = start + f.height
			if end > len(lines) {
				end = len(lines)
				start = end - f.height
			}
		}
		// Blank rows (the field above's note) are
		// not worth opening on: slide past them while rows remain below.
		for end < len(lines) && strings.TrimSpace(ansi.Strip(lines[start])) == "" {
			start++
			end++
		}
		f.start = start
		lines = f.window(s, start, end)
	}
	return strings.Join(lines, "\n")
}

// window is a copy of rows start to end, with f.drawn in step. A label whose
// input is below the window is left blank: alone it reads as a field with no
// value.
func (f *Form) window(s stacked, start, end int) []string {
	win := append([]string(nil), s.lines[start:end]...)
	f.drawn = append([]int(nil), s.owners[start:end]...)
	for i := range s.blocks {
		if s.blocks[i] == nil || s.starts[i]+s.labelRows[i] < end {
			continue
		}
		for r := max(s.starts[i], start); r < end; r++ {
			win[r-start], f.drawn[r-start] = "", -1
		}
	}
	return win
}

// focusBar is the bar beside the focused field.
func focusBar() string { return icons.Bar() }

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
