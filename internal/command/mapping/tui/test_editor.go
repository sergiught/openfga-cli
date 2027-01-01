package tui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// testRow is what an editor row stands for: a part of the test, or the
// expected tuple or filter at index i.
type testRow struct {
	kind string // "name", "event", "tuple", "filter", "coverage", or "" for a note
	i    int
}

// testEditor edits one of the user's own tests in place: a row per part, each
// edit committed as it is made and the test re-run against the mapping.
type testEditor struct {
	s   *Session
	at  Focus
	idx int
	hub *picker.Picker
	// items and refs are the rows the picker draws and what each stands for.
	items []picker.Item
	refs  []testRow
	res   TestResults
	shown pickerView
	next  *mapping.TestCase // the expectations a question is out about
	// evOff is how many lines of the event are scrolled past.
	evOff  int
	evPage int // the lines of the event shown, when not all are
}

func newTestEditor(s *Session, at Focus, i int) *testEditor {
	c := &testEditor{s: s, at: at, idx: i, hub: picker.New(nil)}
	c.sync()
	return c
}

// test is the test being edited, or nil when idx is out of range.
func (c *testEditor) test() *mapping.TestCase {
	if c.idx < 0 || c.idx >= len(c.s.Doc.Tests) {
		return nil
	}
	return &c.s.Doc.Tests[c.idx]
}

// sync rebuilds the rows and re-runs the tests, keeping the cursor.
func (c *testEditor) sync() {
	cursor := c.hub.Cursor()
	c.res = RunSavedTests(c.s.Ctx, c.s.Doc)
	c.items, c.refs = c.rows()
	c.hub = picker.New(c.items)
	c.hub.Columns = true
	c.hub.SetName("hub")
	c.hub.SetCursor(cursor)
}

func (c *testEditor) rows() ([]picker.Item, []testRow) {
	tc := c.test()
	if tc == nil {
		return nil, nil
	}
	var items []picker.Item
	var refs []testRow
	group := "" // the heading the rows added from here on stand under
	add := func(it picker.Item, ref testRow) {
		it.Group = group
		// Every value here can come from the user's own event payload.
		it.Title, it.Desc = style.SanitizeTerminal(it.Title), style.SanitizeTerminal(it.Desc)
		if ref.kind == "tuple" {
			it.Title = paintTuple(it.Title, tc.ExpectTuples[ref.i], nil)
		}
		items, refs = append(items, it), append(refs, ref)
	}
	add(picker.Item{Title: "Name", Desc: tc.Name}, testRow{kind: "name"})
	add(picker.Item{Title: "Event", Desc: eventLabel(tc.Input)}, testRow{kind: "event"})
	group = "EXPECTS"
	for i, t := range tc.ExpectTuples {
		add(picker.Item{Title: mapping.TupleText(t, nil)}, testRow{kind: "tuple", i: i})
	}
	for i, f := range tc.ExpectTupleFilters {
		add(picker.Item{Title: expectedFilterText(f)}, testRow{kind: "filter", i: i})
	}
	if len(tc.ExpectTuples) == 0 && len(tc.ExpectTupleFilters) == 0 {
		// Whether filters go unchecked is the row below's to say, and only when
		// the event produces some: said here, it reads as though it always does.
		add(picker.Item{Title: "Expects nothing", Desc: "the event must produce no tuples"}, testRow{})
	}
	group = "CHECKS" // how the test is run, not one more thing it expects
	if n := c.uncheckedFilters(); n > 0 {
		add(picker.Item{Title: "Filters: not checked — the event produces " + mapping.Plural(n, "filter")}, testRow{})
	}
	// mapper checks coverage against the filters the event produces, not the
	// ones the test expects.
	coverage := picker.Item{Title: "Filter coverage: off", Desc: "Off: a write that no filter matches is not reported."}
	if tc.AssertWritesCoveredByFilter {
		coverage = picker.Item{Title: "Filter coverage: on", Desc: "every write the event produces must fall under a filter it produces"}
	}
	add(coverage, testRow{kind: "coverage"})
	return items, refs
}

// uncheckedFilters counts the filters the test's event produces now when the
// test lists none. mapper compares filters only for a test that lists at least
// one, so a negative test passes on an event that deletes through a filter;
// the editor shows what goes unchecked instead of letting the verdict hide it.
func (c *testEditor) uncheckedFilters() int {
	tc := c.test()
	if tc == nil || len(tc.ExpectTupleFilters) > 0 {
		return 0
	}
	n := 0
	for _, op := range mapping.Evaluate(c.s.Ctx, c.s.Doc, tc.Input).Filters {
		n += len(op.Filters)
	}
	return n
}

// row is what the cursor's row stands for: a note when there is none.
func (c *testEditor) row() testRow {
	if i := c.hub.Cursor(); i < len(c.refs) {
		return c.refs[i]
	}
	return testRow{}
}

func (c *testEditor) Update(msg tea.Msg) (component, tea.Cmd) {
	switch msg := msg.(type) {
	case closedMsg:
		if p, ok := msg.result.(Picked); ok {
			c.setInput(p.Event)
		}
		if c.next != nil && msg.result == true {
			c.setExpectations(*c.next)
		}
		c.next = nil
		c.sync()
	case tea.KeyPressMsg:
		c.key(msg)
	}
	return c, nil
}

func (c *testEditor) key(k tea.KeyPressMsg) {
	tc := c.test()
	if tc == nil {
		if k.String() == "esc" {
			c.s.post(doneMsg{})
		}
		return
	}
	row := c.row()
	// While part of the event is out of view these page it, by what it shows,
	// so that no line is skipped; otherwise they page the rows.
	if c.evPage > 0 {
		switch k.String() {
		case "pgup":
			c.evOff = max(c.evOff-c.evPage, 0)
			return
		case "pgdown":
			c.evOff += c.evPage // the draw clamps it to what there is
			return
		}
	}
	if c.hub.Key(k.String()) {
		return
	}
	switch k.String() {
	case "esc":
		c.s.post(doneMsg{})
	case "enter", "space":
		switch row.kind {
		case "name":
			c.s.post(openMsg{c: newTestNameForm(c.s, c.at, c.idx)})
		case "event":
			c.s.post(openMsg{c: newEventPick(c.s, c.at, false)})
		case "tuple":
			c.s.post(openMsg{c: newExpectEdit(c.s, c.at, c.idx, row.i)})
		case "coverage":
			tc.AssertWritesCoveredByFilter = !tc.AssertWritesCoveredByFilter
			c.s.post(docChangedMsg{})
			c.sync()
		}
	case "a":
		c.s.post(openMsg{c: newExpectForm(c.s, c.at, c.idx)})
	case "d":
		switch row.kind {
		case "tuple":
			tc.ExpectTuples = slices.Delete(tc.ExpectTuples, row.i, row.i+1)
		case "filter":
			tc.ExpectTupleFilters = slices.Delete(tc.ExpectTupleFilters, row.i, row.i+1)
			// Removing the last filter loosens the test rather than failing it,
			// unlike removing any other row, so it is said.
			if len(tc.ExpectTupleFilters) == 0 {
				c.s.post(toastMsg{text: "filters are no longer checked for this test: they are checked only when a test lists at least one"})
			}
		default:
			return
		}
		c.s.post(docChangedMsg{})
		c.sync()
	case "r":
		next, err := mapping.NewTest(c.s.Ctx, c.s.Doc, tc.Name, tc.Input)
		if err != nil {
			// The expectations stay: they may be all that says what the event
			// should do, and a mapping halfway through an edit is no reason to
			// lose them.
			c.s.post(toastMsg{text: style.SanitizeTerminal("can't reset: " + err.Error()), err: true})
			return
		}
		c.askToReplace(next, "Reset this test?", "It will expect what the mapping produces now.", "reset")
	case "n":
		// A test expecting nothing is a negative test: this event must not
		// produce anything.
		c.askToReplace(mapping.TestCase{}, "Expect nothing?", "What this test expects is removed: its event must produce nothing.", "remove")
	}
}

// askToReplace is setExpectations, asked about first when it would drop
// expectations: undo does not bring them back.
func (c *testEditor) askToReplace(next mapping.TestCase, title, detail, verb string) {
	tc := c.test()
	if sameExpectations(*tc, next) || len(tc.ExpectTuples)+len(tc.ExpectTupleFilters) == 0 {
		c.setExpectations(next)
		return
	}
	c.next = &next
	c.s.post(openMsg{c: newConfirm(c.s, title, detail, verb)})
}

// setInput replaces the test's event and leaves its expectations alone: the
// verdict then says whether they still hold.
func (c *testEditor) setInput(event map[string]any) {
	c.evOff = 0
	tc := c.test()
	if tc == nil || reflect.DeepEqual(tc.Input, event) {
		return
	}
	tc.Input = event
	c.s.post(docChangedMsg{})
}

// setExpectations takes next's expectations, reporting a change only when
// they differ from the test's own.
func (c *testEditor) setExpectations(next mapping.TestCase) {
	tc := c.test()
	if tc == nil || sameExpectations(*tc, next) {
		return
	}
	tc.ExpectTuples, tc.ExpectTupleFilters = next.ExpectTuples, next.ExpectTupleFilters
	tc.AssertWritesCoveredByFilter = next.AssertWritesCoveredByFilter
	c.s.post(docChangedMsg{})
	c.sync()
}

// sameExpectations compares what two tests expect. A nil list and an empty
// one are the same expectation.
func sameExpectations(a, b mapping.TestCase) bool {
	return a.AssertWritesCoveredByFilter == b.AssertWritesCoveredByFilter &&
		slices.EqualFunc(a.ExpectTuples, b.ExpectTuples, func(x, y language.Tuple) bool { return x.Key() == y.Key() }) &&
		slices.Equal(a.ExpectTupleFilters, b.ExpectTupleFilters)
}

func (c *testEditor) shownPicker() (*picker.Picker, *pickerView) { return c.hub, &c.shown }

// View keeps the cursor's row on screen: a test can expect more tuples than
// the pane has lines, and the picker draws every row.
func (c *testEditor) View(width, height int) string {
	// The picker clamps a row's description, not its title; an expected tuple
	// is as long as the ids in it.
	event := c.eventLines()
	// The rows keep what they need, and the event, which says what they are
	// about, has the rest; a long list leaves it at least a third.
	// A short pane still shows a few lines of it.
	rows := max(height-max(min(len(event)+2, height/3), min(len(event)+2, eventFloor, height/2)), 1)
	out := lipgloss.NewStyle().MaxWidth(width).Render(c.shown.Draw(c.hub, width, rows))
	room := height - lipgloss.Height(out) - 2 // a blank line and the heading
	c.evPage = 0
	if len(event) == 0 || room < 1 {
		return out
	}
	c.evOff = min(c.evOff, max(len(event)-room, 0))
	head := "THE EVENT"
	if len(event) > room {
		c.evPage = room
		head += fmt.Sprintf(" · lines %d-%d of %d, pgup pgdn", c.evOff+1, c.evOff+room, len(event))
	}
	lines := []string{"", style.Faint.Render(ansi.Truncate(icons.ASCII(head), width, "…"))}
	for _, l := range event[c.evOff:min(c.evOff+room, len(event))] {
		// Coloured whole, so that a cut string still reads as one.
		lines = append(lines, ansi.Truncate(viz.JSON(l), width, "…"))
	}
	shown := strings.Join(lines, "\n")
	if c.evPage > 0 {
		shown = hit.Area(eventArea, lipgloss.NewStyle().Width(width).Render(shown))
	}
	return out + "\n" + shown
}

// eventArea is where the wheel scrolls the event and not the rows over it.
const eventArea = "event"

// eventFloor is the rows the event is owed under a long list: a blank line, the
// heading and four of its own.
const eventFloor = 6

// eventLines is the test's event as JSON, safe to draw.
func (c *testEditor) eventLines() []string {
	tc := c.test()
	if tc == nil {
		return nil
	}
	b, err := json.MarshalIndent(tc.Input, "", "  ")
	if err != nil {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	for i := range lines {
		lines[i] = style.SanitizeTerminal(lines[i])
	}
	return lines
}

// Keys offers ↵ and d only where they act: ↵ edits the name, the event and
// coverage, d removes an expected tuple or filter.
func (c *testEditor) Keys() []string {
	var keys []string
	switch c.row().kind {
	case "name", "event", "coverage":
		keys = append(keys, "↵ edit")
	case "tuple":
		keys = append(keys, "↵ edit", "d remove")
	case "filter":
		keys = append(keys, "d remove")
	}
	return append(keys, "a add tuple", "r reset", "n expect nothing", "esc back", "? help")
}

func (c *testEditor) heading() (string, string) {
	tc := c.test()
	if tc == nil {
		return "Test", ""
	}
	// Cut like a rule's name, so the verdict keeps its room.
	title := ansi.Truncate(style.SanitizeTerminal(tc.Name), 32, "…")
	return cmp.Or(title, "Test"), c.res.verdict(tc.Name)
}

func (c *testEditor) help() (string, string) {
	return "Test", "The rows under the event are the tuples it must produce, all of them and " +
		"nothing else. Its filters are checked the same way, but only when the test lists at " +
		"least one. a adds an expected tuple, ↵ edits one and d removes the row under the cursor. r resets the " +
		"expectations to what the mapping produces now; n expects nothing, which makes a " +
		"negative test: an event that must produce no tuples.\n\n" +
		"Filter coverage also fails the test when a write the event produces falls outside every " +
		"filter it produces, where no later patch can clean it up."
}

func (c *testEditor) focus() Focus { return c.at }

// testNameForm renames a test. It commits on enter, not as the user types: a
// name halfway through being typed can be another test's, and two tests of
// one name report as one.
type testNameForm struct {
	s    *Session
	at   Focus
	idx  int
	form *field.Form
}

func newTestNameForm(s *Session, at Focus, i int) *testNameForm {
	taken := map[string]bool{}
	// The user's own tests come first in what a save writes, so entry i is
	// this test.
	for j, tc := range mapping.SavedTests(s.Ctx, s.Doc) {
		if j != i {
			taken[tc.Name] = true
		}
	}
	validate := func(v string) error {
		v = strings.TrimSpace(v)
		switch {
		case v == "":
			return errors.New("a test needs a name")
		case taken[v]:
			return errors.New("another test already has this name")
		}
		return nil
	}
	c := &testNameForm{s: s, at: at, idx: i,
		form: field.NewForm(field.New("Test name", "deleted users map to nothing").WithValidate(validate))}
	c.form.SetName("f")
	c.form.Reset()
	if i >= 0 && i < len(s.Doc.Tests) {
		c.form.SetValues([]string{s.Doc.Tests[i].Name})
	}
	return c
}

func (c *testNameForm) Init() tea.Cmd { return c.form.Init() }

func (c *testNameForm) Update(msg tea.Msg) (component, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" {
		c.s.post(doneMsg{})
		return c, nil
	}
	cmd := c.form.Update(msg)
	if c.form.Completed() {
		name := strings.TrimSpace(c.form.Values()[0])
		if c.idx < len(c.s.Doc.Tests) && c.s.Doc.Tests[c.idx].Name != name {
			c.s.Doc.Tests[c.idx].Name = name
			c.s.post(docChangedMsg{})
		}
		c.s.post(doneMsg{})
		return c, nil
	}
	return c, cmd
}

func (c *testNameForm) shownForm() *field.Form { return c.form }

func (c *testNameForm) View(width, height int) string {
	c.form.SetWidth(width)
	return c.form.View()
}

func (c *testNameForm) Keys() []string { return []string{"↵ save", "esc cancel"} }

func (c *testNameForm) heading() (string, string) {
	return "Test name", "What `ofga mappings test` calls this test"
}

func (c *testNameForm) typing() bool { return true }

func (c *testNameForm) focus() Focus { return c.at }

// expectField indexes the expected-tuple form's fields, in the order Values
// returns them.
type expectField int

const (
	expectUser expectField = iota
	expectRelation
	expectObject
	expectAction
	expectCondition
	expectContext
)

// expectForm adds one expected tuple to a test, or changes one. It does so on submit, not as the
// user types: a tuple halfway through being typed is not one the test expects.
type expectForm struct {
	s    *Session
	at   Focus
	idx  int
	form *field.Form
	// edit is the expected tuple being changed, or -1 for a new one, and was
	// is what it held when the form opened.
	edit int
	was  language.Tuple
	// opened is what the form held when it opened: esc asks about what differs.
	opened []string
}

// newExpectEdit is the form holding expected tuple j of test i.
func newExpectEdit(s *Session, at Focus, i, j int) *expectForm {
	c := newExpectForm(s, at, i)
	if i < 0 || i >= len(s.Doc.Tests) || j < 0 || j >= len(s.Doc.Tests[i].ExpectTuples) {
		return c
	}
	t := s.Doc.Tests[i].ExpectTuples[j]
	c.edit, c.was = j, t
	c.form.SetValues([]string{t.User, t.Relation, t.Object,
		cmp.Or(string(t.Action), tupleActions[0]), t.Condition, expectedContext(t.Context)})
	c.opened = c.form.Values()
	c.syncVisibility()
	return c
}

// expectedContext is an expected tuple's context on the form's one line.
func expectedContext(m map[string]any) string {
	var entries []mapping.ContextEntry
	for _, k := range slices.Sorted(maps.Keys(m)) {
		entries = append(entries, mapping.ContextEntry{Key: k, Template: contextText(m[k])})
	}
	return joinContext(entries)
}

func newExpectForm(s *Session, at Focus, i int) *expectForm {
	user, relation, object := exampleTuple(s.Index)
	// The order, names and colours of every other form that asks for a tuple.
	parts := []*field.Field{
		field.NewExample("User", user).WithValidate(vLiteral(vUserRef)).WithSubmitCheck(vRequiredTuplePart(nil)),
		field.NewExample("Relation", relation).WithValidate(vLiteral(nil)).WithSubmitCheck(vRequiredTuplePart(nil)),
		field.NewExample("Object", object).WithValidate(vLiteral(vObjectRef)).WithSubmitCheck(vRequiredTuplePart(nil)),
	}
	for j, tint := range []color.Color{style.TupleUser, style.TupleRelation, style.TupleObject} {
		parts[j].SetTint(tint)
	}
	c := &expectForm{s: s, at: at, idx: i, edit: -1, form: field.NewForm(append(parts,
		field.NewSelect("Action", tupleActions, 0),
		field.NewExample("Condition", "non_expired_grant").WithValidate(vLiteral(vIdent)),
		field.NewExample(`Condition context (key=value, comma separated; quote "a, b")`, "grant_duration=10m").WithValidate(vExpectedContext),
	)...)}
	c.form.SetName("f")
	c.opened = c.form.Values()
	c.syncVisibility()
	return c
}

// exampleTuple is what the empty fields show: names from the model when it has
// a relation a plain type can be written to, as in the playground's forms.
func exampleTuple(ix *mapping.ModelIndex) (user, relation, object string) {
	safe := func(n string) bool { return style.SanitizeTerminal(n) == n }
	for _, typ := range ix.TypeNames() {
		for _, rel := range ix.RelationsFor(typ) {
			for _, u := range ix.UserTypesFor(typ, rel) {
				if !strings.ContainsAny(u, "#*") && safe(u) && safe(rel) && safe(typ) {
					return u + ":anne", rel, typ + ":roadmap"
				}
			}
		}
	}
	return "user:anne", "viewer", "document:roadmap"
}

func (c *expectForm) Init() tea.Cmd { return c.form.Init() }

func (c *expectForm) Update(msg tea.Msg) (component, tea.Cmd) {
	if m, ok := msg.(closedMsg); ok {
		// The discard question answered; only y drops what was typed.
		if m.result == true {
			c.s.post(doneMsg{})
		}
		return c, nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" {
		if c.typed() {
			title, detail := c.discardQuestion()
			c.s.post(openMsg{c: newConfirm(c.s, title, detail, "discard")})
		} else {
			c.s.post(doneMsg{})
		}
		return c, nil
	}
	cmd := c.form.Update(msg)
	return c, tea.Batch(cmd, c.formChanged())
}

// typed is whether the form holds something closing it would lose.
func (c *expectForm) typed() bool { return !slices.Equal(c.form.Values(), c.opened) }

// discardQuestion is what is asked before what was typed is dropped.
func (c *expectForm) discardQuestion() (title, detail string) {
	if c.edit < 0 {
		return "Discard this tuple?", "It has not been added to the test."
	}
	return "Discard the changes?", "The test keeps the tuple as it was."
}

// ready is whether ctrl+s has a tuple to add, or a change to keep: the three
// parts are there and something was typed.
func (c *expectForm) ready() bool {
	vals := c.form.Values()
	for _, f := range []expectField{expectUser, expectRelation, expectObject} {
		if strings.TrimSpace(vals[f]) == "" {
			return false
		}
	}
	return c.typed()
}

// onLast is whether the focus is on the last field shown, where ↵ submits.
func (c *expectForm) onLast() bool {
	last := int(expectContext)
	for last > 0 && !c.form.Visible(last) {
		last--
	}
	return c.form.FocusedIndex() >= last
}

func (c *expectForm) formChanged() tea.Cmd {
	c.syncVisibility()
	if c.form.Completed() {
		c.commit()
		c.s.post(doneMsg{})
	}
	return nil
}

// syncVisibility hides what cannot apply, as the rule's tuple form does: a
// delete carries no condition, and a context needs a condition.
func (c *expectForm) syncVisibility() {
	vals := c.form.Values()
	writes := strings.TrimSpace(vals[expectAction]) != "delete"
	c.form.SetVisible(int(expectCondition), writes)
	c.form.SetVisible(int(expectContext), writes && strings.TrimSpace(vals[expectCondition]) != "")
}

// commit writes the tuple. Its context holds the plain strings FGA stores,
// the way mapper renders a template's.
func (c *expectForm) commit() {
	if c.idx < 0 || c.idx >= len(c.s.Doc.Tests) {
		return
	}
	v := func(f expectField) string {
		if !c.form.Visible(int(f)) {
			return ""
		}
		// Source, so that a field nobody touched keeps what the file holds.
		return strings.TrimSpace(c.form.Source(int(f)))
	}
	t := language.Tuple{
		Object:    v(expectObject),
		Relation:  v(expectRelation),
		User:      v(expectUser),
		Action:    language.TupleAction(keepDefault(v(expectAction), string(c.was.Action), tupleActions[0])),
		Condition: v(expectCondition),
	}
	entries, _ := splitContext(v(expectContext)) // the field's check read it
	for _, e := range entries {
		if t.Context == nil {
			t.Context = map[string]any{}
		}
		old, had := c.was.Context[e.Key]
		t.Context[e.Key] = contextValue(old, had, e.Template)
	}
	if len(t.Context) == 0 && len(c.was.Context) == 0 {
		t.Context = c.was.Context // {} and no context are the same line
	}
	tc := &c.s.Doc.Tests[c.idx]
	if c.edit < 0 || c.edit >= len(tc.ExpectTuples) {
		tc.ExpectTuples = append(tc.ExpectTuples, t)
		c.s.post(docChangedMsg{})
		return
	}
	if reflect.DeepEqual(t, c.was) {
		return
	}
	tc.ExpectTuples[c.edit] = t
	j, was := c.edit, c.was
	d := &deletion{kind: expectedTuple, test: c.idx, index: j, edited: true, put: func() { tc.ExpectTuples[j] = was }}
	c.s.post(deletedMsg{d})
	c.s.post(toastMsg{text: d.deletedToast()})
}

// contextText is a context value as the line shows it: null under its YAML
// name.
func contextText(v any) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprint(v)
}

// contextValue is text as the value of a context key that held was, if had. The line
// holds only text, so a value that still reads as it did is kept whole, and an
// edited number or flag stays one while the text still reads as one.
func contextValue(was any, had bool, text string) any {
	if had && text == contextText(was) {
		return was
	}
	if was == nil {
		return text
	}
	kind := reflect.TypeOf(was)
	var (
		v   any
		err error
	)
	switch {
	case kind.Kind() == reflect.Bool:
		v, err = strconv.ParseBool(text)
	case reflect.ValueOf(was).CanInt():
		v, err = strconv.ParseInt(text, 10, 64)
	case reflect.ValueOf(was).CanUint():
		v, err = strconv.ParseUint(text, 10, 64)
	case reflect.ValueOf(was).CanFloat():
		v, err = strconv.ParseFloat(text, 64)
	default:
		return text
	}
	if err != nil {
		return text
	}
	return reflect.ValueOf(v).Convert(kind).Interface()
}

func (c *expectForm) shownForm() *field.Form { return c.form }

func (c *expectForm) View(width, height int) string {
	c.form.SetWidth(width)
	c.form.SetHeight(height)
	return c.form.View()
}

func (c *expectForm) Keys() []string {
	verb := "add"
	if c.edit >= 0 {
		verb = "save"
	}
	switch {
	case c.onLast():
		return []string{"↵ " + verb, "esc cancel"}
	case c.ready():
		return []string{"↵ next", "ctrl+s " + verb, "esc cancel"}
	}
	return []string{"↵ next", "esc cancel"}
}

func (c *expectForm) heading() (string, string) {
	return "Expected tuple", "A tuple the event must produce, written out as FGA stores it"
}

func (c *expectForm) typing() bool { return true }

func (c *expectForm) focus() Focus { return c.at }
