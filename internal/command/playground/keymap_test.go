package playground

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestAPILogJKMoveTheRequestList(t *testing.T) {
	m := apiLogModel(sampleEntry(), sampleEntry())
	m = pressAPILog(m, "j")
	if m.apiLogSel != 1 {
		t.Fatalf("j: apiLogSel = %d, want 1", m.apiLogSel)
	}
	m = pressAPILog(m, "k")
	if m.apiLogSel != 0 {
		t.Fatalf("k: apiLogSel = %d, want 0", m.apiLogSel)
	}
}

func TestAPILogCapitalJKScrollTheBody(t *testing.T) {
	big := "{" + strings.Repeat(`"k":"v",`, 400) + `"z":1}`
	e := sampleEntry()
	e.RespBody = []byte(big)
	m := apiLogModel(e)
	m.apiLogPretty, m.detailFull = true, true
	for range 3 {
		m = pressAPILog(m, "tab")
	}
	if !logOverflows(m) {
		t.Skip("content fits in the viewport; nothing to scroll")
	}
	m = pressAPILog(m, "J")
	if m.panelOff == 0 || m.apiLogSel != 0 {
		t.Fatalf("J should scroll the body only: offset=%d sel=%d", m.panelOff, m.apiLogSel)
	}
	m = pressAPILog(m, "K")
	if m.panelOff != 0 {
		t.Fatalf("K should scroll back up, offset=%d", m.panelOff)
	}
	m = pressAPILog(m, "ctrl+d")
	if m.panelOff == 0 {
		t.Fatal("ctrl+d should half-page down")
	}
	m = pressAPILog(m, "ctrl+u")
	if m.panelOff != 0 {
		t.Fatalf("ctrl+u should half-page up, offset=%d", m.panelOff)
	}
	for _, k := range []string{"d", "u"} {
		before := m.panelOff
		m = pressAPILog(m, k)
		if m.panelOff != before {
			t.Fatalf("%s must no longer page", k)
		}
	}
	m = pressAPILog(m, "pgdown")
	before := m.panelOff
	m = pressAPILog(m, "d")
	if m.panelOff != before {
		t.Fatal("d must not page")
	}
}

func queryPanelWithCheck() Model {
	m := newTestModel().(Model)
	m.section = secQuery
	m.focus = shell.FocusPanel
	m.hasResult = true
	m.result = queryResultMsg{badge: true, vals: [3]string{"user:anne", "reader", "doc:1"}, mode: "check"}
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "reader", "doc:1"}, ok: true}}
	m.qform.SetValues(m.result.vals[:]) // the fields still hold what was asked
	return m
}

func TestQueryWShowsWhyAndRIsInert(t *testing.T) {
	m := queryPanelWithCheck()
	gen := m.resGen
	nm, cmd := m.handleSectionKey("w", key("w"))
	if cmd == nil || nm.(Model).resGen != gen+1 {
		t.Fatalf("w should fire the expand command: cmd=%v resGen %d->%d", cmd != nil, gen, nm.(Model).resGen)
	}
	nm, _ = m.handleSectionKey("r", key("r"))
	if nm.(Model).resGen != gen {
		t.Fatal("r must no longer expand the resolution")
	}
}

func TestQueryWClosesTheResolutionView(t *testing.T) {
	m := queryPanelWithCheck()
	m.showRes = true
	m.resTree = &fga.ResNode{Name: "doc:1#reader", Granted: true}
	nm, _ := m.handleSectionKey("r", key("r"))
	if !nm.(Model).showRes {
		t.Fatal("r must not close the resolution view")
	}
	nm, _ = m.handleSectionKey("w", key("w"))
	if nm.(Model).showRes {
		t.Fatal("w should close the resolution view")
	}
}

func TestQueryCapitalHOpensHistoryLowercaseDoesNot(t *testing.T) {
	m := queryPanelWithCheck()
	nm, _ := m.handleSectionKey("h", key("h"))
	if nm.(Model).historyPicking {
		t.Fatal("h must not open the history picker")
	}
	nm, _ = m.handleSectionKey("H", key("H"))
	if !nm.(Model).historyPicking {
		t.Fatal("H should open the history picker")
	}
}

func TestTestsAOpensTheNewTestPromptAndNStillDoes(t *testing.T) {
	for _, k := range []string{"a", "n"} {
		mod := seedWorkbenchModel(t, copyDocsWorkspace(t))
		nm, _ := mod.handleSectionKey(k, key(k))
		if !nm.(Model).wb.newPromptOpen {
			t.Fatalf("%s should open the new-test prompt", k)
		}
	}
}

func TestSidebarHReplayOpensHistory(t *testing.T) {
	m := sidebarModel(secQuery)
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "reader", "doc:1"}, ok: true}}
	m.hasResult, m.result.badge = true, true // w why is advertised once there is a result
	if !m.advertisesKey("H") || !m.advertisesKey("w") {
		t.Fatal("the Query footer must advertise w and H")
	}
	nm, _ := m.handleSidebarKey("H")
	got := nm.(Model)
	if got.focus != shell.FocusPanel {
		t.Fatalf("H from the sidebar should enter the panel, focus=%v", got.focus)
	}
}

func TestTypingWHJInFieldsStaysText(t *testing.T) {
	tm := typeInto(editingQuery(t), "wHJ")
	if got := tm.(Model).qform.Values()[0]; got != "wHJ" {
		t.Fatalf("query field = %q, want wHJ", got)
	}

	m := tuplesPanelModel()
	var tmm tea.Model = m
	tmm, _ = tmm.Update(key("/"))
	tmm = typeInto(tmm, "wHJK")
	if got := tmm.(Model).tuplesList.Model.FilterValue(); got != "wHJK" {
		t.Fatalf("filter input = %q, want wHJK", got)
	}

	mod := seedWorkbenchModel(t, copyDocsWorkspace(t))
	var tw tea.Model = mod
	tw, _ = tw.Update(key("a"))
	tw = typeText(t, tw, "wHJ")
	if got := tw.(Model).wb.newPromptInput; got != "wHJ" {
		t.Fatalf("new-test prompt = %q, want wHJ", got)
	}
}

func TestSectionHintsUseTheRulingKeymap(t *testing.T) {
	join := func(m Model) string { return strings.Join(offered(m), " ") }
	filters := func(m Model) bool {
		return strings.Contains(join(m), "/ filter") && strings.Contains(join(m), "f server filter")
	}

	tp := tuplesPanelModel()
	if !filters(tp) {
		t.Fatalf("Tuples footer = %q", join(tp))
	}
	tp.width = 140
	if !filters(tp) {
		t.Fatalf("wide Tuples footer = %q", join(tp))
	}

	as := newTestModel().(Model)
	as.section, as.focus = secAssertions, shell.FocusPanel
	if k := strings.Join(offered(as), " "); !strings.Contains(k, "↵ run") {
		t.Fatalf("Assertions footer = %q", k)
	}

	q := newTestModel().(Model)
	q.section, q.focus = secQuery, shell.FocusPanel
	q.hasResult, q.result.badge = true, true
	if k := join(q); !strings.Contains(k, "w why") || !strings.Contains(k, "H recent") {
		t.Fatalf("Query footer = %q", k)
	}
	q.showRes = true
	// The open tree closes on "w" too; the row names the other way out.
	if k := join(q); !strings.Contains(strings.Join(working(q), " "), "w close") || !strings.Contains(k, "esc close") {
		t.Fatalf("resolution footer = %q", k)
	}

	al := Model{section: secAPILogs, focus: shell.FocusPanel, recorder: apilog.NewRecorder(apiLogHistory)}
	al.recorder.Add(sampleEntry()) // an empty log has nothing to scroll
	if k := join(al); !strings.Contains(k, "J/K scroll") {
		t.Fatalf("API Logs footer = %q", k)
	}

	configtest.Isolate(t)
	states := walkStates(t)
	for state, want := range map[string][]string{
		"query allowed": {"w", "H", "m", "shift+tab"},
		"API Logs":      {"j k", "ctrl+b"},
		"Tuples":        {"server"},
		"Tests":         {"a / n"},
	} {
		help := ansi.Strip(states[state](t, 150, 42).helpBody())
		for _, w := range want {
			if !strings.Contains(help, w) {
				t.Fatalf("help for %s lacks %q:\n%s", state, w, help)
			}
		}
	}
	// The detail's scroll keys are named where it scrolls, as in the footer.
	if help := ansi.Strip(al.helpBody()); !strings.Contains(help, "J / K") || !strings.Contains(help, "ctrl+d") {
		t.Fatalf("API Logs help lacks the detail's scroll keys:\n%s", help)
	}
	if help := ansi.Strip((Model{section: secQuery}).helpBody()); !strings.Contains(help, "↵ / l") {
		t.Fatalf("global help should list the sidebar's l/→:\n%s", help)
	}
}

// TestNoStaleKeyHints greps the package's non-test sources for hint strings
// that name keys whose meaning changed.
func TestNoStaleKeyHints(t *testing.T) {
	stale := []string{`"h rerun"`, `"r resolve"`, "r shows its resolution", `"n new"`, "/ find ", `/ find"`, "j down/k up", `"r close"`, "[n] create", "press n ", `"h", "rerun`, `"r", "resolve"`, `"h", "recent"`, "ctrl+r resolve", "tab bar", `"r run"`, `"R run file"`, "press r to run", "run tests first (r)", `"r", "run"`, `"c", "compact"`, "readable / compact", `act("Run tests", "r ·`}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range stale {
			if strings.Contains(string(b), s) {
				t.Errorf("%s still contains stale key hint %q", f, s)
			}
		}
	}
}

func TestTestsRunKeyIsT(t *testing.T) {
	configtest.Isolate(t)
	for _, k := range []string{"t", "T"} {
		mod := seedWorkbenchModel(t, copyDocsWorkspace(t))
		nm, cmd := mod.handleSectionKey(k, key(k))
		if !nm.(Model).wb.running || cmd == nil {
			t.Fatalf("%q should start a run", k)
		}
	}
	for _, k := range []string{"r", "R"} {
		mod := seedWorkbenchModel(t, copyDocsWorkspace(t))
		nm, _ := mod.handleSectionKey(k, key(k))
		if nm.(Model).wb.running {
			t.Fatalf("%q must no longer start a run in Tests", k)
		}
	}
}

func TestTestsRunningGuardCoversTheNewKeys(t *testing.T) {
	configtest.Isolate(t)
	mod := seedWorkbenchModel(t, copyDocsWorkspace(t))
	mod.wb.running = true
	for _, k := range []string{"t", "T"} {
		_, cmd := mod.handleSectionKey(k, key(k))
		if cmd == nil {
			t.Fatalf("%q while running should toast", k)
		}
	}
}

func TestAPILogsOpensOnRespBody(t *testing.T) {
	m := newTestModel().(Model)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry())
	m.recorder.Add(sampleEntry())
	m.apiLogTab = 0
	m.section = secAPILogs
	nm, _ := m.onEnterSection()
	if got := nm.(Model).apiLogTab; got != apiLogTabRespBody || apiLogTabs[got] != "Resp Body" {
		t.Fatalf("apiLogTab = %d, want Resp Body", got)
	}
	if got := newTestModel().(Model).apiLogTab; apiLogTabs[got] != "Resp Body" {
		t.Fatalf("fresh model tab = %q, want Resp Body", apiLogTabs[got])
	}
}

func TestAPILogsVTogglesBodies(t *testing.T) {
	m := apiLogModel(sampleEntry())
	m = pressAPILog(m, "v")
	if m.apiLogPretty {
		t.Fatal("v should flip apiLogPretty off")
	}
	m = pressAPILog(m, "c")
	if m.apiLogPretty {
		t.Fatal("c must do nothing in API Logs")
	}
	m = pressAPILog(m, "v")
	if !m.apiLogPretty {
		t.Fatal("v should flip it back")
	}
}
