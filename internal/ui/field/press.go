package field

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// SetName makes the form draw regions: "field:<name>:<n>" on field n and
// "fill:<name>:<n>" on the n-th of its Completions.
func (f *Form) SetName(name string) {
	f.name = name
	for _, fl := range f.fields {
		fl.fill = ""
		if name != "" {
			fl.fill = "fill:" + name + ":"
		}
	}
}

// mark makes s the press that takes the k-th completion.
func (f *Field) mark(k int, s string) string {
	if f.fill == "" {
		return s
	}
	return hit.Mark(f.fill+strconv.Itoa(k), s)
}

func (f *Form) id(kind string, n int) string {
	if f.name == "" {
		return ""
	}
	return kind + ":" + f.name + ":" + strconv.Itoa(n)
}

// Press does what a press on one of the form's regions asks for, and reports
// whether the region was one of them: it focuses a field and puts the caret on
// the pressed letter, flips a switch, moves a select on or takes a completion.
func (f *Form) Press(h hit.Hit) (tea.Cmd, bool) {
	if f.name == "" || f.completed {
		return nil, false
	}
	kind, rest, _ := strings.Cut(h.ID, ":")
	num, ok := strings.CutPrefix(rest, f.name+":")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || n < 0 {
		return nil, false
	}
	switch kind {
	case "fill":
		if n < len(f.Completions()) {
			f.take(f.fields[f.focus].matches()[n])
			return nil, true
		}
	case "field":
		if n < len(f.fields) && f.Visible(n) {
			return f.pressField(n, h), true
		}
	}
	return nil, false
}

func (f *Form) pressField(i int, h hit.Hit) tea.Cmd {
	fl := f.fields[i]
	s := f.stack()
	// The region's top is the field's first row, or the window's.
	row := max(f.start-s.starts[i], 0) + h.Y - s.labelRows[i]
	col := h.X - 2 // the bar and the gap
	start := f.start
	// Pressing the field again, to mend it, must not take its message away.
	again, msg := i == f.focus, fl.err

	// Where the letter is has to be read before focusing moves anything.
	place := func() {}
	switch {
	case row < 0: // the label
	case fl.kind == kindText:
		if i == f.focus && f.ghostAt(col) {
			f.take(fl.in.CurrentSuggestion())
			return nil
		}
		pos := fl.letterAt(col)
		fl.entered = true // so focusing leaves the window on the value alone
		place = func() {
			fl.in.SetCursor(pos)
			fl.snapCaret()
		}
	case fl.kind == kindArea:
		top := fl.area.ScrollYOffset()
		fl.entered = true
		place = func() {
			CaretToCell(&fl.area, top, top+row, col)
			fl.snapCaret()
		}
	default:
		k := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		// A select starts with "‹ ", which goes back as the left key does.
		if fl.kind == kindSelect && col < lipgloss.Width("‹ ") {
			k = tea.KeyPressMsg{Code: tea.KeyLeft}
		}
		place = func() {
			fl.update(k)
			fl.err = ""
		}
	}
	cmd := f.FocusIndex(i)
	if again {
		fl.err = msg
	}
	place()
	// What was pressed stays under the pointer.
	f.pin(start)
	return cmd
}

// pin holds the window at row until a key or another size.
func (f *Form) pin(row int) {
	f.pinned, f.held, f.heldW, f.heldH = true, row, f.width, f.height
}

// take fills the focused field with a completion.
func (f *Form) take(s string) {
	fl := f.fields[f.focus]
	fl.in.SetValue(s)
	fl.in.CursorEnd()
	fl.entered, fl.err, f.pinned = true, "", false
	fl.tookType(s)
}

// tookType remembers a bare type, such as "user:", that was put in whole.
func (f *Field) tookType(s string) {
	if strings.HasSuffix(s, ":") {
		f.taken = s
	}
}

// replaceTaken drops a type that was put in when a type of its own is typed or
// pasted after it: "organization:user:beth" names nothing. before is what the
// input held ahead of this change, and msg is what made it. It reports whether
// it dropped one.
func (f *Field) replaceTaken(before string, msg tea.Msg) (dropped bool) {
	v := f.in.Value()
	// Completed by key: a key that types nothing brought the rest of a candidate.
	if k, ok := msg.(tea.KeyPressMsg); ok && k.Text == "" && len(v) > len(before) && slices.Contains(f.suggest, v) {
		f.tookType(v)
		return false
	}
	// Only what is typed right behind the type counts. A change anywhere else
	// makes the value the user's own.
	rest, ok := strings.CutPrefix(v, f.taken)
	if f.taken == "" || !ok || !strings.HasPrefix(before, f.taken) || !strings.HasPrefix(v, before) {
		f.taken = ""
		return false
	}
	if typ, _, found := strings.Cut(rest, ":"); found && typ != "" && !strings.ContainsAny(typ, "# ") {
		f.taken = ""
		f.in.SetValue(rest)
		f.in.CursorEnd()
		return true
	}
	return false
}

// ghostAt reports whether cell col of the focused input is on the completion
// drawn after the value. The cell right after the value stays the caret's.
func (f *Form) ghostAt(col int) bool {
	if !f.HasGhost() {
		return false
	}
	in := f.fields[f.focus].in
	end := lipgloss.Width(string([]rune(in.Value())[f.fields[f.focus].scrolled():]))
	tail := string([]rune(in.CurrentSuggestion())[len([]rune(in.Value())):])
	// The input cuts the completion at its width.
	return col > end && col < end+lipgloss.Width(tail) && col <= in.Width()
}

// scrolled is the first rune of the value that the input shows. The input only
// tells where its caret is on screen, so it is worked back from there.
func (f *Field) scrolled() int {
	probe := f.in
	probe.SetVirtualCursor(false) // a copy that draws no caret starts no blink
	probe.Focus()
	c := probe.Cursor()
	if c == nil {
		return 0
	}
	val, pos := []rune(probe.Value()), probe.Position()
	at := pos
	for at > 0 && lipgloss.Width(string(val[at:pos])) < c.X {
		at--
	}
	return at
}

// letterAt is the caret position for a press on cell col of the input.
func (f *Field) letterAt(col int) int {
	val := []rune(f.in.Value())
	pos := f.scrolled()
	for x := 0; pos < len(val); pos++ {
		if x += lipgloss.Width(string(val[pos])); col < x {
			break
		}
	}
	return pos
}

// CaretToCell puts an area's caret on cell col of wrapped row line, with the
// area still showing the rows from top.
func CaretToCell(a *textarea.Model, top, line, col int) {
	at := func() [2]int { return [2]int{a.Line(), a.LineInfo().RowOffset} }
	a.MoveToBegin()
	// Down to the last row on screen first, so the way back up does not scroll.
	row := 0
	for row < top+a.Height()-1 {
		before := at()
		if a.CursorDown(); at() == before {
			break
		}
		row++
	}
	for ; row > line; row-- {
		a.CursorUp()
	}
	info := a.LineInfo()
	text := []rune(strings.Split(a.Value(), "\n")[a.Line()])
	pos, end := info.StartColumn, len(text)
	if info.RowOffset+1 < info.Height {
		end = info.StartColumn + info.Width - 1
	}
	for x := 0; pos < end; pos++ {
		if x += lipgloss.Width(string(text[pos])); col < x {
			break
		}
	}
	a.SetCursorColumn(pos)
}

// Wheel scrolls a form taller than its height by rows, without moving the
// focus. The next key brings the focused field back into view.
func (f *Form) Wheel(rows int) {
	if f.height <= 0 {
		return
	}
	last := f.FullHeight() - f.height
	if last > 0 && f.marked(f.height) {
		last++ // the line counting the fields above takes a row at the end
	}
	if last > 0 {
		f.start = min(max(f.start+rows, 0), last)
		f.pin(f.start)
	}
}

// rebase makes the values as they are now the ones Dirty compares with.
func (f *Form) rebase() {
	for _, fl := range f.fields {
		fl.base = fl.value()
	}
}

// MarkDirty keeps the form Dirty, for text the user typed that SetValues has put
// back. The next SetValues or Reset ends it.
func (f *Form) MarkDirty() { f.dirty = true }

// Dirty reports whether a value differs from what Init or SetValues gave, or
// MarkDirty was called.
func (f *Form) Dirty() bool {
	if f.dirty {
		return true
	}
	for _, fl := range f.fields {
		if fl.value() != fl.base {
			return true
		}
	}
	return false
}

// Completions lists the candidates the focused field offers for what it holds,
// as they are drawn.
func (f *Form) Completions() []string {
	if len(f.fields) == 0 {
		return nil
	}
	fl := f.fields[f.focus]
	if fl.kind != kindText || !fl.in.Focused() {
		return nil
	}
	m := fl.matches()
	if len(m) == 1 && !offersCompletion(m[0], fl.in.Value()) {
		return nil
	}
	for i, s := range m {
		m[i] = asDrawn(s)
	}
	return m
}

// matches is the candidates that start with the value, in any case.
func (f *Field) matches() []string {
	var out []string
	val := strings.ToLower(f.in.Value())
	for _, s := range f.suggest {
		if strings.HasPrefix(strings.ToLower(s), val) {
			out = append(out, s)
		}
	}
	return out
}
