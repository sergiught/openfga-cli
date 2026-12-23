package playground

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// atSize is a model on Tuple Queries in a w×h terminal.
func atSize(t *testing.T, w, h int) Model {
	t.Helper()
	m, _ := sizedModel(t, w, h).Update(key("6"))
	return m.(Model)
}

// inMode is a w×h model in one query mode with the fields holding vals.
func inMode(t *testing.T, w, h int, mode string, vals ...string) Model {
	t.Helper()
	m := atSize(t, w, h)
	m.setQueryMode(slices.Index(queryModes, mode))
	m.qform.SetValues(vals)
	return m
}

// rightColumn is what stands right of the gutter, under the mode strip.
func rightColumn(m Model) string {
	w, _ := m.contentSize()
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")[2:]
	for i, r := range rows {
		rows[i] = strings.TrimRight(ansi.Cut(r, queryLeftWidth(w)+queryGutter, w), " ")
	}
	return strings.Join(rows, "\n")
}

func withAnswer(m Model, msg queryResultMsg) Model {
	msg.mode = queryModes[m.qmode]
	msg.badge = msg.mode == "check"
	m.result, m.hasResult = msg, true
	return m
}

func TestQueryLayoutBySize(t *testing.T) {
	for _, c := range []struct {
		w, h int
		wide bool
	}{{110, 30, true}, {109, 30, false}, {160, 12, false}} {
		m := atSize(t, c.w, c.h)
		if got := m.wideQuery(); got != c.wide {
			t.Errorf("%dx%d: wideQuery = %v, want %v", c.w, c.h, got, c.wide)
		}
		if got := strings.Contains(ansi.Strip(m.queryBody()), "can what"); got != c.wide {
			t.Errorf("%dx%d: question drawn = %v, want %v", c.w, c.h, got, c.wide)
		}
	}
}

func TestQueryLeftWidth(t *testing.T) {
	for w, want := range map[int]int{80: 32, 100: 40, 200: 44} {
		if got := queryLeftWidth(w); got != want {
			t.Errorf("queryLeftWidth(%d) = %d, want %d", w, got, want)
		}
	}
}

func TestStackedCheckKeepsItsShape(t *testing.T) {
	m := inMode(t, 109, 30, "check", "user:anne", "admin", "repo:x")
	m = withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "admin", "repo:x"}, ok: true})
	body := ansi.Strip(m.queryBody())
	said := regexp.MustCompile(`ALLOWED +user:anne has admin on repo:x +0ms`)
	if !strings.Contains(body, "Result") || !said.MatchString(body) {
		t.Errorf("stacked check lost its label or its first row:\n%s", body)
	}
}

func TestQueryDrawingFollowsTheFields(t *testing.T) {
	m := inMode(t, 140, 34, "check", "user:anne", "", "")
	right := rightColumn(m)
	for _, want := range []string{"user:anne", "can what", "on what"} {
		if !strings.Contains(right, want) {
			t.Errorf("drawing lacks %q:\n%s", want, right)
		}
	}
	if got := m.questionSentence(); got != "" {
		t.Errorf("sentence of an unfinished question = %q, want none", ansi.Strip(got))
	}
	for _, half := range [][3]string{{"user:", "admin", "repo:x"}, {"user", "admin", "repo:x"}, {"user:anne", "admin", "repo:"}} {
		m.qform.SetValues(half[:])
		if got := m.questionSentence(); got != "" {
			t.Errorf("sentence of %q = %q, want none", half, ansi.Strip(got))
		}
	}
	if right := rightColumn(m); !strings.Contains(right, "repo:") || strings.Contains(right, "on what") {
		t.Errorf("a half typed object should show as typed:\n%s", right)
	}
}

func TestQuerySentenceAndAskedPart(t *testing.T) {
	for _, c := range []struct {
		mode     string
		vals     []string
		sentence string
		drawn    string
	}{
		{"check", []string{"user:anne", "admin", "repo:x"}, "Does user:anne have admin on repo:x?", "repo:x"},
		{"list-objects", []string{"user:anne", "admin", "repo"}, "On which repo does user:anne have admin?", "repo:?"},
		{"list-users", []string{"user", "admin", "repo:x"}, "Which user has admin on repo:x?", "user:?"},
		{"list-users", []string{"team#member", "admin", "repo:x"}, "Which team#member has admin on repo:x?", "team:?#member"},
		{"list-relations", []string{"user:anne", "repo:x"}, "Which relations does user:anne have on repo:x?", " ? "},
	} {
		right := rightColumn(inMode(t, 140, 34, c.mode, c.vals...))
		for _, want := range []string{c.sentence, c.drawn} {
			if !strings.Contains(right, want) {
				t.Errorf("%s %q lacks %q:\n%s", c.mode, c.vals, want, right)
			}
		}
	}
}

func TestWideQueryProgressAndError(t *testing.T) {
	m := inMode(t, 140, 34, "check", "user:anne", "admin", "repo:x")
	m.queryPendingGen = 1
	right := rightColumn(m)
	if !strings.Contains(right, "asking…") || strings.Contains(right, "Does user:anne") {
		t.Errorf("a sent query should say asking… alone:\n%s", right)
	}
	m.queryPendingGen = 0
	m = withAnswer(m, queryResultMsg{err: errors.New(strings.Repeat("the store said no ", 12) + "at the end")})
	right = rightColumn(m)
	for _, want := range []string{"error: the store said no", "at the end"} {
		if !strings.Contains(strings.Join(strings.Fields(right), " "), want) {
			t.Errorf("error lacks %q:\n%s", want, right)
		}
	}
	w, _ := m.contentSize()
	if got := lipgloss.Width(m.queryBody()); got > w {
		t.Errorf("body is %d wide, pane %d", got, w)
	}
}

func TestWideCheckAnswer(t *testing.T) {
	vals := [3]string{"user:anne", "admin", "repo:x"}
	m := inMode(t, 140, 34, "check", vals[:]...)
	for _, c := range []struct {
		msg   queryResultMsg
		wants []string
	}{
		{queryResultMsg{ms: 7}, []string{"DENIED", "7ms", "no path"}},
		{queryResultMsg{ok: true, path: &accessPath{tooBig: true}}, []string{"ALLOWED", "the path is too big to draw"}},
		{queryResultMsg{ok: true, path: &accessPath{failed: true}}, []string{"the path could not be read"}},
		{queryResultMsg{ok: true, path: &accessPath{}}, []string{"depends on context or contextual tuples"}},
	} {
		c.msg.vals = vals
		right := rightColumn(withAnswer(m, c.msg))
		words := strings.Join(strings.Fields(right), " ")
		for _, want := range c.wants {
			if !strings.Contains(words, want) {
				t.Errorf("answer lacks %q:\n%s", want, right)
			}
		}
		for _, not := range []string{"Result", " have admin", " has admin", "Does user:anne"} {
			if strings.Contains(right, not) {
				t.Errorf("answer should not say %q:\n%s", not, right)
			}
		}
	}
}

func TestWideListAnswer(t *testing.T) {
	m := inMode(t, 140, 34, "list-objects", "user:anne", "admin", "repo")
	msg := queryResultMsg{title: "user:anne can admin these repo objects:", vals: [3]string{"user:anne", "admin", "repo"}, ms: 4}
	right := rightColumn(withAnswer(m, msg))
	for _, want := range []string{"NO OBJECTS", "4ms", "user:anne doesn't have admin on any repo."} {
		if !strings.Contains(right, want) {
			t.Errorf("empty list lacks %q:\n%s", want, right)
		}
	}
	msg.lines = []string{"repo:one", "repo:two"}
	right = rightColumn(withAnswer(m, msg))
	for _, want := range []string{"2 OBJECTS", "repo:one", "repo:two"} {
		if !strings.Contains(right, want) {
			t.Errorf("list lacks %q:\n%s", want, right)
		}
	}
	if strings.Contains(right, msg.title) {
		t.Errorf("list repeats the question as a title:\n%s", right)
	}

	// Another mode's answer never shows here.
	other := withAnswer(m, msg)
	other.setQueryMode(0)
	if right := rightColumn(other); strings.Contains(right, "repo:one") {
		t.Errorf("another mode's answer shows:\n%s", right)
	}
}

// leftColumn is what stands left of the gutter, under the mode strip.
func leftColumn(m Model) []string {
	w, _ := m.contentSize()
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")[2:]
	for i, r := range rows {
		rows[i] = strings.TrimRight(ansi.Cut(r, 0, queryLeftWidth(w)), " ")
	}
	return rows
}

func TestWideRecent(t *testing.T) {
	m := inMode(t, 140, 34, "check")
	m.history = []histEntry{
		{mode: "check", vals: [3]string{"user:anne", "reader", "doc:new"}, ok: true},
		{mode: "list-objects", vals: [3]string{"user:anne", "reader", "doc"}, found: 12},
		{mode: "check", vals: [3]string{"user:bob", "owner", "doc:old"}},
	}
	left := leftColumn(m)
	at := slices.IndexFunc(left, func(r string) bool { return strings.HasPrefix(r, "Recent") })
	if at < 0 || len(left) < at+4 {
		t.Fatalf("no Recent rows:\n%s", strings.Join(left, "\n"))
	}
	want := []string{
		" " + icons.I().Check + " user:anne reader doc:new",
		"12 user:anne reader doc:?",
		" " + icons.I().Cross + " user:bob owner doc:old",
	}
	if got := left[at+1 : at+4]; !slices.Equal(got, want) {
		t.Errorf("Recent rows = %q, want %q", got, want)
	}

	// Only as many as fit.
	for range 40 {
		m.history = append(m.history, m.history[0])
	}
	_, h := m.contentSize()
	if left := leftColumn(m); len(left) != h-2 || !strings.Contains(left[len(left)-1], "user:") {
		t.Errorf("Recent should fill the column and no more: %d rows of %d:\n%s", len(left), h-2, strings.Join(left, "\n"))
	}
}

func TestWideRecentGivesWayToContextFields(t *testing.T) {
	m := inMode(t, 140, 19, "check")
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "reader", "doc:new"}}}
	m.qShowContext = true
	m.rebuildQueryForm()
	if left := strings.Join(leftColumn(m), "\n"); strings.Contains(left, "Recent") {
		t.Errorf("Recent should give way:\n%s", left)
	}
	// The form scrolls to the focused field.
	m.editing = true
	m.qform.FocusIndex(5)
	if left := strings.Join(leftColumn(m), "\n"); !strings.Contains(left, "Contextual Tuples") {
		t.Errorf("focused field is off the column:\n%s", left)
	}
}

func TestResizeKeepsTheQueryForm(t *testing.T) {
	var m tea.Model = atSize(t, 140, 34)
	for _, k := range []string{"i", "tab", "v", "i", "e", "w", "left"} {
		m, _ = m.Update(key(k))
	}
	before := m.(Model)
	vals, carets, focus := before.qform.Values(), before.qform.Carets(), before.qform.FocusedIndex()
	if vals[1] != "view" || focus != 1 || !before.editing {
		t.Fatalf("setup: values %q, focus %d, editing %v", vals, focus, before.editing)
	}
	for _, size := range [][2]int{{100, 34}, {140, 34}, {140, 12}, {140, 34}} {
		m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		mm := m.(Model)
		if got := mm.qform.Values(); !slices.Equal(got, vals) {
			t.Errorf("%v: values = %q, want %q", size, got, vals)
		}
		if got := mm.qform.Carets(); !slices.Equal(got, carets) {
			t.Errorf("%v: carets = %v, want %v", size, got, carets)
		}
		if got := mm.qform.FocusedIndex(); got != focus || !mm.editing {
			t.Errorf("%v: focus = %d, editing = %v", size, got, mm.editing)
		}
		if got := mm.queryFormWidth(); mm.qformWidth != got {
			t.Errorf("%v: form built %d wide, layout wants %d", size, mm.qformWidth, got)
		}
	}
}

func TestWideQueryLongObjectStaysInThePane(t *testing.T) {
	long := "repo:" + strings.Repeat("x", 195)
	m := inMode(t, 110, 30, "check", "user:anne", "admin", long)
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "admin", long}}}
	m = withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "admin", long}})
	w, _ := m.contentSize()
	for _, row := range strings.Split(m.queryBody(), "\n") {
		if got := lipgloss.Width(row); got > w {
			t.Errorf("row is %d wide, pane %d: %q", got, w, ansi.Strip(row))
		}
	}
}

func TestQueryBodyFitsEverySize(t *testing.T) {
	base := atSize(t, 140, 34)
	rows := make([]string, 1000)
	for i := range rows {
		rows[i] = "repo:" + itoa(i)
	}
	for tw := 76; tw <= 160; tw += 7 {
		for th := 10; th <= 40; th += 5 {
			sm, _ := base.Update(tea.WindowSizeMsg{Width: tw, Height: th})
			for _, mode := range queryModes {
				m := sm.(Model)
				m.setQueryMode(slices.Index(queryModes, mode))
				vals := [3]string{"user:anne", "admin", "repo:x"}
				m.qform.SetValues(vals[:queryFieldCount(mode)])
				cases := map[string]Model{
					"unanswered": m,
					"allowed":    withAnswer(m, queryResultMsg{vals: vals, ok: true, lines: []string{"repo:x"}}),
					"denied":     withAnswer(m, queryResultMsg{vals: vals}),
					"empty":      withAnswer(m, queryResultMsg{vals: vals}),
					"rows":       withAnswer(m, queryResultMsg{vals: vals, ok: true, lines: rows}),
					"error":      withAnswer(m, queryResultMsg{err: errors.New(strings.Repeat("no ", 300))}),
				}
				for name, c := range cases {
					body := c.queryBody()
					w, h := c.contentSize()
					if bw, bh := lipgloss.Width(body), lipgloss.Height(body); bw > w || bh > h {
						t.Errorf("%dx%d %s %s: body %dx%d, pane %dx%d", tw, th, mode, name, bw, bh, w, h)
					}
				}
			}
		}
	}
}

func TestClickOnModeNameInWideLayout(t *testing.T) {
	x := 0
	for i, name := range queryModes {
		m := atSize(t, 140, 34)
		m.setQueryMode((i + 1) % len(queryModes))
		bx, by := m.sh.MainBodyOrigin()
		nm, _ := m.Update(tea.MouseClickMsg{X: bx + x, Y: by, Button: tea.MouseLeft})
		if got := nm.(Model).qmode; got != i {
			t.Errorf("click on %s selected %s", name, queryModes[got])
		}
		x += len(name) + len(queryModeGap)
	}
}

// underLastField is the body's rows from the one under the last field's input,
// which starts with last.
func underLastField(t *testing.T, m Model, label, last string) []string {
	t.Helper()
	rows := leftColumn(m)
	if !m.wideQuery() {
		rows = strings.Split(ansi.Strip(m.queryBody()), "\n")
	}
	at := slices.IndexFunc(rows, func(r string) bool { return strings.TrimSpace(r) == label })
	if at < 0 || at+3 >= len(rows) || !strings.Contains(rows[at+1], last) {
		t.Fatalf("no %q field with %q in it:\n%s", label, last, strings.Join(rows, "\n"))
	}
	return rows[at+2:]
}

func TestOneRowUnderTheQueryFields(t *testing.T) {
	entry := histEntry{mode: "check", vals: [3]string{"user:anne", "reader", "doc:new"}}
	for _, c := range []struct {
		name  string
		w     int
		next  string // the label that follows the fields
		setup func(Model) Model
	}{
		{"wide", 140, "Recent", func(m Model) Model { return m }},
		{"stacked", 109, "Recent", func(m Model) Model { return m }},
		{"stacked answer", 109, "Result", func(m Model) Model {
			return withAnswer(m, queryResultMsg{ok: true, vals: entry.vals})
		}},
	} {
		// The form reserves a note row under its last field only with a model
		// to suggest from.
		for _, noted := range []bool{true, false} {
			m := inMode(t, c.w, 40, "check")
			if !noted {
				m.graph = fga.Graph{}
				m.rebuildQueryForm()
			}
			m.history = []histEntry{entry}
			m = c.setup(m)
			under := underLastField(t, m, contextToggle, "◉ off")
			if under[0] != "" || strings.TrimSpace(under[1]) != c.next {
				t.Errorf("%s, note row %v: want one blank row then %s, got %q", c.name, noted, c.next, under[:2])
			}
		}

		// With the context fields open the last one's error takes the row.
		var tm tea.Model = inMode(t, c.w, 40, "check")
		m := tm.(Model)
		m.qShowContext = true
		m.rebuildQueryForm()
		m.editing = true
		m.qform.FocusIndex(5)
		tm = m
		for _, k := range []string{"x", "up"} {
			tm, _ = tm.Update(key(k))
		}
		m = tm.(Model)
		m.history = []histEntry{entry}
		m = c.setup(m)
		under := underLastField(t, m, "Contextual Tuples", "x")
		if !strings.Contains(under[0], "✗") || strings.TrimSpace(under[1]) != c.next {
			t.Errorf("%s: want the error then %s, got %q", c.name, c.next, under[:2])
		}
	}
}

func TestQueryFieldsUseTheFreedRow(t *testing.T) {
	entry := histEntry{mode: "check", vals: [3]string{"user:anne", "reader", "doc:new"}}
	// at is a model whose pane has extra rows over the form's own.
	at := func(w, extra int) Model {
		m := inMode(t, w, 30, "check")
		m.qform.SetHeight(1 << 20)
		want := lipgloss.Height(m.qform.View()) + extra
		for th := 10; th <= 50; th++ {
			sm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: th})
			sized := sm.(Model)
			if _, h := sized.contentSize(); h == want {
				return sized
			}
		}
		t.Fatalf("no terminal height gives a pane of %d rows", want)
		return m
	}
	// The strip and its blank row, the form, the label and one question.
	for _, w := range []int{140, 109} {
		m := at(w, 4)
		m.history = []histEntry{entry}
		if body := ansi.Strip(m.queryBody()); !strings.Contains(body, "Recent") || !strings.Contains(body, "doc:new") {
			t.Errorf("%d wide: Recent should fit:\n%s", w, body)
		}
	}
	// Stacked: the strip and its blank row, the form, then Result.
	m := withAnswer(at(109, 2), queryResultMsg{ok: true, vals: entry.vals})
	m = at(109, 2+1+len(strings.Split(m.renderResult(), "\n")))
	m = withAnswer(m, queryResultMsg{ok: true, vals: entry.vals})
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")
	if rows[1] != "" || !slices.ContainsFunc(rows, func(r string) bool { return strings.TrimSpace(r) == "Result" }) {
		t.Errorf("the roomy layout should just fit:\n%s", strings.Join(rows, "\n"))
	}
}

func TestHistNotationShowsThePartAskedFor(t *testing.T) {
	for _, c := range []struct {
		mode string
		vals [3]string
		want string
	}{
		{"list-objects", [3]string{"user:diane", "reader", "repo"}, "user:diane reader repo:?"},
		{"list-users", [3]string{"user", "reader", "repo:x"}, "user:? reader repo:x"},
		{"list-users", [3]string{"team#member", "reader", "repo:x"}, "team:?#member reader repo:x"},
		{"list-objects", [3]string{"user:diane", "reader", ""}, "user:diane reader "},
	} {
		if got := histNotation(histEntry{mode: c.mode, vals: c.vals}); got != c.want {
			t.Errorf("histNotation(%s %q) = %q, want %q", c.mode, c.vals, got, c.want)
		}
	}
}

func TestRecentRowIsTheNotationInColour(t *testing.T) {
	for _, mode := range queryModes {
		h := histEntry{mode: mode, vals: [3]string{"user:anne", "reader", "doc:new"}}
		user, relation, object := "user:anne", "reader", "doc:new"
		switch mode {
		case "list-objects":
			h.vals[2], object = "doc", "doc:?"
		case "list-users":
			h.vals[0], user = "user", "user:?"
		case "list-relations":
			h.vals, relation = [3]string{"user:anne", "doc:new", ""}, "?"
		}
		row := histRow(h)
		if got, want := ansi.Strip(row), histNotation(h); got != want {
			t.Errorf("%s: row = %q, want %q", mode, got, want)
		}
		for _, part := range []string{
			viz.Fg(style.TupleUser, user), viz.Fg(style.TupleRelation, relation), viz.Fg(style.TupleObject, object),
		} {
			if !strings.Contains(row, part) {
				t.Errorf("%s: %q is not in its colour: %q", mode, ansi.Strip(part), row)
			}
		}
		for _, w := range []int{140, 109} {
			m := atSize(t, w, 40)
			m.history = []histEntry{h}
			if !strings.Contains(m.queryBody(), row) {
				t.Errorf("%s: %d wide: Recent does not draw the row", mode, w)
			}
		}
	}
}
