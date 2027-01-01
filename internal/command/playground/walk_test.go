package playground

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

// walkState is one screen of the playground, built anew for every press: copies
// of a model share their lists.
type walkState func(t *testing.T, w, h int) Model

// walkData is the playground with something in every section.
func walkData(t *testing.T, w, h int) Model {
	t.Helper()
	m := newTestModel().(Model)
	m.cli.Config.Set("local", config.Profile{APIURL: "http://localhost:8080"})
	m.cli.Config.Set("staging", config.Profile{APIURL: "https://staging.example"})
	m.profile = "local"
	m.populateProfiles()
	m.recorder = apilog.NewRecorder(apiLogHistory)
	for range 30 {
		m.recorder.Add(sampleEntry())
	}
	var tuples []openfga.Tuple
	var changes []openfga.TupleChange
	for i := range 40 {
		k := openfga.TupleKey{User: fmt.Sprintf("user:%02d", i), Relation: "viewer", Object: "document:roadmap"}
		tuples = append(tuples, openfga.Tuple{Key: k})
		changes = append(changes, openfga.TupleChange{TupleKey: k, Operation: "TUPLE_OPERATION_WRITE"})
	}
	m = feed(t, m, tuplesLoadedMsg{tuples: tuples})
	m = feed(t, m, changesLoadedMsg{gen: m.changesGen, feed: changeFeed{changes: changes}})
	m = feed(t, m, assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}, Expectation: true},
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:bob", Relation: "owner", Object: "document:roadmap"}},
	}})
	m = feed(t, m, modelLoadedMsg{modelID: "model-1", graph: sampleModelGraph(t, "gdrive"), dsl: sampleDSL(t, "gdrive")})
	m.wb.workspace = &modeltest.Workspace{TestFiles: []*modeltest.TestFile{
		{Path: "documents.test.yaml", Tests: []modeltest.Test{{Name: "anne-cannot-view"}, {Name: "bob-can-view"}}},
		{Path: "folders.test.yaml", Tests: []modeltest.Test{{Name: "one"}}},
	}}
	m.wb.files = m.wb.workspace.TestFiles
	m = sized(t, m, w, h)
	return m
}

// walkEmpty is the playground with a store that has nothing in it.
func walkEmpty(t *testing.T, w, h int) Model {
	t.Helper()
	m := newTestModel().(Model)
	for _, msg := range []tea.Msg{storesLoadedMsg{}, modelLoadedMsg{}, tuplesLoadedMsg{}, changesLoadedMsg{gen: m.changesGen}, assertionsLoadedMsg{modelID: "model-1"}} {
		m = feed(t, m, msg)
	}
	return sized(t, m, w, h)
}

// walkStates are the screens of the playground.
func walkStates(t *testing.T) map[string]walkState {
	t.Helper()
	reference := referenceDSL(t)
	on := func(base walkState, sec section, then ...func(t *testing.T, m Model) Model) walkState {
		return func(t *testing.T, w, h int) Model {
			m := base(t, w, h)
			nm, _ := m.pressSection(sec)
			m = sized(t, nm.(Model), w, h)
			if sec == secQuery {
				m = press(t, m, "esc") // it opens typing; these states start at rest
			}
			for _, f := range then {
				m = f(t, m)
			}
			return m
		}
	}
	keys := func(keys ...string) func(t *testing.T, m Model) Model {
		return func(t *testing.T, m Model) Model {
			for _, k := range keys {
				m = press(t, m, k)
			}
			return m
		}
	}
	states := map[string]walkState{}
	for sec := range section(len(sectionNames)) {
		name := sectionNames[sec]
		states[name] = on(walkData, sec)
		states["empty "+name] = on(walkEmpty, sec)
		states["panel toggled "+name] = on(walkData, sec, keys("v"))
		states["detail "+name] = on(walkData, sec, keys("tab"))
		states["sidebar focus "+name] = on(walkData, sec, keys("esc"))
	}
	for _, sec := range []section{secProfiles, secStores, secTuples, secChanges, secAssertions} {
		name := sectionNames[sec]
		states["filtering empty "+name] = on(walkData, sec, keys("/"))
		states["filtering "+name] = on(walkData, sec, keys("/", "a"))
		states["filtered "+name] = on(walkData, sec, keys("/", "a", "enter"))
	}
	more := map[string]walkState{
		// Model
		"definition open": on(walkData, secModel, keys("d")),

		// Changes
		"changes entry open": on(walkData, secChanges, keys("enter")),

		// Tuple Queries
		"query typing": on(walkData, secQuery, keys("enter", "u")),
		"query allowed": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m.qform.SetValues(longQuestion[:])
			return withAnswer(m, queryResultMsg{vals: longQuestion, ok: true, ms: 14, path: &longPath})
		}),
		"query denied": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m.qform.SetValues(longQuestion[:])
			return withAnswer(m, queryResultMsg{vals: longQuestion, ms: 14})
		}),
		"query listed": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m.setQueryMode(1)
			m.qform.SetValues([]string{"user:anne", "viewer", "document"})
			return withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "viewer", "document"}, lines: []string{"document:a", "document:b"}})
		}),
		"query tree": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m.qform.SetValues(longQuestion[:])
			m = withAnswer(m, queryResultMsg{vals: longQuestion, ok: true, ms: 14, path: &longPath})
			m = press(t, m, "w")
			root := node(0, users("user:anne"), users("team:eng#member"))
			root.NotDenied = true // as the reply to an allowed check says
			return feed(t, m, resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: root})
		}),
		"history picker": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m = answered(m, "list-objects", [3]string{"user:anne", "viewer", "document"}, queryCtx{}, "document:a").(Model)
			m = answered(m, "list-users", [3]string{"user", "viewer", "document:a"}, queryCtx{}).(Model)
			return press(t, m, "H")
		}),

		"tuple links": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			var held []openfga.Tuple
			for i := range 4 {
				held = append(held, openfga.Tuple{Key: openfga.TupleKey{User: fmt.Sprintf("user:%02d", i), Relation: "viewer", Object: "document:roadmap"}})
			}
			return feed(t, m, objectTuplesLoadedMsg{object: "document:roadmap", gen: m.objectGen, res: &objectTuples{tuples: held}})
		}),
		"tuples capped": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			m.tuplesCapped = true
			return m
		}),
		"query users":     on(walkData, secQuery, answeredAs(2, "user", "viewer", "document:roadmap", "user:anne", "user:bob")),
		"query relations": on(walkData, secQuery, answeredAs(3, "user:anne", "document:roadmap", "", "viewer", "owner")),
		"query recent": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m.history = recentChecks(3)
			return m
		}),

		// Model
		"weighted graph": on(walkData, secModel, keys("v")),
		// The first type has no relations, so the second tab reaches one
		// whose card expands.
		"detail Model":            on(walkData, secModel, keys("tab", "tab")),
		"card expanded":           on(walkData, secModel, keys("tab", "tab", "E")),
		"relation open elsewhere": on(walkData, secModel, keys("tab", "tab", "enter", "4")),
		"relation open":           on(walkData, secModel, keys("tab", "tab", "enter")),
		"relation inside":         on(walkData, secModel, keys("tab", "tab", "enter", "down", "right", "enter")),
		"editor":                  on(walkData, secModel, keys("e", "esc")),
		"editor insert":           on(walkData, secModel, keys("e", "i")),
		"discard the editor?": on(walkData, secModel, keys("e", "i", "z", "esc"), func(t *testing.T, m Model) Model {
			nm, _ := m.pressSection(secTuples)
			return nm.(Model)
		}),
		"editor error": on(walkData, secModel, withDSL("model\n  schema 1.1\ntype user\n  relations\n    define x [user]\n"), keys("e", "esc")),
		"model picker": on(walkData, secModel, keys("m")),
		"model filter": on(walkData, secModel, keys("m", "/")),
		"history filter": on(walkData, secQuery, func(t *testing.T, m Model) Model {
			m = answered(m, "list-objects", [3]string{"user:anne", "viewer", "document"}, queryCtx{}, "document:a").(Model)
			return press(t, press(t, m, "H"), "/")
		}),

		// Tests
		"tests with results": on(walkData, secTestResults, func(t *testing.T, m Model) Model {
			m.wb.results = failingTestResults()
			return m
		}),
		"tests expanded": on(walkData, secTestResults, func(t *testing.T, m Model) Model {
			m.wb.results = failingTestResults()
			return press(t, press(t, press(t, m, "enter"), "down"), "enter")
		}),
		"tests coverage": on(walkData, secTestResults, func(t *testing.T, m Model) Model {
			m.wb.results = failingTestResults()
			m.wb.coverage, m.wb.showCoverage = manyRelationCoverage(3), true
			return m
		}),
		"new test file":    on(walkData, secTestResults, keys("a")),
		"delete test file": on(walkData, secTestResults, keys("d")),
		"clear the log?":   on(walkData, secAPILogs, keys("x")),

		// Dialogs
		"add profile":      on(walkData, secProfiles, keys("a")),
		"edit profile":     on(walkData, secProfiles, keys("e")),
		"delete profile":   on(walkData, secProfiles, keys("down", "d")),
		"create store":     on(walkData, secStores, keys("a")),
		"delete store":     on(walkData, secStores, keys("d")),
		"write tuple":      on(walkData, secTuples, keys("a")),
		"typed tuple":      on(walkData, secTuples, keys("a", "u"), func(t *testing.T, m Model) Model { return pressOutside(t, m) }),
		"tuple filter":     on(walkData, secTuples, keys("f")),
		"delete tuple":     on(walkData, secTuples, keys("d")),
		"add assertion":    on(walkData, secAssertions, keys("a")),
		"edit assertion":   on(walkData, secAssertions, keys("e")),
		"delete assertion": on(walkData, secAssertions, keys("d")),
		"error": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			m.formErr = "the server said no"
			return m
		}),

		// Toasts
		"toast": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			m.toasts.Push(toast.Info, "saved")
			return m
		}),
		"deleted tuple": on(walkData, secTuples, keys("d", "y"), func(t *testing.T, m Model) Model {
			return feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), deleted: true,
				key: openfga.TupleKey{User: "user:00", Relation: "viewer", Object: "document:roadmap"}})
		}),

		// Palette, help, sidebar
		"palette": on(walkData, secTuples, keys("ctrl+k")),
		"palette searched": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			return searching(t, m, "go")
		}),
		"palette themes": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			return searching(t, m, "theme")
		}),
		"help":         on(walkData, secTuples, keys("?")),
		"sidebar over": on(walkData, secTuples, keys("ctrl+b")),
		"server filter": on(walkData, secTuples, func(t *testing.T, m Model) Model {
			m.tupleFilters.wanted = tupleFilter{Object: "document:roadmap"}
			m.tupleFilters.draft, m.tupleFilters.applied = m.tupleFilters.wanted, m.tupleFilters.wanted
			return m
		}),

		// Optimizer and Benchmark
		"review":          on(walkData, secModel, withDSL(reference), keys("o")),
		"review accepted": on(walkData, secModel, withDSL(reference), keys("o", "space")),
		"write dialog":    on(walkData, secModel, withDSL(reference), keys("o", "a", "w")),
		// The new model keeps what the assertions ask of, so they can be copied.
		"apply review": on(walkData, secModel, keys("e"), func(t *testing.T, m Model) Model {
			m.editor.SetValue(reviewOld)
			m = press(t, m, "ctrl+s")
			require.Contains(t, buttons(m), "Copy 2 assertions")
			return m
		}),
		"benchmark idle":    on(walkData, secModel, withDSL(reference), keys("B", "esc")),
		"benchmark running": on(walkData, secModel, withDSL(reference), keys("B")),
		"benchmark result": on(walkData, secModel, withDSL(reference), keys("B"), func(t *testing.T, m Model) Model {
			return feed(t, m, optBenchMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.opt.gen), kind: optKindProfile, result: benchChecks(30)})
		}),
		"review benchmarked": on(walkData, secModel, withDSL(reference), keys("o", "space", "B"), func(t *testing.T, m Model) Model {
			return feed(t, m, optBenchMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.opt.gen), kind: optKindSelection, result: benchChecks(3)})
		}),
	}
	maps.Copy(states, more)
	return states
}

// answeredAs is the answer to a question of the mode-th query mode.
func answeredAs(mode int, a, b, c string, lines ...string) func(t *testing.T, m Model) Model {
	return func(t *testing.T, m Model) Model {
		m.setQueryMode(mode)
		m.qform.SetValues([]string{a, b, c})
		return withAnswer(m, queryResultMsg{mode: queryModes[mode], vals: [3]string{a, b, c}, lines: lines})
	}
}

func withDSL(dsl string) func(t *testing.T, m Model) Model {
	return func(t *testing.T, m Model) Model {
		m.modelDSL = dsl
		return m
	}
}

var walkMarker = regexp.MustCompile(`\x1b\[\d{4,}`)

// look draws the screen, checks that it has no marker and no line wider than
// the window, and returns what a person reads.
func look(t *testing.T, m Model, name string) string {
	t.Helper()
	view := m.View().Content
	assert.NotRegexp(t, walkMarker, view, "%s: a marker is left", name)
	for i, l := range strings.Split(view, "\n") {
		assert.LessOrEqualf(t, ansi.StringWidth(l), m.width, "%s: row %d:\n%s", name, i, ansi.Strip(view))
	}
	return ansi.Strip(view)
}

// state is what a press can change without showing it at once.
func state(m Model) string {
	lst, row := m.activeList(), ""
	if lst != nil {
		if it, ok := lst.Selected(); ok {
			row = it.ID
		}
	}
	// Taking a completion only turns the faint rest of it into typed text.
	var typed []string
	if m.form != nil {
		typed = m.form.Values()
	}
	return fmt.Sprint(typed, m.section, m.focus, m.panelFocus, m.compact, m.detailFull, m.editing, m.filterTyping(),
		m.confirm != nil, m.formKind, m.helpOpen, m.pal != nil, m.showRes, m.opt.view, m.opt.cursor,
		m.editorOpen, m.qmode, m.qform.FocusedIndex(), m.apiLogSel, m.apiLogTab, m.wb.treeSel, row, m.status,
		// A narrow diagram marks its selected card by colour alone.
		m.graphSel)
}

// mode is all that the frame's own regions go by.
func mode(m Model) string {
	return fmt.Sprint(m.section, m.focus, m.dialogOpen(), m.pal != nil, m.editorOpen, m.editing, m.filterTyping(), m.sh.SidebarShown())
}

func walkClick(m Model, x, y int) (Model, tea.Cmd) {
	m.View()
	m.guard, m.dlg.opened = hit.Repeat{}, time.Time{}
	nm, down := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	nm, up := nm.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	return nm.(Model), tea.Batch(down, up)
}

// keyFor is the key that region id stands for on m, "" for none.
func keyFor(m Model, id string) string {
	kind, arg, _ := strings.Cut(id, ":")
	// Under the palette and a dialog these are not the screen's.
	free := m.pal == nil && !m.dialogOpen() && !m.editorOpen
	switch {
	case kind == "key" || kind == "type":
		return arg
	case kind == "bar" && free:
		return "ctrl+k"
	case kind == "sidebar" && free && !m.editing && !m.filterTyping():
		return "ctrl+b"
	case kind == "nav" && free:
		i, _ := strconv.Atoi(arg)
		return strconv.Itoa(i + 1)
	case kind == "crumb" && free:
		return map[string]string{"profile": "1", "store": "2", "model": "3"}[arg]
	// The lit half and the lit tab do nothing, while their keys move on.
	case kind == "do" && strings.HasPrefix(arg, "path:") && inert(m, id) == "":
		return "p"
	// A tab two steps away takes its key twice.
	case id == fmt.Sprintf("do:tab:%d", (m.apiLogTab+1)%len(apiLogTabs)):
		return "tab"
	case id == fmt.Sprintf("do:tab:%d", (m.apiLogTab+len(apiLogTabs)-1)%len(apiLogTabs)):
		return "shift+tab"
	// The relation panel's × is esc at every width.
	case id == "do:close-panel" && (m.splitNarrow() || m.relationOpen()):
		return "esc"
	// In API Logs "v" is for the bodies.
	case id == "do:close-panel" && m.section == secAPILogs:
		return "enter"
	case id == "do:close-panel":
		return "v"
	// The keys act on the row under the cursor: another row's box or fold
	// takes a move first.
	case id == fmt.Sprintf("do:opt-accept:%d", m.opt.cursor):
		return "space"
	case id == fmt.Sprintf("do:fold:%d", m.wb.treeSel):
		return "enter"
	// A press beside a form holding typed text keeps it; esc throws it away.
	case id == "do:dialog-outside" && (m.formDialogActive() && m.form.Dirty() || m.wb.newPromptOpen && m.wb.newPromptInput != ""):
		return ""
	case id == "do:dialog-outside":
		return "esc"
	case id == "do:sidebar-outside":
		return "ctrl+b"
	case id == "do:undo-tuple":
		return "u"
	case id == "do:mode:next" && !m.editing:
		return "]"
	case id == "do:mode:prev" && !m.editing:
		return "["
	}
	// In insert mode esc only leaves the mode: closing is the button's alone.
	if id == "do:action:Close the editor" && m.editor.Mode() == vimedit.Insert {
		return ""
	}
	if name, ok := strings.CutPrefix(id, "do:action:"); ok {
		for _, a := range m.actions() {
			if a.name == name {
				return a.key
			}
		}
	}
	return ""
}

// walkKey does on m what the key k behind region id does.
func walkKey(t *testing.T, m Model, id, k string) (Model, tea.Cmd) {
	t.Helper()
	// A picker's Cancel, and a press beside it, are esc with the filter taken
	// off first.
	if id == "type:"+closeKey || id == "do:dialog-outside" {
		m.dropPickerFilter()
		k = "esc"
	}
	var left tea.Cmd
	kind, name, _ := strings.Cut(id, ":")
	name, action := strings.CutPrefix(name, "action:")
	// A hint and a section's entry leave what is being typed before they act.
	leaves := kind == "key" && id != "key:ctrl+k" || kind == "nav" || kind == "crumb" || id == "do:close-panel"
	for _, a := range m.actions() {
		leaves = leaves || kind == "do" && action && a.name == name && a.run == nil
	}
	// An untouched question takes some of the keys from inside its field.
	if leaves && m.pal == nil && !m.actsUntouched(k) {
		m, left = m.leaveTyping()
	}
	// The buttons act on the panel, so a press from the sidebar enters it.
	if kind == "do" && (action || strings.HasPrefix(name, "mode:") || strings.HasPrefix(name, "fold:") || strings.HasPrefix(name, "tab:")) {
		m.focus = shell.FocusPanel
	}
	nm, cmd := m.Update(keyMsg(k))
	return nm.(Model), tea.Batch(left, cmd)
}

func inert(m Model, id string) string {
	switch {
	case id == fmt.Sprintf("nav:%d", m.section),
		id == "crumb:profile" && m.section == secProfiles,
		id == "crumb:store" && m.section == secStores,
		id == "crumb:model" && m.section == secModel:
		return "its section is the one shown"
	case id == "key:/" && m.filterTyping():
		return "the filter is already being typed in"
	case id == "type:enter" && m.filterTyping() && m.activeList() != nil && m.activeList().Model.FilterValue() == "":
		return "nothing typed to apply, and the key does no more"
	case id == fmt.Sprintf("do:mode:%d", m.qmode):
		return "the lit query mode"
	case id == "do:path:full" && !m.resPathOnly, id == "do:path:acl" && m.resPathOnly:
		return "the lit half of the pair"
	case id == fmt.Sprintf("do:tab:%d", m.apiLogTab):
		return "the lit tab"
	case (id == "row:tuples:0" && m.section == secTuples || id == "row:changes:0" && m.section == secChanges) &&
		m.activeList().Model.Index() == 0 && !m.splitNarrow() && m.panelShown():
		return "the selected row, whose details are shown already"
	case m.section == secTestResults && id == fmt.Sprintf("do:node:%d", m.wb.treeSel) &&
		m.wbEnterLabel() == "explain" && !m.splitNarrow() && !m.coverageShown() && m.panelShown():
		return "the selected test, whose details are shown already"
	case id == fmt.Sprintf("do:log:%d", m.apiLogSel):
		return "the selected request"
	case id == fmt.Sprintf("do:opt-row:%d", m.opt.cursor):
		return "the cursor is on the row; its box is what accepts it"
	case strings.HasPrefix(id, cardID) && !m.hasRelations(m.graphSel) && cardType(m, id) == m.graphSel:
		return "the selected type has nothing to expand"
	case strings.HasPrefix(id, cardID) && m.graphExpanded[m.graphSel] && cardType(m, id) == m.graphSel:
		return "the selected card is open, and a press never shuts it"
	case strings.HasPrefix(id, cardID) && m.relationOpen() && cardType(m, id) == m.graphSel:
		return "the card of the open relation; only another of its rows changes it"
	case m.relationOpen() && id == openRow(m):
		return "the row of the open relation; its panel is shown already"
	case id == "do:dialog-outside" && m.formNote:
		return "the form keeps what was typed and already says so"
	}
	return ""
}

// cardType is the type drawn by the card whose region is id.
func cardType(m Model, id string) string {
	i, err := strconv.Atoi(strings.TrimPrefix(id, cardID))
	if err != nil || i >= len(m.graphBounds) {
		return ""
	}
	return m.graphBounds[i].Type
}

// openRow is the region of the open relation's row on its card.
func openRow(m Model) string {
	k := slices.IndexFunc(m.graphBounds, func(b fga.CardBounds) bool { return b.Type == m.graphSel })
	return fmt.Sprintf("%s%d:%d", cardID, k, factAt(m.graph.Facts(m.graphSel), m.rel.rel))
}

// sample thins the rows of a list to the first two and the last: one code
// answers a press on any of them.
func sample(ids []string) []string {
	family := func(id string) string {
		// A card's own region has no place after it, and every one is walked.
		if strings.HasPrefix(id, cardID) && strings.Count(id, ":") == 3 {
			return strings.TrimRight(id, "0123456789")
		}
		for _, p := range []string{"row:", "do:log:", "do:opt-row:", "do:found:"} {
			if strings.HasPrefix(id, p) {
				return strings.TrimRight(id, "0123456789")
			}
		}
		return ""
	}
	of := map[string][]string{}
	var out []string
	for _, id := range ids {
		if f := family(id); f != "" {
			of[f] = append(of[f], id)
		} else {
			out = append(out, id)
		}
	}
	for _, rows := range of {
		slices.SortFunc(rows, func(a, b string) int { return cmp.Or(len(a)-len(b), strings.Compare(a, b)) })
		if len(rows) > 3 {
			rows = []string{rows[0], rows[1], rows[len(rows)-1]}
		}
		out = append(out, rows...)
	}
	return out
}

// walk presses every region of the screen open builds, each on a fresh one. A
// press must show or change something, and a region that stands for a key must
// do what the key does.
func walk(t *testing.T, kind string, done *sync.Map, size [2]int, name string, open walkState) {
	t.Helper()
	at := fmt.Sprintf("%s: %s at %dx%d", kind, name, size[0], size[1])
	first := open(t, size[0], size[1])
	look(t, first, at)
	regions := first.sh.Regions()
	pressScrollbars(t, at, size, first, open)
	for _, id := range sample(regions.IDs()) {
		of := name
		if id == "sidebar" || id == "bar" || strings.HasPrefix(id, "nav:") || strings.HasPrefix(id, "crumb:") {
			of = mode(first)
		}
		if _, ok := done.LoadOrStore(fmt.Sprint(size, of, id), true); ok {
			continue
		}
		r, ok := regions.Find(id)
		if !ok {
			continue
		}
		pressed := open(t, size[0], size[1])
		before := look(t, pressed, at)
		was := state(pressed)
		x, y := r.X+r.W/2, r.Y+r.H/2
		// What lies over a region takes its middle.
		if h, _ := pressed.sh.Regions().Press(x, y); h.ID != id {
			x, y = r.X, r.Y
		}
		pressed, cmd := walkClick(pressed, x, y)
		after := look(t, pressed, at+" after "+id)
		if inert(first, id) == "" {
			assert.False(t, cmd == nil && after == before && state(pressed) == was, "%s: a press on %q does nothing\n%s", at, id, before)
		}
		k := keyFor(first, id)
		// The filter's field is no hint: it only starts the typing.
		if k == "" || k == "/" {
			continue
		}
		typed := open(t, size[0], size[1])
		typed.View()
		// A button above the status row acts on the panel: where its key does
		// nothing from the sidebar, the press enters the panel first.
		if strings.HasPrefix(id, "key:") && typed.focus == shell.FocusSidebar && r.Y < size[1]-1 {
			from := open(t, size[0], size[1])
			from.View()
			if nm, _ := from.Update(keyMsg(k)); state(nm.(Model)) == state(typed) {
				typed.focus = shell.FocusPanel
			}
		}
		// From the sidebar "enter" only enters the panel; the second one is
		// what the press on its "×" does.
		if id == "do:close-panel" && typed.section == secAPILogs {
			typed.focus = shell.FocusPanel
		}
		typed, cmd2 := walkKey(t, typed, id, k)
		want := look(t, typed, at+" after the key of "+id)
		assert.Equal(t, want, after, "%s: %q and its key %q show differently", at, id, k)
		assert.Equal(t, state(typed), state(pressed), "%s: %q and its key %q leave a different state", at, id, k)
		assert.Equal(t, cmd2 == nil, cmd == nil, "%s: %q and its key %q send differently", at, id, k)
	}
}

// scrollbarEnds are the lowest cell of every scrollbar on the screen. Areas are
// not among the map's IDs. A bar of one row is left out: it has no lower end.
func scrollbarEnds(m Model) map[string][2]int {
	m.View()
	regions, ends := m.sh.Regions(), map[string][2]int{}
	for y := range m.height {
		for x := range m.width {
			// The row within the bar is 0 on its first.
			if h, ok := regions.Area(x, y); ok && strings.HasPrefix(h.ID, "scrollbar:") && h.Y > 0 {
				ends[h.ID] = [2]int{x, y}
			}
		}
	}
	return ends
}

// A press on the lower end of a scrollbar moves what it scrolls.
func pressScrollbars(t *testing.T, at string, size [2]int, first Model, open walkState) {
	t.Helper()
	for id, end := range scrollbarEnds(first) {
		pressed := open(t, size[0], size[1])
		before := look(t, pressed, at)
		pressed, _ = walkClick(pressed, end[0], end[1])
		assert.NotEqual(t, before, look(t, pressed, at+" after "+id), "%s: a press at the lower end of %q moves nothing", at, id)
	}
}

var walkSizes = [][2]int{{150, 42}, {110, 30}, {80, 24}, {70, 24}, {40, 10}}

// Every place that can be pressed answers, in colour at every size. Mono
// changes no text, so one size shows it; glyphs off changes widths, so it is
// also walked at the smallest.
func TestEveryRegionOfThePlaygroundAnswers(t *testing.T) {
	if underRace {
		t.Skip("the race detector makes it ten times slower and has nothing to find in it: it runs in a step of its own")
	}
	configtest.Isolate(t)
	// A screen still moving is not the same screen twice. A theme preview asks
	// motion.Auto again, so the environment says it too.
	t.Setenv("OPENFGA_REDUCED_MOTION", "1")
	was := motion.Enable(false)
	t.Cleanup(func() { motion.Enable(was) })
	states := walkStates(t)
	run := func(kind string, sizes ...[2]int) {
		var done sync.Map
		t.Run(kind, func(t *testing.T) {
			for name, open := range states {
				t.Run(name, func(t *testing.T) {
					besideOthers(t, name)
					for _, size := range sizes {
						walk(t, kind, &done, size, name, open)
					}
				})
			}
		})
	}
	run("colour", walkSizes...)
	prev, icon := style.Active, icons.Current()
	t.Cleanup(func() { style.Apply(prev); icons.Apply(icon) })
	style.Apply(theme.Mono())
	run("mono", [2]int{80, 24})
	style.Apply(prev)
	icons.Apply(icons.ModeOff)
	run("glyphs off", [2]int{80, 24}, [2]int{40, 10})
}

// besideOthers lets the test of a state run in parallel. A theme row of the
// palette changes the colours of every screen, so the palette's run alone and
// put them back.
func besideOthers(t *testing.T, state string) {
	t.Helper()
	if !strings.HasPrefix(state, "palette") {
		t.Parallel()
		return
	}
	prev := style.Active
	t.Cleanup(func() { style.Apply(prev) })
}

// onEveryScreen runs test on each of the walk's states.
func onEveryScreen(t *testing.T, test func(t *testing.T, name string, m Model)) {
	t.Helper()
	for name, open := range walkStates(t) {
		t.Run(name, func(t *testing.T) {
			besideOthers(t, name)
			test(t, name, open(t, 150, 42))
		})
	}
}

// What applies on any of these screens, the palette offers and ? names.
func TestEveryActionOfEveryScreenIsInThePaletteAndTheHelp(t *testing.T) {
	onEveryScreen(t, func(t *testing.T, name string, m Model) {
		// A dialog, the editor and the palette have their own keys.
		if m.dialogOpen() || m.editorOpen || m.pal != nil {
			return
		}
		for _, a := range m.actions() {
			if a.key == "" {
				continue
			}
			// Under the sidebar ? names what works from there, and enter
			// among the keys of the program.
			if m.focus != shell.FocusSidebar || a.key != "enter" && m.sidebarActs(a) {
				assert.True(t, inHelp(m, a.key), "%s: ? does not name %q", name, a.key)
			}
			if !palettable(m, a) {
				continue
			}
			_, ok := paletteRow(m, a.name)
			assert.True(t, ok, "%s: no palette row %q", name, a.name)
		}
	})
}

// A scroll is hinted only for a detail that has more than it shows.
func TestDetailScrollIsHintedOnlyWhereItScrolls(t *testing.T) {
	configtest.Isolate(t)
	for body, scrolls := range map[string]bool{"{}": false, "{" + strings.Repeat("\"a\": 1,\n", 80) + "}": true} {
		m := newTestModel().(Model)
		m.recorder = apilog.NewRecorder(apiLogHistory)
		m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://localhost:8080/stores", Status: 200, RespBody: []byte(body)})
		nm, _ := sized(t, m, 150, 42).pressSection(secAPILogs)
		m = sized(t, nm.(Model), 150, 42)
		for m.apiLogTab != apiLogTabRespBody {
			m = press(t, m, "tab")
		}
		m.View()
		assert.Equal(t, scrolls, slices.ContainsFunc(m.actions(), func(a action) bool { return a.key == "J" }), "%d bytes:\n%s", len(body), seen(m))
	}
}

// A press on something of a section's own enters the panel from the sidebar.
func TestPressFromTheSidebarEntersThePanel(t *testing.T) {
	configtest.Isolate(t)
	states := walkStates(t)
	for _, tc := range []struct{ state, id string }{
		{"query allowed", "do:mode:1"},
		{"query allowed", "field:query:0"},
		{"query allowed", "do:action:Run the query"},
		{"query allowed", "key:w"},
		{"API Logs", "do:tab:1"},
		{"API Logs", "do:log:1"},
		{"editor error", "do:editor-error"},
		{"tests with results", "do:fold:0"},
		{"review", "do:opt-accept:0"},
		{"Tuples", "do:close-panel"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			m := states[tc.state](t, 150, 42)
			m.focus = shell.FocusSidebar
			before := seen(m)
			m = clickID(t, m, tc.id)
			assert.Equal(t, shell.FocusPanel, m.focus)
			assert.NotEqual(t, before, seen(m))
			if tc.id == "do:mode:1" {
				assert.Equal(t, 1, m.qmode)
			}
		})
	}
}

// The answer is kept between asks, so each change must give a new one at once,
// before anything is drawn again.
func TestDetailScrollHintFollowsEveryChange(t *testing.T) {
	configtest.Isolate(t)
	fields := make([]string, 30)
	for i := range fields {
		fields[i] = `"a":1`
	}
	long := []byte("{" + strings.Join(fields, ",") + "}") // a line each when pretty, a few when raw
	m := newTestModel().(Model)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://localhost:8080/stores", Status: 200, RespBody: long})
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://localhost:8080/stores", Status: 200, RespBody: []byte("{}")})
	nm, _ := sized(t, m, 200, 30).pressSection(secAPILogs)
	m = sized(t, nm.(Model), 200, 30)
	hinted := func() bool {
		return slices.ContainsFunc(m.actions(), func(a action) bool { return a.key == "J" })
	}
	for m.apiLogTab != apiLogTabRespBody {
		m = press(t, m, "tab")
	}
	assert.False(t, hinted(), "the newest body is short")
	m = press(t, m, "down")
	assert.True(t, hinted(), "selection")
	m = press(t, m, "v")
	assert.False(t, hinted(), "raw")
	m = press(t, m, "v")
	assert.True(t, hinted(), "pretty")
	m = press(t, m, "tab")
	assert.False(t, hinted(), "tab")
	m = press(t, m, "shift+tab")
	assert.True(t, hinted(), "tab back")
	m = sized(t, m, 200, 60)
	assert.False(t, hinted(), "taller window")
	m = sized(t, m, 200, 30)
	assert.True(t, hinted(), "shorter window")

	// As many entries and the same one selected, but other requests.
	m.recorder.Clear()
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://localhost:8080/stores", Status: 200, RespBody: []byte("{}")})
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://localhost:8080/stores", Status: 200, RespBody: []byte("{}")})
	assert.False(t, hinted(), "cleared and refilled")

	m = press(t, m, "up")
	assert.False(t, hinted(), "newest after the refill")
	m.recorder.Add(apilog.Entry{Method: "GET", URL: "http://localhost:8080/stores", Status: 200, RespBody: long})
	assert.True(t, hinted(), "a request arrives")

	m.apiLogGone = true
	assert.False(t, hinted(), "the entry has left the log")
}
