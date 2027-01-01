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
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// atSize is a model on Tuple Queries in a w×h terminal.
func atSize(t *testing.T, w, h int) Model {
	t.Helper()
	m, _ := sizedModel(t, w, h).Update(key("6"))
	m, _ = m.Update(key("esc")) // at rest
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

// rightColumn is what stands under the fields: the answer and what follows.
func rightColumn(m Model) string {
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")
	at := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(strings.TrimSpace(r), contextToggle) })
	return strings.Join(rows[at+1:], "\n")
}

func withAnswer(m Model, msg queryResultMsg) Model {
	msg.mode = queryModes[m.qmode]
	msg.badge = msg.mode == "check"
	m.setResult(msg)
	m.hasResult = true
	return m
}

func TestQueryLayoutBySize(t *testing.T) {
	for _, c := range []struct {
		w, h int
		wide bool
	}{{150, 42, true}, {100, 30, true}, {89, 30, false}, {80, 24, false}, {60, 16, false}, {40, 10, false}, {160, 12, false}} {
		for _, mode := range queryModes {
			m := inMode(t, c.w, c.h, mode)
			if got := m.wideQuery(); got != c.wide {
				t.Errorf("%dx%d %s: sentence = %v, want %v", c.w, c.h, mode, got, c.wide)
			}
		}
	}
}

func TestStackedCheckKeepsItsShape(t *testing.T) {
	m := inMode(t, 89, 30, "check", "user:anne", "admin", "repo:x")
	m = withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "admin", "repo:x"}, ok: true})
	body := ansi.Strip(m.queryBody())
	if !regexp.MustCompile(`ALLOWED +0ms`).MatchString(body) {
		t.Errorf("stacked check lost its verdict row:\n%s", body)
	}
}

func TestWideQueryProgressAndError(t *testing.T) {
	m := inMode(t, 140, 34, "check", "user:anne", "admin", "repo:x")
	m.queryPendingGen = 1
	right := rightColumn(m)
	if !strings.Contains(right, "asking…") {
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
		{queryResultMsg{ms: 7}, []string{"DENIED 7ms", "No tuple mentions repo:x. Check the spelling."}},
		{queryResultMsg{ok: true, path: &accessPath{tooBig: true}}, []string{"ALLOWED", "Not found within 40 checks"}},
		{queryResultMsg{ok: true, path: &accessPath{failed: true}}, []string{"Could not read the way in. ctrl+s tries again."}},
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
		for _, not := range []string{"Result", "Can user:anne"} {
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

// leftColumn is the rows under the mode strip.
func leftColumn(m Model) []string {
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")[2:]
	for i, r := range rows {
		rows[i] = strings.TrimRight(r, " ")
	}
	return rows
}

func TestWideRecentGivesWayToContextFields(t *testing.T) {
	m := inMode(t, 140, 16, "check")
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
	racetest.SkipSweep(t)
	t.Parallel()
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
	for i, name := range queryModes {
		m := atSize(t, 140, 34)
		m.setQueryMode((i + 1) % len(queryModes))
		if got := clickID(t, m, "do:mode:"+strconv.Itoa(i)).qmode; got != i {
			t.Errorf("click on %s selected %s", name, queryModes[got])
		}
	}
}

// underLastField is the body's rows from the one under the last field's input,
// which starts with last; a switch has its value on the label's own row.
func underLastField(t *testing.T, m Model, label, last string) []string {
	t.Helper()
	rows := leftColumn(m)
	if !m.wideQuery() {
		rows = strings.Split(ansi.Strip(m.queryBody()), "\n")
		// One column has Run's row and the blank under it before the rest.
		if at := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "Run ctrl+s") }); at >= 0 && at+1 < len(rows) && rows[at+1] == "" {
			rows = slices.Delete(rows, at, at+2)
		}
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
	recentFollows := func(rows []string) bool {
		return slices.ContainsFunc(rows, func(r string) bool { return strings.TrimSpace(r) == "Recent" })
	}
	for _, c := range []struct {
		name  string
		w     int
		next  string // what follows the fields: the answer, or Run without one
		setup func(Model) Model
	}{
		{"stacked", 89, "Run", func(m Model) Model { return m }},
		{"stacked answer", 89, "ALLOWED", func(m Model) Model {
			m.qform.SetValues(entry.vals[:])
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
			if under[0] != "" || !strings.Contains(under[1], c.next) || !recentFollows(under[2:]) {
				t.Errorf("%s, note row %v: want one blank row, %s, then Recent, got %q", c.name, noted, c.next, under)
			}
		}

		// With the context fields open the last one's error takes the row. An
		// unreadable tuple matches no answer, so none can stand under it.
		if c.name == "stacked answer" {
			continue
		}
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
		if !strings.Contains(under[0], "✗") || !strings.Contains(under[1], c.next) || !recentFollows(under[2:]) {
			t.Errorf("%s: want the error, %s, then Recent, got %q", c.name, c.next, under)
		}
	}
}

func TestQueryFieldsUseTheFreedRow(t *testing.T) {
	entry := histEntry{mode: "check", vals: [3]string{"user:anne", "reader", "doc:new"}}
	// at is a model whose pane has extra rows over the form's own.
	at := func(w, extra int) Model {
		m := inMode(t, w, 30, "check")
		m.qform.SetHeight(1 << 20)
		// The form with the blank row under it, its own or the pane's.
		want := lipgloss.Height(m.qform.View()) + m.queryFormGap() + extra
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
	// The strip and its blank row, the form, Run and its blank row, the label
	// and one question.
	for _, w := range []int{140, 89} {
		m := at(w, 6)
		m.history = []histEntry{entry}
		if body := ansi.Strip(m.queryBody()); !strings.Contains(body, "Recent") || !strings.Contains(body, "doc:new") {
			t.Errorf("%d wide: Recent should fit:\n%s", w, body)
		}
	}
	// Stacked: the strip and its blank row, the form, then the answer.
	m := withAnswer(at(89, 2), queryResultMsg{ok: true, vals: entry.vals})
	m = at(89, 2+1+len(strings.Split(shownAnswer(m), "\n")))
	m.qform.SetValues(entry.vals[:])
	m = withAnswer(m, queryResultMsg{ok: true, vals: entry.vals})
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")
	if rows[1] != "" || !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(r, "ALLOWED") }) {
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
		{"list-users", [3]string{"user", "reader", "repo:x"}, "who is reader of repo:x"},
		{"list-users", [3]string{"team#member", "reader", "repo:x"}, "which team#member is reader of repo:x"},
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
			h.vals[0], user = "user", "who"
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
		m := atSize(t, 140, 40)
		m.history = []histEntry{h}
		drawn := m.answerView(100, 10, false)
		for _, part := range []string{
			viz.Fg(style.TupleUser, user), viz.Fg(style.TupleRelation, relation), viz.Fg(style.TupleObject, object),
		} {
			if !strings.Contains(drawn, part) {
				t.Errorf("%s: Recent does not draw %q in its colour", mode, ansi.Strip(part))
			}
		}
	}
}

var annes = [3]string{"user:anne", "admin", "repo:x"}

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
		if !strings.Contains(right, "│ user:anne │") {
			t.Errorf("%s: path not drawn:\n%s", c.name, right)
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
		key   string // what the status row offers to see why
	}{
		{"panel", func(*Model) {}, "w why"},
		{"typing", func(m *Model) { m.editing = true }, "ctrl+w why"},
		{"sidebar", func(m *Model) { m.focus = shell.FocusSidebar }, "w why"},
	} {
		mm := m
		c.setup(&mm)
		if got := said(mm); !strings.Contains(got, "No tuple mentions repo:x. Check the spelling.") {
			t.Errorf("%s: denied = %q", c.name, got)
		}
		if keys := offered(mm); !slices.Contains(keys, c.key) {
			t.Errorf("%s: footer %q, want %q", c.name, keys, c.key)
		}
	}
	quiet := strings.TrimSuffix(viz.Fg(style.Muted, "No tuple mentions repo:x. Check the spelling."), "\x1b[m")
	if !strings.Contains(m.queryBody(), quiet) {
		t.Errorf("the refusal is not one quiet sentence:\n%q", m.queryBody())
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
		if got := nm.(Model).status; got != "Run a check first (w shows why)." {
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
	for _, c := range []struct{ w, h, n int }{{140, 24, 1000}, {100, 35, 401}, {100, 20, 401}, {109, 14, 401}} {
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
			rows := strings.Split(body, "\n")
			_, h := m.contentSize()
			if len(rows) != h || !more.MatchString(rows[len(rows)-1]) {
				t.Errorf("%dx%d: want the count on the last row:\n%s", c.w, c.h, body)
			}
		}
	}

	// A list that just fits is shown whole.
	msg := queryResultMsg{mode: "list-objects", lines: lines(5)}
	if got := ansi.Strip(listAnswer(msg, 15, 7, false)); strings.Contains(got, "more") || !strings.Contains(got, "repo:r4") {
		t.Errorf("five rows in five:\n%s", got)
	}
	if got := ansi.Strip(listAnswer(msg, 15, 6, false)); !strings.Contains(got, "⋯ 2 more") {
		t.Errorf("five rows in four:\n%s", got)
	}

	defer icons.Apply(icons.Current())
	icons.Apply(icons.ModeOff)
	if got := ansi.Strip(listAnswer(msg, 15, 6, false)); !strings.Contains(got, "… 2 more") || strings.Contains(got, "⋯") {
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
		if strings.Contains(right, "exact tuple") || !strings.Contains(right, c.user) {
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

// draws checks that what is under the fields is about want and not other.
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
	if words := strings.Join(strings.Fields(rightColumn(m)), " "); !strings.Contains(words, "Can "+whyUser+" be viewer of document:roadmap?") {
		t.Errorf("no sentence of the assertion:\n%s", words)
	}
	if strings.Contains(rightColumn(m), "ALLOWED") {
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
	if body := ansi.Strip(edit.queryBody()); !strings.Contains(body, "user:typed") || strings.Contains(body, whyUser) {
		t.Errorf("typing: the fields should decide:\n%s", body)
	}

	nm, _ := m.rerunHistory(histEntry{mode: "check", vals: annes})
	if body := ansi.Strip(nm.(Model).queryBody()); !strings.Contains(body, "repo:x") || strings.Contains(body, "document:roadmap") {
		t.Errorf("another run: the assertion should be gone:\n%s", body)
	}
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
	if body := ansi.Strip(m.queryBody()); !strings.Contains(body, "user:typed") || strings.Contains(body, whyUser) {
		t.Errorf("widened while typing: the fields should decide:\n%s", body)
	}
}

func TestSentenceReadsInOrderUnderTheModes(t *testing.T) {
	said := map[string]string{
		"check":          `Can +user:anne +be +admin +of +repo:x +Run`,
		"list-objects":   `Which +repo +can +user:anne +admin +Run`,
		"list-users":     `Which +user +can be +admin +of +repo:x +Run`,
		"list-relations": `What can +user:anne +be of +repo:x +Run`,
	}
	vals := map[string][]string{
		"check":          {"user:anne", "admin", "repo:x"},
		"list-objects":   {"user:anne", "admin", "repo"},
		"list-users":     {"user", "admin", "repo:x"},
		"list-relations": {"user:anne", "repo:x"},
	}
	base := atSize(t, 150, 42)
	for _, size := range [][2]int{{150, 42}, {100, 30}} {
		sm, _ := base.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, mode := range queryModes {
			m := sm.(Model)
			m.setQueryMode(slices.Index(queryModes, mode))
			m.qform.SetValues(vals[mode])
			rows := strings.Split(ansi.Strip(m.queryBody()), "\n")
			if !regexp.MustCompile(said[mode]).MatchString(strings.ReplaceAll(rows[3], "┃", " ")) {
				t.Errorf("%v %s: sentence = %q", size, mode, rows[3])
			}
			// Each heading stands over its own field.
			labels, _ := queryLabels(mode, m.graph)
			at, order := 0, []int{0, 1, 2}[:queryFieldCount(mode)]
			if mode == "list-objects" {
				order = []int{2, 0, 1} // "Which <type> can <user> <relation>"
			}
			for _, i := range order {
				next := strings.Index(rows[2][at:], labels[i])
				if next < 0 {
					t.Fatalf("%v %s: headings = %q", size, mode, rows[2])
				}
				at += next
				m.View()
				r, ok := m.sh.Regions().Find("field:query:" + itoa(i))
				bx, _ := m.sh.MainBodyOrigin()
				if col := bx + lipgloss.Width(rows[2][:at]); !ok || col < r.X || col+len(labels[i]) > r.X+r.W {
					t.Errorf("%v %s: %q at %d is not over its field %+v", size, mode, labels[i], col, r)
				}
			}
		}
	}
}

func TestSentenceGivesTheObjectTheMost(t *testing.T) {
	for _, w := range []int{90, 100, 150, 220} {
		m := atSize(t, w, 42)
		cw, _ := m.sh.MainSize()
		got := m.sentenceWidths(cw)
		if len(got) != 3 || got[2] <= got[0] || got[0] <= got[1] {
			t.Errorf("%d: widths = %v", w, got)
		}
	}
}

func TestLongValueKeepsItsCursorInTheField(t *testing.T) {
	long := "repo:" + strings.Repeat("x", 80) + "end"
	m := inMode(t, 100, 30, "check", "user:anne", "admin", long)
	m.enterQueryEdit()
	m.qform.FocusIndex(2)
	rows := strings.Split(ansi.Strip(m.queryBody()), "\n")
	w, _ := m.contentSize()
	if !strings.Contains(rows[3], "end") || !strings.Contains(rows[3], "user:anne") || lipgloss.Width(rows[3]) > w {
		t.Errorf("sentence = %q", rows[3])
	}
}

func TestQueryFocusedFieldShowsAtEverySize(t *testing.T) {
	base := atSize(t, 150, 42)
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}, {40, 10}} {
		sm, _ := base.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, mode := range queryModes {
			m := sm.(Model)
			m.setQueryMode(slices.Index(queryModes, mode))
			m.enterQueryEdit()
			labels, _ := queryLabels(mode, m.graph)
			for i := range queryFieldCount(mode) {
				m.qform.FocusIndex(i)
				body := ansi.Strip(m.queryBody())
				w, h := m.contentSize()
				if lipgloss.Width(body) > w || lipgloss.Height(body) > h {
					t.Errorf("%v %s: body %dx%d, pane %dx%d", size, mode, lipgloss.Width(body), lipgloss.Height(body), w, h)
				}
				m.View()
				if _, ok := m.sh.Regions().Find("field:query:" + itoa(i)); !ok {
					t.Errorf("%v %s: %s is off the screen:\n%s", size, mode, labels[i], seen(m))
				}
			}
		}
	}
}

func TestPressingACompletionUnderTheSentenceFillsTheField(t *testing.T) {
	m := inMode(t, 150, 42, "check")
	m.graph = *dslGraph(t, groupModel)
	m.setQueryMode(0)
	m.enterQueryEdit()
	m.qform.FocusIndex(1)
	m, _ = send(t, m, key("v"))
	m.View()
	if _, ok := m.sh.Regions().Find("fill:query:0"); !ok {
		t.Fatalf("nothing to press under the sentence:\n%s", seen(m))
	}
	if got := clickID(t, m, "fill:query:0").qform.Values()[1]; got != "viewer" {
		t.Errorf("relation = %q, want viewer", got)
	}
}

func TestEmptySentenceFieldListsItsCompletionsUnderIt(t *testing.T) {
	base := atSize(t, 150, 42)
	base.graph = *dslGraph(t, groupModel)
	for _, size := range [][2]int{{150, 42}, {100, 30}, {90, 30}} {
		sm, _ := base.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, field := range []int{1, 2} {
			m := sm.(Model)
			m.setQueryMode(0)
			m.qform.SetValues([]string{"user:anne"})
			m.enterQueryEdit()
			m.qform.FocusIndex(field)
			m.refreshQuerySuggestions()
			want := m.qform.Completions()
			if len(want) == 0 {
				t.Fatalf("field %d has no completions", field)
			}
			// Headings, the sentence, then the row under it.
			rows := strings.Split(ansi.Strip(m.queryBody()), "\n")
			if all := strings.Join(want, "  "); strings.TrimSpace(rows[4]) != all {
				t.Errorf("%v field %d: row under the sentence = %q, want %q", size, field, rows[4], all)
			}
			for _, c := range want {
				if regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(c) + `(\s|…|$)`).MatchString(rows[3]) {
					t.Errorf("%v field %d: %q is inside the sentence too: %q", size, field, c, rows[3])
				}
			}
			m.View()
			last := len(want) - 1
			if got := clickID(t, m, "fill:query:"+itoa(last)).qform.Values()[field]; got != want[last] {
				t.Errorf("%v field %d = %q, want %q", size, field, got, want[last])
			}
		}
	}
}

func TestSentenceAsksForABareType(t *testing.T) {
	for _, c := range []struct {
		mode string
		vals []string
		want string
	}{
		{"list-objects", []string{"user:anne", "admin", "repo"}, `Which +repo +can +user:anne +admin +Run`},
		{"list-users", []string{"team#member", "admin", "repo:x"}, `Which +team#member +can be +admin +of +repo:x +Run`},
	} {
		m := inMode(t, 140, 34, c.mode, c.vals...)
		if body := ansi.Strip(m.queryBody()); !regexp.MustCompile(c.want).MatchString(strings.ReplaceAll(body, "┃", " ")) {
			t.Errorf("%s %q:\n%s", c.mode, c.vals, body)
		}
	}
}
