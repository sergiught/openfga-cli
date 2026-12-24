package playground

import (
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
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
	m = withAnswer(m, queryResultMsg{
		vals: [3]string{"user:anne", "admin", "repo:x"},
		err:  errors.New(strings.Repeat("the store said no ", 12) + "at the end"),
	})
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
		{queryResultMsg{ms: 7}, []string{"DENIED 7ms", "Nothing gives"}},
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

	// Another mode's answer never shows here, however it got there.
	other := withAnswer(m, msg)
	other.result.mode = "list-users"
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
			for i, mode := range slices.Concat(queryModes, queryModes) {
				m := sm.(Model)
				m.setQueryMode(slices.Index(queryModes, mode))
				vals := [3]string{"user:anne", "admin", "repo:x"}
				if mode == "list-relations" {
					vals = [3]string{"user:anne", "repo:x"}
				}
				// The second round has Recent filled and the context fields open.
				if i >= len(queryModes) {
					m.history = slices.Repeat([]histEntry{{mode: mode, vals: vals}}, 5)
					m.qShowContext = true
					m.rebuildQueryForm()
				}
				m.qform.SetValues(vals[:queryFieldCount(mode)])
				if m.qShowContext {
					m.qform.SetValues(append(vals[:queryFieldCount(mode):queryFieldCount(mode)], "true", "", ""))
				}
				cases := map[string]Model{
					"unanswered": m,
					"allowed":    withAnswer(m, queryResultMsg{vals: vals, ok: true, lines: []string{"repo:x"}}),
					"no":         withAnswer(m, queryResultMsg{vals: vals}), // denied, or an empty list
					"granted": withAnswer(m, queryResultMsg{vals: vals, ok: true, path: &accessPath{
						nodes: []pathNode{{ref: "user:anne"}, {ref: "repo:x", rels: []string{"admin"}}},
					}}),
					"rows":  withAnswer(m, queryResultMsg{vals: vals, ok: true, lines: rows}),
					"error": withAnswer(m, queryResultMsg{vals: vals, err: errors.New(strings.Repeat("no ", 300))}),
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
	x := len(queryModeIndent)
	for i, name := range queryModes {
		m := atSize(t, 140, 34)
		m.setQueryMode((i + 1) % len(queryModes))
		bx, by := m.sh.MainBodyOrigin()
		nm, _ := m.Update(tea.MouseClickMsg{X: bx + x, Y: by, Button: tea.MouseLeft})
		if got := nm.(Model).qmode; got != i {
			t.Errorf("click on %s selected %s", name, queryModes[got])
		}
		x += len(" "+name+" ") + len(queryModeGap)
	}
}

// underLastField is the body's rows from the one under the last field's input,
// which starts with last; a switch has its value on the label's own row.
func underLastField(t *testing.T, m Model, label, last string) []string {
	t.Helper()
	rows := leftColumn(m)
	if !m.wideQuery() {
		rows = strings.Split(ansi.Strip(m.queryBody()), "\n")
	}
	if at := slices.IndexFunc(rows, func(r string) bool { return strings.TrimSpace(r) == label+"  "+last }); at >= 0 && at+2 < len(rows) {
		return rows[at+1:]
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
			under := underLastField(t, m, contextToggle, "‹ off ›")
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

// arrowRow is the row of the drawing that the arrow is on.
func arrowRow(m Model) string { return strings.Split(rightColumn(m), "\n")[2] }

var annes = [3]string{"user:anne", "admin", "repo:x"}

func TestArrowFollowsTheAnswer(t *testing.T) {
	check := inMode(t, 140, 34, "check", annes[:]...)
	list := inMode(t, 140, 34, "list-objects", "user:anne", "admin", "repo")
	listed := [3]string{"user:anne", "admin", "repo"}
	for _, c := range []struct {
		name      string
		m         Model
		line, tip string
	}{
		{"unanswered", check, "─", "▶"},
		{"allowed", withAnswer(check, queryResultMsg{vals: annes, ok: true}), "━", "▶"},
		{"denied", withAnswer(check, queryResultMsg{vals: annes}), "╌", "✗"},
		{"found", withAnswer(list, queryResultMsg{vals: listed, lines: []string{"repo:one"}}), "━", "▶"},
		{"found none", withAnswer(list, queryResultMsg{vals: listed}), "╌", "✗"},
		{"error", withAnswer(check, queryResultMsg{vals: annes, err: errors.New("no")}), "─", "▶"},
	} {
		if got := arrowRow(c.m); !strings.Contains(got, strings.Repeat(c.line, 3)+" ") || !strings.Contains(got, c.line+c.tip) {
			t.Errorf("%s: arrow = %q, want %s…%s", c.name, got, c.line, c.tip)
		}
	}
}

func TestWideListAnswerRows(t *testing.T) {
	for _, c := range []struct {
		mode string
		vals [3]string
		line string
		part color.Color
	}{
		{"list-objects", [3]string{"user:anne", "admin", "repo"}, "repo:one", style.TupleObject},
		{"list-users", [3]string{"user", "admin", "repo:x"}, "user:anne", style.TupleUser},
		{"list-relations", [3]string{"user:anne", "repo:x", ""}, "reader", style.TupleRelation},
	} {
		m := inMode(t, 140, 34, c.mode, c.vals[:queryFieldCount(c.mode)]...)
		m = withAnswer(m, queryResultMsg{vals: c.vals, lines: []string{c.line}, title: "a title", ms: 4})
		rows := strings.Split(rightColumn(m), "\n")
		at := slices.IndexFunc(rows, func(r string) bool { return strings.HasSuffix(r, "  4ms") })
		if at < 0 || len(rows) < at+3 || rows[at+1] != "" || !strings.HasSuffix(rows[at+2], " "+c.line) {
			t.Errorf("%s: want chip and time, a blank row, then the row:\n%s", c.mode, strings.Join(rows, "\n"))
		}
		if !strings.Contains(rows[max(at, 0)], "  4ms") || lipgloss.Width(rows[max(at, 0)]) > 30 {
			t.Errorf("%s: the time should follow the chip: %q", c.mode, rows[max(at, 0)])
		}
		if !strings.Contains(m.queryBody(), viz.Fg(c.part, c.line)) {
			t.Errorf("%s: row is not in its part's colour", c.mode)
		}
	}

	m := inMode(t, 140, 34, "list-objects", "user:anne", "admin", "repo")
	m = withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "admin", "repo"}, ms: 4})
	if right := rightColumn(m); !strings.Contains(right, "4ms\n\nuser:anne doesn't have") {
		t.Errorf("want a blank row before the empty sentence:\n%s", right)
	}
}

func TestWideCheckGrantedByTheTupleItself(t *testing.T) {
	const granted = "Granted by this exact tuple."
	one := nodes(at("user:anne"), at("repo:x", "admin"))
	borrowed := one
	borrowed.borrowed = true
	for _, c := range []struct {
		name  string
		path  accessPath
		exact bool
	}{
		{"direct", one, true},
		{"wildcard", borrowed, false},
		{"group", nodes(at("user:anne"), at("team:eng", "member"), at("repo:x", "admin")), false},
		{"another relation", nodes(at("user:anne"), at("repo:x", "owner", "admin")), false},
	} {
		m := inMode(t, 140, 34, "check", annes[:]...)
		m = withAnswer(m, queryResultMsg{vals: annes, ok: true, path: &c.path})
		right := rightColumn(m)
		if got := strings.Contains(right, granted); got != c.exact {
			t.Errorf("%s: says granted = %v, want %v:\n%s", c.name, got, c.exact, right)
		}
		// The path's rows name the user a second time under the drawing.
		if got := strings.Count(right, "user:anne") > 1; got == c.exact {
			t.Errorf("%s: path drawn = %v:\n%s", c.name, got, right)
		}
		// In one column there is no drawing to stand in for the path.
		sm, _ := m.Update(tea.WindowSizeMsg{Width: 109, Height: 34})
		if body := ansi.Strip(sm.(Model).queryBody()); strings.Contains(body, granted) {
			t.Errorf("%s: stacked says granted:\n%s", c.name, body)
		}
	}
}

func TestFindPathTellsAWildcardFromTheTupleItself(t *testing.T) {
	for tuple, want := range map[string]bool{"user:anne member team:eng": false, "user:* member team:eng": true} {
		g := &fakeGraph{
			model:  dslGraph(t, groupModel),
			tuples: map[string]bool{tuple: false},
			trees:  map[string]*fga.ResNode{"team:eng#member": {Users: []string{strings.Fields(tuple)[0]}}},
		}
		if got := find(g, "member", "team:eng"); len(got.nodes) != 2 || got.borrowed != want {
			t.Errorf("%s: path = %+v, want borrowed %v", tuple, got, want)
		}
	}
}

func TestWideDeniedSaysSo(t *testing.T) {
	m := inMode(t, 140, 34, "check", annes[:]...)
	m = withAnswer(m, queryResultMsg{vals: annes})
	said := func(m Model) string { return strings.Join(strings.Fields(rightColumn(m)), " ") }
	for _, c := range []struct {
		name  string
		setup func(*Model)
		want  string
	}{
		{"panel", func(*Model) {}, "Press w to see where it stops."},
		{"typing", func(m *Model) { m.editing = true }, "Press ctrl+w to see where it stops."},
		{"sidebar", func(m *Model) { m.focus = shell.FocusSidebar }, ""},
	} {
		mm := m
		c.setup(&mm)
		got := said(mm)
		if !strings.Contains(got, "Nothing gives user:anne admin on this object.") || strings.Contains(got, "no path") {
			t.Errorf("%s: denied = %q", c.name, got)
		}
		if c.want == "" && strings.Contains(got, "Press") || !strings.Contains(got, c.want) {
			t.Errorf("%s: denied = %q, want %q", c.name, got, c.want)
		}
	}
	for _, part := range []string{viz.Fg(style.TupleUser, "user:anne"), viz.Fg(style.TupleRelation, "admin")} {
		if !strings.Contains(m.queryBody(), part) {
			t.Errorf("%q is not in its colour", ansi.Strip(part))
		}
	}
}

// onScreen checks that the screen shows m's answer, or else no trace of one.
func onScreen(t *testing.T, step string, m Model, want bool) {
	t.Helper()
	right := rightColumn(m)
	got := strings.Contains(right, "ALLOWED") || strings.Contains(right, "error:")
	if got != want {
		t.Errorf("%s: answer shown = %v, want %v:\n%s", step, got, want, right)
	}
	ok := want && m.result.err == nil
	if got := strings.Contains(arrowRow(m), "━"); got != ok {
		t.Errorf("%s: arrow coloured = %v, want %v", step, got, ok)
	}
	if got := m.queryWhyReady(); got != ok {
		t.Errorf("%s: w ready = %v, want %v", step, got, ok)
	}
	acts, _ := m.footerActions()
	if got := slices.ContainsFunc(acts, func(a shell.Action) bool { return a.Label == "why" }); got != ok {
		t.Errorf("%s: w why hinted = %v, want %v: %v", step, got, ok, acts)
	}
}

func TestWideAnswerGoesWithItsQuestion(t *testing.T) {
	for name, msg := range map[string]queryResultMsg{
		"answer": {vals: annes, ok: true},
		"error":  {vals: annes, err: errors.New("the store said no")},
	} {
		m := withAnswer(inMode(t, 140, 34, "check", annes[:]...), msg)
		onScreen(t, name, m, true)

		m.qform.SetValues([]string{"user:anne", "reader", "repo:x"})
		onScreen(t, name+", another relation", m, false)
		nm, _ := m.Update(key("w"))
		if got := nm.(Model).status; got != "run a check first (w shows why)" {
			t.Errorf("%s: w says %q", name, got)
		}
		m.qform.SetValues([]string{" user:anne ", "admin", "repo:x"})
		onScreen(t, name+", typed back", m, true)

		m.qShowContext = true
		m.rebuildQueryForm()
		for _, c := range []struct {
			context, tuples string
			shown           bool
		}{
			{"", "", true},
			{`{"a":1}`, "", false},
			{`{"a":`, "", false},
			{"", "user:anne admin repo:x", false},
			{"", "", true},
		} {
			m.qform.SetValues(append(annes[:], "true", c.context, c.tuples))
			onScreen(t, name+", context "+c.context+c.tuples, m, c.shown)
		}
	}
}

// An answer to a question with context is shown only with that context.
func TestAnswerBroughtBackShowsWithItsFields(t *testing.T) {
	qc := queryCtx{
		context:    map[string]any{"a": float64(1)},
		contextual: []openfga.TupleKey{{User: "user:anne", Relation: "admin", Object: "repo:x"}},
	}
	m := inMode(t, 140, 34, "check")
	nm, _ := m.rerunHistory(histEntry{mode: "check", vals: annes, qctx: qc})
	m = nm.(Model)
	nm, _ = m.Update(queryResultMsg{gen: m.queryGen, mode: "check", badge: true, ok: true, vals: annes, qctx: qc})
	m = nm.(Model)
	onScreen(t, "picked in Recent", m, true)

	m.setQueryMode(1)
	m.setQueryMode(0)
	onScreen(t, "there and back", m, true)
}

func TestQueryErrorsStayWithTheirMode(t *testing.T) {
	m := inMode(t, 140, 34, "check", annes[:]...)
	nm, _ := m.Update(queryResultMsg{
		mode: "list-objects", vals: [3]string{"user:anne", "admin", "repo"}, err: errors.New("the store said no"),
	})
	m = nm.(Model)
	if right := rightColumn(m); m.status != "list objects failed" || strings.Contains(right, "error:") {
		t.Errorf("status %q, column:\n%s", m.status, right)
	}
	m.setQueryMode(1)
	m.qform.SetValues([]string{"user:anne", "admin", "repo"})
	if right := rightColumn(m); !strings.Contains(right, "error: the store said no") {
		t.Errorf("the error should wait in its own mode:\n%s", right)
	}
}

func TestQueryCommandErrorsCarryTheirQuestion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m := atSize(t, 140, 34)
	m.client, m.storeID, m.modelID = cl, "s", "m"
	qc := queryCtx{context: map[string]any{"a": "b"}}
	for _, mode := range queryModes {
		vals := [3]string{"a", "b", "c"}
		if mode == "list-relations" {
			vals[2] = "" // it has two fields
		}
		msg := m.queryCmd(mode, vals, []string{"r"}, qc, 3)().(queryResultMsg)
		if msg.err == nil || msg.mode != mode || msg.vals != vals || !reflect.DeepEqual(msg.qctx, qc) {
			t.Errorf("%s: error = %v, mode %q, vals %q, qctx %v", mode, msg.err, msg.mode, msg.vals, msg.qctx)
		}
	}
}

func TestLongListSaysHowManyItLeftOut(t *testing.T) {
	more := regexp.MustCompile(`⋯ (\d+) more`)
	lines := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "repo:r" + itoa(i)
		}
		return out
	}
	for _, c := range []struct{ w, h, n int }{{140, 24, 1000}, {100, 35, 41}, {100, 20, 41}, {109, 14, 41}} {
		m := inMode(t, c.w, c.h, "list-objects", "user:anne", "admin", "repo")
		m = withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "admin", "repo"}, lines: lines(c.n)})
		body := ansi.Strip(m.queryBody())
		got := more.FindStringSubmatch(body)
		if got == nil {
			t.Errorf("%dx%d: nothing says the list is cut:\n%s", c.w, c.h, body)
			continue
		}
		shown := strings.Count(body, "repo:r")
		if want := itoa(c.n - shown); got[1] != want {
			t.Errorf("%dx%d: ⋯ %s more, with %d of %d shown", c.w, c.h, got[1], shown, c.n)
		}
		if m.wideQuery() {
			rows := strings.Split(rightColumn(m), "\n")
			_, h := m.contentSize()
			if len(rows) != h-2 || !more.MatchString(rows[len(rows)-1]) {
				t.Errorf("%dx%d: want the count on the last row:\n%s", c.w, c.h, body)
			}
		}
	}

	// A list that just fits is shown whole.
	msg := queryResultMsg{mode: "list-objects", lines: lines(5)}
	if got := ansi.Strip(listAnswer(msg, 40, 7, false, false)); strings.Contains(got, "more") || !strings.Contains(got, "repo:r4") {
		t.Errorf("five rows in five:\n%s", got)
	}
	if got := ansi.Strip(listAnswer(msg, 40, 6, false, false)); !strings.Contains(got, "⋯ 2 more") {
		t.Errorf("five rows in four:\n%s", got)
	}

	defer icons.Apply(icons.Current())
	icons.Apply(icons.ModeOff)
	if got := ansi.Strip(listAnswer(msg, 40, 6, false, false)); !strings.Contains(got, "… 2 more") || strings.Contains(got, "⋯") {
		t.Errorf("with glyphs off:\n%s", got)
	}
}

func TestWideUsersetIsNotTheTupleItself(t *testing.T) {
	for _, c := range []struct {
		name, user, model string
		tree              *fga.ResNode
	}{
		{"computed", "document:1#editor", "type document\n  relations\n    define editor: [user]\n    define viewer: editor\n", computed("editor")},
		{"tupleset", "folder:a#viewer", groupModel, fromParent("viewer", "folder:a")},
	} {
		g := &fakeGraph{model: dslGraph(t, c.model), trees: map[string]*fga.ResNode{"document:1#viewer": c.tree}}
		p := findPath(g.client(), c.user, "viewer", "document:1", pathRequestCap)
		if !p.borrowed {
			t.Errorf("%s: path = %+v, want borrowed", c.name, p)
		}
		vals := [3]string{c.user, "viewer", "document:1"}
		m := withAnswer(inMode(t, 140, 34, "check", vals[:]...), queryResultMsg{vals: vals, ok: true, path: &p})
		right := rightColumn(m)
		// The path's rows name the user a second time under the drawing.
		if strings.Contains(right, "exact tuple") || strings.Count(right, c.user) < 2 {
			t.Errorf("%s: want the path drawn and no exact tuple:\n%s", c.name, right)
		}
	}
}

// explaining is a two-column model just after Assertions `w` on a, with other
// text in the query fields.
func explaining(t *testing.T, s *whyStub, a openfga.Assertion) (Model, tea.Cmd) {
	t.Helper()
	m := inMode(t, 140, 34, "check", "user:typed", "owner", "document:other")
	m.client = s.client(t)
	m, _ = send(t, m, assertionsLoadedMsg{modelID: "model-1", gen: m.assertGen, assertions: []openfga.Assertion{a}})
	m.section, m.focus = secAssertions, shell.FocusPanel
	return send(t, m, key("w"))
}

func explained() (*whyStub, openfga.Assertion) {
	s := &whyStub{trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, whyUser)}, allow: []string{whyQuestion}}
	return s, openfga.Assertion{
		TupleKey:    openfga.CheckRequestTupleKey{User: whyUser, Relation: "viewer", Object: "document:roadmap"},
		Expectation: true,
	}
}

func verdictOf(m Model) assertOneMsg {
	return assertOneMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, result: assertResult{ran: true, got: true, ms: 7}}
}

// draws checks that the right column is about want and not other.
func draws(t *testing.T, step string, m Model, want, other string) {
	t.Helper()
	if right := rightColumn(m); !strings.Contains(right, want) || strings.Contains(right, other) {
		t.Errorf("%s: want %q and not %q:\n%s", step, want, other, right)
	}
}

func TestWideAssertionShowsItsOwnQuestion(t *testing.T) {
	s, a := explained()
	m, _ := explaining(t, s, a)

	draws(t, "asked", m, whyUser, "user:typed")
	if words := strings.Join(strings.Fields(rightColumn(m)), " "); !strings.Contains(words, "Does "+whyUser) {
		t.Errorf("no sentence of the assertion:\n%s", words)
	}
	if strings.Contains(rightColumn(m), "ALLOWED") || strings.Contains(arrowRow(m), "━") {
		t.Errorf("answered before the check landed:\n%s", rightColumn(m))
	}

	m, _ = send(t, m, verdictOf(m))
	onScreen(t, "verdict", m, true)
	draws(t, "verdict", m, "7ms", "user:typed")
	if got := m.qform.Values()[:3]; !slices.Equal(got, []string{"user:typed", "owner", "document:other"}) {
		t.Errorf("fields = %q", got)
	}
}

func TestWideAssertionAsksWhyAgainAfterAFailure(t *testing.T) {
	s, a := explained()
	s.lost = whyRoot
	m, cmd := explaining(t, s, a)
	m, _ = send(t, m, verdictOf(m))
	reply, ok := resolutionOf(cmd)
	if !ok || reply.err == nil {
		t.Fatalf("want a failed resolution, got %+v", reply)
	}
	m, _ = send(t, m, reply)
	onScreen(t, "failed", m, true)

	s.lost = ""
	m, cmd = send(t, m, key("w"))
	reply, ok = resolutionOf(cmd)
	if !ok {
		t.Fatalf("w sent no resolution request: %q", m.status)
	}
	onScreen(t, "asking again", m, true)
	draws(t, "asking again", m, whyUser, "user:typed")
	m, _ = send(t, m, reply)
	if !m.showRes {
		t.Fatal("tree not open")
	}
	if m, _ = send(t, m, key("w")); m.section != secAssertions {
		t.Errorf("closing the tree went to section %v", m.section)
	}
}

func TestWideAssertionWithAConditionalTupleShowsItsVerdict(t *testing.T) {
	s, a := explained()
	a.ContextualTuples = []openfga.TupleKey{{
		User: whyUser, Relation: "viewer", Object: "document:roadmap",
		Condition: &openfga.RelationshipCondition{Name: "in_office"},
	}}
	m, _ := explaining(t, s, a)
	m, _ = send(t, m, verdictOf(m))
	onScreen(t, "verdict", m, true)
}

func TestWideFieldsDecideOnceTheAssertionIsLeft(t *testing.T) {
	s, a := explained()
	m, _ := explaining(t, s, a)
	m, _ = send(t, m, verdictOf(m))

	edit := m
	edit.enterQueryEdit()
	onScreen(t, "typing", edit, false)
	draws(t, "typing", edit, "user:typed", whyUser)

	nm, _ := m.rerunHistory(histEntry{mode: "check", vals: annes})
	draws(t, "another run", nm.(Model), "repo:x", "document:roadmap")
}

// A check the user sends while an assertion is explained takes over the result:
// the late verdict is for the assertion's row alone.
func TestALateVerdictLeavesTheUsersCheckAlone(t *testing.T) {
	typed := [3]string{"user:typed", "owner", "document:other"}
	sends := map[string]func(*testing.T, Model) Model{
		"from the fields": func(t *testing.T, m Model) Model {
			m, _ = send(t, m, key("ctrl+s"))
			return m
		},
		"from Recent": func(_ *testing.T, m Model) Model {
			tm, _ := m.rerunHistory(histEntry{mode: "check", vals: typed})
			return tm.(Model)
		},
	}
	for name, run := range sends {
		for _, verdictFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, verdict first %v", name, verdictFirst), func(t *testing.T) {
				s, a := explained()
				m, wcmd := explaining(t, s, a)
				m = run(t, m)
				if m.queryPendingGen == 0 {
					t.Fatalf("the check was not sent: %q", m.status)
				}
				verdict := tea.Msg(verdictOf(m))
				answer := tea.Msg(queryResultMsg{gen: m.queryGen, mode: "check", badge: true, vals: typed, ms: 3})
				msgs := []tea.Msg{answer, verdict}
				if verdictFirst {
					msgs = []tea.Msg{verdict, answer}
				}
				// What else w started: its tree, cancelled by now.
				for _, msg := range collectMsgs(wcmd) {
					if _, ok := msg.(assertOneMsg); !ok {
						msgs = append(msgs, msg)
					}
				}
				for _, msg := range msgs {
					m, _ = send(t, m, msg)
				}
				if m.result.vals != typed || m.result.ok || m.result.ms != 3 {
					t.Errorf("result = %q ok=%v ms=%d, want the fields' question, denied, 3ms", m.result.vals, m.result.ok, m.result.ms)
				}
				if len(m.assertResults) != 1 || !m.assertResults[0].got || m.assertResults[0].ms != 7 {
					t.Errorf("assertion rows = %+v", m.assertResults)
				}
				if m.loading || m.queryPendingGen != 0 {
					t.Errorf("left loading: %d pending, gen %d", m.pendingLoads, m.queryPendingGen)
				}
			})
		}
	}
}

// A field that has the keyboard decides the drawing, in either layout.
func TestTypingEndsTheExplaining(t *testing.T) {
	s, a := explained()
	m, _ := explaining(t, s, a)
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 34})
	m, _ = send(t, m, key("i"))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 34})
	if !m.editing || !m.wideQuery() {
		t.Fatalf("editing=%v wide=%v", m.editing, m.wideQuery())
	}
	draws(t, "widened while typing", m, "user:typed", whyUser)
}
