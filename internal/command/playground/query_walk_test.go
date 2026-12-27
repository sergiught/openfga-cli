package playground

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const walkFooter = "↑↓←→ choose | ↵ why this one | y copy | esc back"

var objectsAsked = []string{"user:anne", "viewer", "document"}

// walkList is a list answer at rest under the form.
func walkList(t *testing.T, w, h int, mode string, vals []string, lines ...string) Model {
	t.Helper()
	m := inMode(t, w, h, mode, vals...)
	return withAnswer(m, queryResultMsg{vals: [3]string(vals), lines: lines})
}

// chosen is the listed name that carries the row mark, "" for none.
func chosen(m Model, names ...string) string {
	body := ansi.Strip(hit.Strip(m.queryBody()))
	var on []string
	for _, n := range names {
		for _, row := range strings.Split(body+"\n", "\n") {
			_, after, ok := strings.Cut(row, icons.Bar()+" "+n)
			if ok && (after == "" || after[0] == ' ') {
				on = append(on, n)
			}
		}
	}
	return strings.Join(on, ",")
}

func mainWidth(m Model) int {
	w, _ := m.sh.MainSize()
	return w
}

func keys(t *testing.T, m Model, ks ...string) Model {
	t.Helper()
	for _, k := range ks {
		m.View() // a key acts on what is drawn
		m = press(t, m, k)
	}
	return m
}

func TestWalkArrowsChooseAcrossColumns(t *testing.T) {
	var names []string
	for i := range 9 {
		names = append(names, "document:d"+strconv.Itoa(i))
	}
	m := walkList(t, 100, 30, "list-objects", objectsAsked, names...)
	require.Empty(t, chosen(m, names...))

	m = keys(t, m, "down")
	require.Equal(t, names[0], chosen(m, names...), "down from the form enters the list")
	_, cols := nameRows(m.result, mainWidth(m))
	require.Greater(t, cols, 1)
	assert.Equal(t, names[1], chosen(keys(t, m, "right"), names...))
	assert.Equal(t, names[0], chosen(keys(t, m, "right", "left", "left"), names...))
	assert.Equal(t, names[cols], chosen(keys(t, m, "down"), names...))
	assert.Equal(t, names[0], chosen(keys(t, m, "down", "up"), names...))
	assert.Equal(t, names[8], chosen(keys(t, m, "end", "down"), names...), "the last row holds")

	m = keys(t, m, "right", "up")
	assert.Empty(t, chosen(m, names...), "up from the first row leaves the list")
	assert.True(t, m.editing, "and returns to the form")
}

func TestWalkDownFromTheLastFieldEntersTheList(t *testing.T) {
	m := walkList(t, 100, 30, "list-objects", objectsAsked, "document:a", "document:b")
	m = keys(t, m, "i")
	m.qform.FocusIndex(1) // the relation, which the sentence ends with
	m = keys(t, m, "down")
	m = keys(t, m, "down") // past the Context switch
	assert.Equal(t, "document:a", chosen(m, "document:a", "document:b"))
	assert.False(t, m.editing)
}

func TestWalkMarksOnlyTheChosenRow(t *testing.T) {
	m := walkList(t, 100, 30, "list-objects", objectsAsked, "document:a", "document:b")
	row := func(m Model, name string) string {
		for _, l := range strings.Split(hit.Strip(m.queryBody()), "\n") {
			if strings.Contains(ansi.Strip(l), name) {
				return l
			}
		}
		t.Fatalf("no %s:\n%s", name, m.queryBody())
		return ""
	}
	require.NotContains(t, row(m, "document:a"), "48;", "no fill before a name is chosen")
	m = keys(t, m, "down")
	assert.Contains(t, row(m, "document:a"), "48;", "the chosen name is filled")
	assert.Contains(t, seen(m), "• document:b", "the others stay as they are")
}

func TestWalkScrollFollowsTheChoice(t *testing.T) {
	var names []string
	for i := range 60 {
		names = append(names, "document:d"+strconv.Itoa(i))
	}
	m := walkList(t, 80, 24, "list-objects", objectsAsked, names...)
	m = keys(t, m, "down", "end")
	assert.Equal(t, names[59], chosen(m, names...))
	m = keys(t, m, "home")
	assert.Equal(t, names[0], chosen(m, names...))
	rows, _ := nameRows(m.result, mainWidth(m))
	for range len(rows) - 1 {
		m = keys(t, m, "down")
		require.NotEmpty(t, chosen(m, names...), "the choice left the screen")
	}
	for range len(rows) - 1 {
		m = keys(t, m, "up")
		require.NotEmpty(t, chosen(m, names...), "the choice left the screen")
	}
}

func TestWalkFooter(t *testing.T) {
	m := inMode(t, 100, 30, "list-objects", objectsAsked...)
	for _, hint := range []string{"choose", "why this one"} {
		assert.NotContains(t, footer(m), hint, "nothing of it before a list is shown")
	}
	assert.NotContains(t, footer(keys(t, m, "down")), "why this one")

	m = walkList(t, 100, 30, "list-objects", objectsAsked, "document:a")
	assert.Contains(t, footer(m), "↓ choose")
	m = keys(t, m, "down")
	assert.Equal(t, walkFooter, footer(m))
	assert.Contains(t, seen(m), "why this one")
}

func TestWalkCopiesTheChosenName(t *testing.T) {
	m := walkList(t, 100, 30, "list-objects", objectsAsked, "document:a", "document:b")
	text, what := keys(t, m, "down", "right").copyText()
	assert.Equal(t, "document:b", text)
	assert.Equal(t, "document:b", what)
}

func TestWalkEscLeavesTheList(t *testing.T) {
	m := walkList(t, 100, 30, "list-objects", objectsAsked, "document:a", "document:b")
	m = keys(t, m, "down", "esc")
	assert.Empty(t, chosen(m, "document:a", "document:b"))
	assert.Equal(t, secQuery, m.section)
}

func TestWalkClickChoosesAndASecondClickAsks(t *testing.T) {
	m := walkList(t, 100, 30, "list-objects", objectsAsked, "document:a", "document:b")
	m = clickOn(t, m, "document:b")
	require.Equal(t, "document:b", chosen(m, "document:a", "document:b"))
	require.False(t, sent(m))
	m = clickOn(t, m, "document:b")
	assert.True(t, sent(m))
	assert.Equal(t, []string{"user:anne", "viewer", "document:b"}, m.qform.Values()[:3])
}

// walkServer answers every check with yes and every expand with one user, and
// records what was asked.
func walkServer(t *testing.T) (*openfga.Client, func() []string) {
	t.Helper()
	var (
		mu    sync.Mutex
		asked []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]+" "+string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var out any = map[string]any{"allowed": true}
		if strings.HasSuffix(r.URL.Path, "/expand") {
			out = map[string]any{"tree": map[string]any{"root": map[string]any{
				"name": "document:b#viewer",
				"leaf": map[string]any{"users": map[string]any{"users": []string{"user:anne"}}},
			}}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)
	return cl, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

func TestWalkEnterOpensWhyAndEscTwiceComesBack(t *testing.T) {
	const ulid = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	cl, asked := walkServer(t)
	names := []string{"document:a", "document:b"}
	m := inMode(t, 100, 30, "list-objects", objectsAsked...)
	m.client, m.storeID, m.modelID = cl, ulid, ulid
	m.qShowContext = true
	m.qCtxJSON, m.qCtxTuples = `{"ip":"10.0.0.1"}`, "user:anne member team:core"
	m.rebuildQueryForm()
	all := m.qform.Values()
	copy(all, objectsAsked)
	all[4], all[5] = m.qCtxJSON, m.qCtxTuples
	m.qform.SetValues(all)
	m.qform.Blur()
	m.editing = false
	qc, err := m.formContext(m.qform.Values(), 3)
	require.NoError(t, err)
	m = withAnswer(m, queryResultMsg{vals: [3]string(objectsAsked), lines: names, qctx: qc})
	m = keys(t, m, "down", "right")

	tm := pumpUntil(t, m, "why is open", func(m Model) bool { return m.showRes }, key("enter"))
	m = tm.(Model)
	require.NotEmpty(t, asked())
	first := asked()[0]
	assert.True(t, strings.HasPrefix(first, "check "), first)
	for _, want := range []string{`"object":"document:b"`, `"user":"user:anne"`, `"relation":"viewer"`, `"ip":"10.0.0.1"`, "team:core"} {
		assert.Contains(t, first, want)
	}
	assert.Equal(t, "check", queryModes[m.qmode])
	before := len(asked())

	m = keys(t, m, "esc")
	require.False(t, m.showRes, "esc closes Why")
	assert.Contains(t, footer(m), "esc back")
	m, cmd := pressCmd(m, "esc")
	assert.Nil(t, cmd, "the list is not asked for again")
	assert.Equal(t, "list-objects", queryModes[m.qmode])
	assert.Equal(t, "document:b", chosen(m, names...))
	assert.Equal(t, walkFooter, footer(m))
	assert.Equal(t, objectsAsked, m.qform.Values()[:3])
	assert.Equal(t, `{"ip":"10.0.0.1"}`, m.qform.Values()[4])
	assert.Len(t, asked(), before)
}

func TestWalkAsksTheCheckForEachKindOfList(t *testing.T) {
	for _, c := range []struct {
		mode  string
		vals  []string
		name  string
		check []string
	}{
		{"list-users", []string{"team", "viewer", "document:a"}, "team:core#member", []string{"team:core#member", "viewer", "document:a"}},
		{"list-users", []string{"user", "viewer", "document:a"}, "user:*", []string{"user:*", "viewer", "document:a"}},
		{"list-objects", objectsAsked, "document:a", []string{"user:anne", "viewer", "document:a"}},
		{"list-relations", []string{"user:anne", "document:a"}, "editor", []string{"user:anne", "editor", "document:a"}},
	} {
		t.Run(c.mode+" "+c.name, func(t *testing.T) {
			var vals [3]string
			copy(vals[:], c.vals)
			m := inMode(t, 100, 30, c.mode, c.vals...)
			m = withAnswer(m, queryResultMsg{vals: vals, lines: []string{c.name}})
			m = keys(t, m, "down", "enter")
			require.True(t, sent(m))
			assert.Equal(t, "check", queryModes[m.qmode])
			assert.Equal(t, c.check, m.qform.Values()[:3])
		})
	}
}

func TestWalkChoiceIsForgotten(t *testing.T) {
	names := []string{"document:a", "document:b"}
	walking := func(t *testing.T) Model {
		t.Helper()
		m := keys(t, walkList(t, 100, 30, "list-objects", objectsAsked, names...), "down", "right")
		require.Equal(t, "document:b", chosen(m, names...))
		return m
	}
	t.Run("a new answer", func(t *testing.T) {
		m := walking(t)
		m.queryPendingGen = m.queryGen
		tm, _ := m.Update(queryResultMsg{mode: "list-objects", vals: [3]string(objectsAsked), lines: names, gen: m.queryGen, storeID: m.storeID, modelID: m.modelID})
		assert.Empty(t, chosen(tm.(Model), names...))
	})
	t.Run("a mode change", func(t *testing.T) {
		m := walking(t)
		m.setQueryMode(2) // list-users
		m.setQueryMode(1) // and back to list-objects
		require.True(t, m.listShown())
		assert.Empty(t, chosen(m, names...))
	})
	t.Run("a mode change after why", func(t *testing.T) {
		m := keys(t, walking(t), "enter")
		m.setQueryMode(2)
		m = keys(t, m, "esc")
		assert.Equal(t, "list-users", queryModes[m.qmode], "there is no walk to return to")
	})
	t.Run("an edited field", func(t *testing.T) {
		m := keys(t, walking(t), "i")
		m.qform.FocusIndex(1)
		m = keys(t, m, "x", "backspace", "esc")
		assert.Empty(t, chosen(m, names...))
	})
	t.Run("an edited field after why", func(t *testing.T) {
		m := keys(t, walking(t), "enter")
		m = keys(t, m, "i", "x", "esc", "esc")
		assert.Equal(t, "check", queryModes[m.qmode], "there is no walk to return to")
	})
}

func TestWalkWayBackOutlastsTheEmptyContextSwitch(t *testing.T) {
	const ulid = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	cl, _ := walkServer(t)
	names := []string{"document:a", "document:b"}
	m := walkList(t, 100, 30, "list-objects", objectsAsked, names...)
	m.client, m.storeID, m.modelID = cl, ulid, ulid
	m = keys(t, m, "down", "right")
	m = pumpUntil(t, m, "why is open", func(m Model) bool { return m.showRes }, key("enter")).(Model)
	m = keys(t, m, "esc", "i")
	m.qform.FocusIndex(3)
	m = keys(t, m, "space")
	require.True(t, m.qShowContext, "the switch is on")
	m = keys(t, m, "esc", "esc")
	assert.Equal(t, "list-objects", queryModes[m.qmode])
	assert.Equal(t, "document:b", chosen(m, names...))
}

// Over a list answer the arrows choose a name, so ? gives them no scrolling.
func TestHelpOverAListAnswerLeavesTheArrowsToTheNames(t *testing.T) {
	names := make([]string, 200)
	for i := range names {
		names[i] = "document:" + strconv.Itoa(i)
	}
	m := walkList(t, 80, 24, "list-objects", objectsAsked, names...)
	m.View()
	require.True(t, m.answers.scrolls)
	rows, _ := m.helpRows()
	var scrolls []string
	for _, r := range rows {
		if strings.HasPrefix(r[1], "scroll a long answer") {
			scrolls = append(scrolls, r[0])
		}
	}
	assert.Equal(t, []string{"pgup/pgdn"}, scrolls)
}
