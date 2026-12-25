package playground

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/field"
)

func formModel(t *testing.T, kind formKind) Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.graph = suggestGraph()
	m.section = secTuples
	nm, _ := m.enterForm(kind)
	return nm.(Model)
}

// stackedFormModel is formModel in a window too narrow for side by side.
func stackedFormModel(t *testing.T, kind formKind) Model {
	t.Helper()
	nm, _ := formModel(t, kind).Update(tea.WindowSizeMsg{Width: 90, Height: 32})
	return nm.(Model)
}

func tabKey() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyTab} }

func TestFormsCompleteAndValidateOnLeave(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind formKind
		sec  section
	}{
		{"write tuple", formWriteTuple, secTuples},
		{"assertion", formWriteAssertion, secAssertions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := formModel(t, tc.kind)
			m.section = tc.sec

			// A half-typed type shows its ghost, and no error while focused.
			tm := typeSuggest(m, "te")
			mm := tm.(Model)
			if v := ansi.Strip(mm.form.View()); strings.Contains(v, "must be") {
				t.Fatalf("error shown while typing:\n%s", v)
			}
			// tab accepts the ghost and keeps focus.
			tm, _ = tm.Update(tabKey())
			mm = tm.(Model)
			if got := mm.form.Values()[0]; got != "team:" {
				t.Fatalf("User = %q, want team:", got)
			}
			if mm.form.FocusedIndex() != 0 {
				t.Fatalf("focus moved to %d after accepting", mm.form.FocusedIndex())
			}
			if v := ansi.Strip(mm.form.View()); strings.Contains(v, "must be") {
				t.Fatalf("error shown after accepting:\n%s", v)
			}
			// With no ghost, tab moves on and the invalid value is flagged.
			mm = tm.(Model)
			mm.form.SetValues(append([]string{"zz"}, mm.form.Values()[1:]...))
			mm.form.FocusIndex(0)
			tm, _ = mm.Update(tabKey())
			mm = tm.(Model)
			if mm.form.FocusedIndex() != 1 {
				t.Fatalf("tab with no ghost: focus = %d, want 1", mm.form.FocusedIndex())
			}
			if v := ansi.Strip(mm.form.View()); !strings.Contains(v, "type:id, e.g. ") {
				t.Fatalf("error missing after leaving the field:\n%s", v)
			}
		})
	}
}

func TestFormSubmitErrorClearsWhileTyping(t *testing.T) {
	m := formModel(t, formWriteTuple)
	m.form.SetValues([]string{"zz", "viewer", "document:1"})
	tm, _ := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	mm := tm.(Model)
	if v := ansi.Strip(mm.form.View()); !strings.Contains(v, "type:id, e.g. ") {
		t.Fatalf("submit did not flag the field:\n%s", v)
	}
	tm = typeSuggest(tm, "x")
	if v := ansi.Strip(tm.(Model).form.View()); strings.Contains(v, "type:id, e.g. ") {
		t.Fatalf("error still shown while typing:\n%s", v)
	}
}

func TestFormRelationSuggestsFromObjectType(t *testing.T) {
	m := formModel(t, formWriteTuple)
	m.form.SetValues([]string{"user:a", "", "repo:1"})
	tm, _ := m.Update(tabKey())
	tm = typeSuggest(tm, "re")
	if v := ansi.Strip(tm.(Model).form.View()); !strings.Contains(v, "reader") {
		t.Fatalf("relation ghost missing:\n%s", v)
	}
}

func TestFormObjectSuggestsFromRelation(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formTupleFilter} {
		m := formModel(t, kind)
		m.form.SetValues([]string{"user:a", "member", ""})
		tm, _ := m.Update(tabKey())
		tm, _ = tm.Update(tabKey()) // to Object
		v := ansi.Strip(tm.(Model).form.View())
		if !strings.Contains(v, "organization:") || !strings.Contains(v, "team:") || strings.Contains(v, "repo:") {
			t.Fatalf("form %v: object matches should be the types with member:\n%s", kind, v)
		}
	}
}

// tab moves to the next field, which the focus shows, so it says nothing.
func TestQueryTabAnnouncesNothing(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(1)
	tm := typeSuggest(m, "us") // no relation starts with "us"
	before := tm.(Model).status
	tm, _ = tm.Update(tabKey())
	if mm := tm.(Model); mm.toasts.Active() || mm.status != before {
		t.Fatalf("tab announced something: status=%q", mm.status)
	}
}

func TestFormFooterIsShared(t *testing.T) {
	const base = "tab/↑↓ move · enter next · ctrl+s save · esc cancel"
	for kind, want := range map[formKind]string{
		formCreateStore:    "enter create · esc cancel",
		formWriteTuple:     base,
		formTupleFilter:    "tab/↑↓ move · enter next · ctrl+s apply · esc cancel",
		formWriteAssertion: base,
		formAddProfile:     "tab/↑↓ move · enter next · ←→ auth method · ctrl+s save · esc cancel",
		formEditProfile:    "tab/↑↓ move · enter next · ←→ auth method · ctrl+s save · esc cancel",
	} {
		if got := formFooterHint(kind); got != want {
			t.Errorf("kind %v hint = %q, want %q", kind, got, want)
		}
	}
}

// The candidates of an empty field stand in its input, with a blank note row
// between them and the next label, in Write Tuple and Add Assertion alike.
func TestFormCandidatesStandInTheInput(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formWriteAssertion} {
		lines := strings.Split(ansi.Strip(stackedFormModel(t, kind).form.View()), "\n")
		at := -1
		for i, l := range lines {
			if strings.Contains(l, "organization:") && strings.Contains(l, "user:") {
				at = i
			}
		}
		if at < 1 || at+2 >= len(lines) {
			t.Fatalf("kind %v: no candidates line:\n%s", kind, strings.Join(lines, "\n"))
		}
		if strings.TrimSpace(lines[at-1]) != "User" || !strings.HasPrefix(strings.TrimPrefix(lines[at], "┃ "), "organization:") ||
			strings.TrimSpace(lines[at+1]) != "" || strings.TrimSpace(lines[at+2]) != "Relation" {
			t.Errorf("kind %v: want the candidates under User and a blank row above Relation:\n%s", kind, strings.Join(lines, "\n"))
		}
	}
}

// TestFormKeepsItsHeightAsFocusMoves pins that neither the height nor any
// label's row changes as focus moves, matches come and go, or the Object
// validation message appears.
func TestFormKeepsItsHeightAsFocusMoves(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formWriteAssertion} {
		m := stackedFormModel(t, kind)
		// Tall enough that the whole form is on screen, so a scrolling window
		// cannot pass for a label that moved.
		nm, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 60})
		m = nm.(Model)
		want := lipgloss.Height(m.form.View())
		rows := formLabelRows(m.form.View())
		for _, label := range []string{"User", "Relation", "Object"} {
			if _, ok := rows[label]; !ok {
				t.Fatalf("kind %v: no %s label:\n%s", kind, label, ansi.Strip(m.form.View()))
			}
		}
		step := func(msg tea.Msg, what string) {
			t.Helper()
			nm, _ := m.Update(msg)
			m = nm.(Model)
			if got := lipgloss.Height(m.form.View()); got != want {
				t.Fatalf("kind %v: form height %d after %s, want %d:\n%s", kind, got, what, want, ansi.Strip(m.form.View()))
			}
			for l, r := range formLabelRows(m.form.View()) {
				if rows[l] != r {
					t.Fatalf("kind %v: label %s moved to row %d from %d after %s:\n%s", kind, l, r, rows[l], what, ansi.Strip(m.form.View()))
				}
			}
		}
		for i := 0; i < 4; i++ {
			step(tea.KeyPressMsg{Code: tea.KeyDown}, "a focus move")
		}
		// Type a malformed object, then leave it: its message appears.
		m.form.FocusIndex(2)
		step(tea.KeyPressMsg{Code: 'x', Text: "x"}, "typing")
		step(tea.KeyPressMsg{Code: tea.KeyUp}, "leaving Object")
		if !strings.Contains(ansi.Strip(m.form.View()), "type:id, e.g. ") {
			t.Fatalf("kind %v: no Object message:\n%s", kind, ansi.Strip(m.form.View()))
		}
	}
}

func formLabelRows(view string) map[string]int {
	rows := map[string]int{}
	for i, l := range strings.Split(ansi.Strip(view), "\n") {
		switch s := strings.TrimSpace(l); s {
		case "User", "Relation", "Object":
			rows[s] = i
		}
	}
	return rows
}

var exampleInMessage = regexp.MustCompile(`e\.g\. (\S+)\s*$`)

// TestValidationExampleMatchesPlaceholder pins that a field's validation message
// quotes the same example its placeholder shows while there is nothing to
// suggest, with and without a model.
func TestValidationExampleMatchesPlaceholder(t *testing.T) {
	edged := suggestGraph()
	edged.Edges = []fga.DiagramEdge{{Kind: "direct", From: "team", To: "user", Via: "member"}}
	graphs := map[string]fga.Graph{"no model": {}, "model": suggestGraph(), "model with a direct edge": edged}
	for name, g := range graphs {
		forms := map[string]*field.Form{
			"write tuple": buildWriteTupleForm(60, g),
			"assertion":   buildWriteAssertionForm(60, g),
			"filter":      buildTupleFilterForm(60, tupleFilter{}, g),
		}
		for _, mode := range queryModes {
			forms["query "+mode] = buildQueryForm(mode, 60, false, g)
		}
		for fname, f := range forms {
			checked := 0
			// Each label's placeholder, read before anything is typed.
			holders := map[string]string{}
			for at := range f.Values() {
				f.FocusIndex(at)
				pristine := strings.Split(ansi.Strip(f.View()), "\n")
				for i := 0; i+1 < len(pristine); i++ {
					if _, ex, ok := strings.Cut(pristine[i+1], "e.g. "); ok {
						holders[strings.TrimSpace(pristine[i])] = strings.TrimSpace(ex)
					}
				}
			}
			for i := 0; i < len(f.Values()); i++ {
				f.FocusIndex(i)
				f.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
				f.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			}
			f.FocusIndex(len(f.Values()) - 1) // focusing a field hides its own message
			view := ansi.Strip(f.View())
			lines := strings.Split(view, "\n")
			for i, l := range lines {
				m := exampleInMessage.FindStringSubmatch(l)
				if m == nil || i < 2 {
					continue
				}
				checked++
				label := strings.TrimSpace(lines[i-2])
				if holders[label] != m[1] {
					t.Errorf("%s/%s: %s message example %q, placeholder %q:\n%s", name, fname, label, m[1], holders[label], view)
				}
			}
			if checked == 0 {
				t.Errorf("%s/%s: no validation message shown:\n%s", name, fname, view)
			}
		}
	}
}

// formsForWidth builds every playground form that validates, at width w.
func formsForWidth(w int, g fga.Graph) map[string]*field.Form {
	forms := map[string]*field.Form{
		"write tuple": buildWriteTupleForm(w, g),
		"assertion":   buildWriteAssertionForm(w, g),
		"filter":      buildTupleFilterForm(w, tupleFilter{}, g),
	}
	for _, mode := range queryModes {
		forms["query "+mode] = buildQueryForm(mode, w, false, g)
	}
	return forms
}

// At an 80-column terminal the dialog content is 34 cells wide, and a message
// is drawn with a 2-cell indent. Every validation message, with the default
// examples, must render whole there so what the user has to do is never cut.
func TestValidationMessagesFitAnEightyColumnDialog(t *testing.T) {
	m := sizedModel(t, 80, 24)
	w, _ := m.sh.DialogSize()
	if w != 34 {
		t.Fatalf("dialog content width = %d, want 34 at 80 columns", w)
	}
	for name, f := range formsForWidth(w, fga.Graph{}) {
		for i := 0; i < len(f.Values()); i++ {
			for _, v := range []string{"z", "a b", "z:*", "z#x:y", "z:", strings.Repeat("r", 51), "{"} {
				f.FocusIndex(i)
				f.Insert(i, v)
				f.FocusIndex((i + 1) % len(f.Values()))
				for _, l := range strings.Split(ansi.Strip(f.View()), "\n") {
					if strings.HasPrefix(l, "  ") && strings.Contains(l, "…") && !strings.Contains(l, "rrrr") {
						t.Errorf("%s: field %d value %q: message cut: %q", name, i, v, strings.TrimRight(l, " "))
					}
				}
				f.Reset()
			}
		}
	}
}

// With types but no plain direct edge the examples come from the model.
func TestExamplesUseARealTypeWithoutADirectEdge(t *testing.T) {
	u, r, o := modelExamples(suggestGraph()) // team is the first type with relations
	if o != "team:roadmap" || r != "member" || u != "user:anne" {
		t.Fatalf("examples = %q %q %q, want user:anne member team:roadmap", u, r, o)
	}
	g := fga.Graph{Types: []fga.TypeNode{{Name: "folder", Relations: []fga.Relation{{Name: "owner"}}}, {Name: "person"}}}
	u, r, o = modelExamples(g)
	if u != "person:anne" || r != "owner" || o != "folder:roadmap" {
		t.Fatalf("examples = %q %q %q, want person:anne owner folder:roadmap", u, r, o)
	}
}

// At 80x24 the check form in edit mode shows every field, including the
// context row, without falling back to the "enlarge the window" cue.
func TestQueryCheckFormFitsEightyByTwentyFour(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(modelLoadedMsg{modelID: "model-1", graph: githubSampleGraph(t)})
	m, _ = m.Update(key("6"))
	m, _ = m.Update(key("enter")) // edit mode
	if !m.(Model).editing {
		t.Fatal("the form is not in edit mode")
	}
	v := ansi.Strip(m.View().Content)
	for _, want := range []string{"User", "Relation", "Object", "Context"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %s row at 80x24:\n%s", want, v)
		}
	}
	if strings.Contains(v, "enlarge the window") {
		t.Errorf("the form is cut off at 80x24:\n%s", v)
	}
	// Each field is its label, its input and one note row: no stretched gaps.
	rows := map[string]int{}
	x, _ := m.(Model).sh.MainBodyOrigin()
	for i, l := range strings.Split(v, "\n") {
		field := strings.TrimLeft(ansi.Cut(l, x, ansi.StringWidth(l)), " ┃")
		for _, name := range []string{"User", "Relation", "Object", contextToggle} {
			if strings.HasPrefix(field, name) {
				rows[name] = i
			}
		}
	}
	if rows["Relation"]-rows["User"] != 3 || rows["Object"]-rows["Relation"] != 3 || rows[contextToggle]-rows["Object"] != 3 {
		t.Errorf("fields are not three rows apart (%v):\n%s", rows, v)
	}
}

func TestReopenedWriteTupleFormMatchesFreshForm(t *testing.T) {
	configtest.Isolate(t)
	for _, size := range [][2]int{{44, 13}, {60, 16}} {
		tm := newTestModel()
		tm, _ = tm.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		tm, _ = tm.Update(key("4"))
		tm, _ = tm.Update(key("a"))
		m := tm.(Model)
		if m.formKind != formWriteTuple {
			t.Fatalf("%v: no write form", size)
		}
		m.form.SetValues([]string{"user:anne", "viewer", "document:budget", "", ""})
		fresh := ansi.Strip(m.View().Content)
		tm, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		m = tm.(Model)
		tm, _ = m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: apiErr()})
		tm, _ = tm.Update(key("enter")) // close the error dialog
		got := ansi.Strip(tm.(Model).View().Content)
		gl, fl := strings.Split(got, "\n"), strings.Split(fresh, "\n")
		if len(gl) != len(fl) {
			t.Errorf("%v: reopened has %d rows, fresh %d", size, len(gl), len(fl))
			continue
		}
		if got != fresh {
			t.Errorf("%v: reopened form differs from fresh\n--- reopened ---\n%s\n--- fresh ---\n%s", size, got, fresh)
		}
	}
}

// Tuple Queries with Context on at 80x24: stepping through every field never
// shows the user:anne value without its User label.
func TestQueryContextFormAt80x24ShowsLabels(t *testing.T) {
	configtest.Isolate(t)
	tm := newTestModel()
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	tm, _ = tm.Update(modelLoadedMsg{modelID: "model-1", graph: githubSampleGraph(t)})
	tm, _ = tm.Update(key("6"))
	m := tm.(Model)
	m.qShowContext = true
	m.rebuildQueryForm()
	tm = m
	tm, _ = tm.Update(key("enter")) // edit mode
	m = tm.(Model)
	if !m.editing {
		t.Fatal("the form is not in edit mode")
	}
	vals := m.qform.Values()
	vals[0] = "user:anne"
	m.qform.SetValues(vals)
	tm = m
	n := len(m.qform.Values())
	for i := 0; i < n; i++ {
		v := ansi.Strip(tm.View().Content)
		if strings.Contains(v, "user:anne") && !strings.Contains(v, "User") {
			t.Fatalf("field %d: user:anne shown without its User label:\n%s", i, v)
		}
		tm, _ = tm.Update(key("tab"))
	}
}

// submitForm presses ctrl+s on the open takeover form.
func submitForm(m Model) Model {
	tm, _ := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	return tm.(Model)
}

func TestBadInputStaysInTheForm(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind formKind
		vals []string
		want string
	}{
		{"empty store name", formCreateStore, []string{""}, "store name required"},
		{"short store name", formCreateStore, []string{"ab"}, "3 to 64 characters"},
		{"long store name", formCreateStore, []string{strings.Repeat("x", 65)}, "3 to 64 characters"},
		{"empty profile name", formAddProfile, []string{"", "", "", "", "none"}, "profile name required"},
		{"filter without an object", formTupleFilter, []string{"user:anne", "", ""}, "needs an object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := formModel(t, tc.kind)
			m.form.SetValues(tc.vals)
			m = submitForm(m)
			if m.formKind != tc.kind {
				t.Fatalf("the form closed (kind %v)", m.formKind)
			}
			if m.formErr != "" {
				t.Fatalf("an error dialog opened: %q", m.formErr)
			}
			if m.toasts.Active() {
				t.Fatal("a toast was raised")
			}
			if v := ansi.Strip(m.form.View()); !strings.Contains(v, tc.want) {
				t.Fatalf("note row lacks %q:\n%s", tc.want, v)
			}
		})
	}
}

func TestNewTestFileEmptyNameStaysInThePrompt(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secTestResults
	m.wb.newPromptOpen, m.wb.newPromptDir = true, "tests"
	tm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = tm.(Model)
	if !m.wb.newPromptOpen || m.toasts.Active() {
		t.Fatalf("open %v, toast %v", m.wb.newPromptOpen, m.toasts.Active())
	}
	if _, body := m.dialogContent(); !strings.Contains(ansi.Strip(body), "filename required") {
		t.Fatalf("no inline message:\n%s", ansi.Strip(body))
	}
}

func TestNewTestFileShowsFinalPath(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secTestResults
	m.wb.newPromptOpen, m.wb.newPromptDir = true, "tests"
	m.wb.newPromptInput = "bad name/../x"
	_, body := m.dialogContent()
	if !strings.Contains(ansi.Strip(body), "tests/x.test.yaml") {
		t.Fatalf("final path missing:\n%s", ansi.Strip(body))
	}
}

func TestFilterTuplesOffersSuggestions(t *testing.T) {
	m := formModel(t, formTupleFilter)
	tm := typeSuggest(m, "te")
	v := ansi.Strip(tm.(Model).form.View())
	if !strings.Contains(v, "team:") {
		t.Fatalf("no type suggestion:\n%s", v)
	}
	tm, _ = tm.Update(tabKey())
	if got := tm.(Model).form.Values()[0]; got != "team:" {
		t.Fatalf("tab accepted %q, want team:", got)
	}
}

func TestFilterTuplesSentenceHasAGap(t *testing.T) {
	m := formModel(t, formTupleFilter)
	m.height = 24
	m.sh.SetSize(80, 24)
	m.fitForm()
	_, body := m.dialogContent()
	lines := strings.Split(ansi.Strip(body), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "User" {
			if i == 0 || strings.TrimSpace(lines[i-1]) != "" {
				t.Fatalf("the sentence touches the first label:\n%s", strings.Join(lines, "\n"))
			}
			return
		}
	}
	t.Fatalf("no User label:\n%s", strings.Join(lines, "\n"))
}

func TestTabbingPastAnEmptyRequiredFieldDoesNotNag(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind formKind
		vals []string
	}{
		{"store name", formCreateStore, []string{""}},
		{"profile name", formAddProfile, []string{"", "", "", "", "none"}},
		{"filter object", formTupleFilter, []string{"user:anne", "", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := formModel(t, tc.kind)
			m.form.SetValues(tc.vals)
			last := len(tc.vals) - 1
			if tc.kind == formTupleFilter {
				m.form.FocusIndex(last)
			}
			// One tab leaves the field; coming back to it would clear its error.
			tm, _ := m.Update(tabKey())
			if v := ansi.Strip(tm.(Model).form.View()); strings.Contains(v, "required") || strings.Contains(v, "needs an object") {
				t.Fatalf("an empty field was flagged on blur:\n%s", v)
			}
		})
	}
}
