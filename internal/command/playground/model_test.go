package playground

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

func sampleGraph() fga.Graph {
	return fga.ParseModel(&openfga.AuthorizationModel{
		ID:            "model-1",
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{
				Type: "document",
				Relations: map[string]openfga.Userset{
					"owner":  openfga.This(),
					"viewer": openfga.ComputedUserset("owner"),
				},
				Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
					"owner": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
				}},
			},
		},
	})
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "shift+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	case "shift+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	case "shift+left":
		return tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift}
	case "shift+right":
		return tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	default:
		r := []rune(s)[0]
		return tea.KeyPressMsg{Code: r, Text: s}
	}
}

func newTestModel() tea.Model {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mdl := newModel(context.Background(), a, cl, "store-1", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}, {ID: "store-2", Name: "other"}}})
	m, _ = m.Update(modelLoadedMsg{modelID: "model-1", graph: sampleGraph()})
	m, _ = m.Update(modelsListedMsg{models: []openfga.AuthorizationModel{{ID: "model-1", SchemaVersion: "1.1"}}})
	m, _ = m.Update(tuplesLoadedMsg{tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}},
	}})
	m, _ = m.Update(changesLoadedMsg{gen: mdl.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
		{TupleKey: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}, Operation: "TUPLE_OPERATION_WRITE"},
	}}})
	m, _ = m.Update(assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}, Expectation: true},
	}})
	return m
}

func TestStartsOnProfilesWithActiveProfileSelected(t *testing.T) {
	cl, _ := openfga.NewClient("http://localhost:8080")
	cfg := config.New()
	cfg.Set("alpha", config.Profile{APIURL: "https://alpha.example"})
	cfg.Set("zeta", config.Profile{APIURL: "https://zeta.example"})
	if err := cfg.Use("zeta"); err != nil {
		t.Fatalf("use profile: %v", err)
	}
	a := cli.New(log.New(io.Discard), cfg, "test")

	m := newModel(context.Background(), a, cl, "", "")
	if m.section != secProfiles {
		t.Fatalf("initial section = %v, want Profiles", m.section)
	}
	selected, ok := m.profilesList.Selected()
	if !ok {
		t.Fatal("expected the active profile to be selected")
	}
	if selected.ID != "zeta" {
		t.Fatalf("selected profile = %q, want active profile %q", selected.ID, "zeta")
	}
}

func TestStoresListSelectsCurrentStore(t *testing.T) {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	m := newModel(context.Background(), a, cl, "store-2", "")

	m.stores = []openfga.Store{
		{ID: "store-1", Name: "first"},
		{ID: "store-2", Name: "current"},
	}
	m.populateStores()

	selected, ok := m.storesList.Selected()
	if !ok {
		t.Fatal("expected the current store to be selected")
	}
	if selected.ID != "store-2" {
		t.Fatalf("selected store = %q, want current store %q", selected.ID, "store-2")
	}
}

func TestReenteringStoresReselectsCurrentStore(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2"))    // Stores
	m, _ = m.Update(key("down")) // highlight store-2 without selecting it
	if selected, _ := m.(Model).storesList.Selected(); selected.ID != "store-2" {
		t.Fatalf("precondition: highlighted store = %q, want %q", selected.ID, "store-2")
	}

	m, _ = m.Update(key("esc"))
	m, _ = m.Update(key("1")) // Profiles
	m, _ = m.Update(key("2")) // Stores

	mod := m.(Model)
	selected, ok := mod.storesList.Selected()
	if !ok {
		t.Fatal("expected the current store to be selected after re-entering Stores")
	}
	if selected.ID != mod.storeID {
		t.Fatalf("selected store = %q, want current store %q", selected.ID, mod.storeID)
	}
}

func render(t *testing.T, m tea.Model, ctx string) {
	t.Helper()
	if strings.TrimSpace(m.(Model).viewString()) == "" {
		t.Fatalf("empty view: %s", ctx)
	}
}

func TestSections(t *testing.T) {
	m := newTestModel()
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		m, _ = m.Update(key(k))
		render(t, m, "section "+k)
	}
	// tab cycle wraps around.
	for i := 0; i < len(sectionNames)+1; i++ {
		m, _ = m.Update(key("tab"))
		render(t, m, "tab cycle")
	}
}

// TestFocusEnterDescendsEscAscends covers the core master-detail toggle: the
// model launches in sidebar (tab) focus, enter descends into the panel without
// changing the section, and esc returns to the sidebar.
func TestFocusEnterDescendsEscAscends(t *testing.T) {
	m := newTestModel()
	if m.(Model).focus != shell.FocusSidebar {
		t.Fatal("should launch in sidebar (tab) focus")
	}
	before := m.(Model).section
	m, _ = m.Update(key("enter"))
	if mod := m.(Model); mod.focus != shell.FocusPanel {
		t.Fatal("enter should descend into panel focus")
	} else if mod.section != before {
		t.Fatal("enter should not change the section")
	}
	m, _ = m.Update(key("esc"))
	if m.(Model).focus != shell.FocusSidebar {
		t.Fatal("esc should return to sidebar focus")
	}
}

// TestFocusSidebarMovesTabsPanelDoesNot verifies ↑↓ move the highlighted tab
// in sidebar focus, while in panel focus tab/arrows never switch sections
// (strict modes).
func TestFocusSidebarMovesTabsPanelDoesNot(t *testing.T) {
	m := newTestModel() // secProfiles, sidebar focus
	m, _ = m.Update(key("down"))
	if m.(Model).section != secStores {
		t.Fatal("down in sidebar focus should move to the next tab")
	}
	m, _ = m.Update(key("up"))
	if m.(Model).section != secProfiles {
		t.Fatal("up in sidebar focus should move to the previous tab")
	}
	m, _ = m.Update(key("enter")) // descend
	sec := m.(Model).section
	for _, k := range []string{"tab", "shift+tab", "right", "left"} {
		m, _ = m.Update(key(k))
		if m.(Model).section != sec {
			t.Fatalf("%q must not switch sections in panel focus", k)
		}
		if m.(Model).focus != shell.FocusPanel {
			t.Fatalf("%q must not drop panel focus", k)
		}
	}
}

// TestVimKeysMoveSidebarTabs verifies j/k move the highlighted tab in sidebar
// focus, like ↑↓ (TUI-8). h is inert and l enters the panel.
func TestVimKeysMoveSidebarTabs(t *testing.T) {
	m := newTestModel() // secProfiles, sidebar focus
	m, _ = m.Update(key("j"))
	if m.(Model).section != secStores {
		t.Fatal("j in sidebar focus should move to the next tab")
	}
	m, _ = m.Update(key("k"))
	if m.(Model).section != secProfiles {
		t.Fatal("k in sidebar focus should move to the previous tab")
	}
	m, _ = m.Update(key("h"))
	if mod := m.(Model); mod.section != secProfiles || mod.focus != shell.FocusSidebar {
		t.Fatal("h in sidebar focus should do nothing")
	}
	m, _ = m.Update(key("l"))
	if mod := m.(Model); mod.section != secProfiles || mod.focus != shell.FocusPanel {
		t.Fatal("l in sidebar focus should enter the panel without changing section")
	}
}

// TestSidebarCTADescendsAndActs verifies an empty-state call-to-action key
// pressed from sidebar focus descends into the panel and performs the action,
// instead of being a silent no-op (TUI-1). On the Stores tab, "a" opens the
// create-store form.
func TestSidebarCTADescendsAndActs(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2")) // Stores, sidebar focus
	m, _ = m.Update(key("a"))
	mod := m.(Model)
	if mod.focus != shell.FocusPanel {
		t.Fatal("a CTA key from the sidebar should descend into the panel")
	}
	if mod.formKind != formCreateStore {
		t.Fatalf("a on Stores should open the create-store form, got formKind %v", mod.formKind)
	}
}

// TestEscFromQueryEditReturnsToSidebar verifies a single esc leaves the query
// panel entirely: it stops editing and hands focus back to the tab selection in
// one press, rather than parking in a non-editing panel layer.
func TestEscFromQueryEditReturnsToSidebar(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6"))     // Query tab
	m, _ = m.Update(key("enter")) // descend -> editing the first field
	if !m.(Model).editing {
		t.Fatal("descending into the panel should start editing")
	}
	m, _ = m.Update(key("esc")) // first esc: exit editing, stay in the panel layer
	mod := m.(Model)
	if mod.editing {
		t.Fatal("esc should exit editing")
	}
	if mod.focus != shell.FocusPanel {
		t.Fatal("first esc should drop to the non-editing panel layer (for r / history / resolution)")
	}
	m, _ = m.Update(key("esc")) // second esc: back to the sidebar
	if m.(Model).focus != shell.FocusSidebar {
		t.Fatal("second esc should return to sidebar focus")
	}
}

func TestStoresSelectAndModelSwitch(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2"))     // Stores tab
	m, _ = m.Update(key("down"))  // move to store-2 in the list
	m, _ = m.Update(key("enter")) // select it
	if mod := m.(Model); mod.storeID != "store-2" {
		t.Fatalf("expected store-2 selected after descend+enter, got %q", mod.storeID)
	}
	render(t, m, "store selected")

	m, _ = m.Update(key("esc")) // back to the sidebar
	m, _ = m.Update(key("3"))   // Model tab
	m, _ = m.Update(key("m"))   // open model picker
	if !m.(Model).modelPicking {
		t.Fatal("m should open the model picker in the panel")
	}
	render(t, m, "model picking")
	m, _ = m.Update(key("esc")) // cancel picker (layered esc)
	if m.(Model).modelPicking {
		t.Fatal("esc should close the model picker")
	}
	render(t, m, "model picker cancelled")
}

func TestFiltering(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("4"))     // Tuples
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("/"))     // start filter
	for _, r := range "anne" {
		m, _ = m.Update(key(string(r)))
	}
	render(t, m, "filtering tuples")
	m, _ = m.Update(key("esc")) // clear filter
	render(t, m, "filter cleared")
}

func TestQueryForm(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6"))     // Query
	m, _ = m.Update(key("enter")) // descend -> editing (check)
	m, _ = m.Update(key("tab"))   // switch to list-objects, still editing
	for _, r := range "document" {
		m, _ = m.Update(key(string(r)))
	}
	render(t, m, "query editing")
	m, _ = m.Update(key("esc")) // cancel editing
	m, _ = m.Update(queryResultMsg{title: "Check", lines: []string{"user:anne viewer document:roadmap"}, ok: true, badge: true})
	render(t, m, "query result")
}

func TestCreateStoreForm(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2"))     // Stores
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("a"))     // create form
	render(t, m, "create store form")
	for _, r := range "newstore" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("esc")) // cancel
	render(t, m, "create store cancelled")
}

func TestWriteTupleForm(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("4"))     // Tuples
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("a"))     // write form
	render(t, m, "write tuple form")
	m, _ = m.Update(key("esc"))
	render(t, m, "write tuple cancelled")
}

func TestAssertionsRun(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(assertTestMsg{
		results: []assertResult{{ran: true, label: "user:anne viewer document:roadmap", expected: true, got: true, pass: true}},
		passed:  1, total: 1,
	})
	render(t, m, "assertions results")
}

func TestAssertionAddFlow(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7")) // Assertions
	m, _ = m.Update(key("a")) // add form
	if mod := m.(Model); mod.formKind != formWriteAssertion || mod.assertEditing != nil {
		t.Fatalf("a should open the add form; got kind=%d editing=%v", mod.formKind, mod.assertEditing)
	}
	for _, r := range "user:zed" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("tab"))
	for _, r := range "admin" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("tab"))
	for _, r := range "repo:x" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("tab")) // Expect toggle (starts Allowed)
	m, _ = m.Update(key(" "))   // flip to Denied
	m, _ = m.Update(key("tab")) // -> context switch (leave off)
	m, cmd := m.Update(key("enter"))
	if mod := m.(Model); mod.formKind != formNone {
		t.Fatal("submitting the form should close it")
	}
	if cmd == nil {
		t.Fatal("submitting should trigger the assertion write")
	}
}

func TestAssertionEditPrefill(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("e")) // edit the selected (only) assertion
	mod := m.(Model)
	if mod.formKind != formWriteAssertion || mod.assertEditing == nil {
		t.Fatalf("e should open the edit form; got kind=%d editing=%v", mod.formKind, mod.assertEditing)
	}
	got := mod.form.Values()
	want := []string{"user:anne", "viewer", "document:roadmap", "true"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("prefill[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestAssertionRunOneSetsBadge(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(assertOneMsg{idx: 0, result: assertResult{ran: true, expected: true, got: false, pass: false}})
	mod := m.(Model)
	if len(mod.assertResults) != 1 || !mod.assertResults[0].ran {
		t.Fatal("assertOneMsg should record the row's result")
	}
	if body := stripANSIView(mod.viewString()); !strings.Contains(body, "FAIL") {
		t.Fatalf("body should show the FAIL badge; got:\n%s", body)
	}
}

func TestAssertionDeleteWrites(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("d")) // request delete: opens the confirmation modal
	if m.(Model).confirm == nil {
		t.Fatal("d should open the delete-confirmation modal")
	}
	_, cmd := m.Update(key("y")) // explicit y confirms: triggers the write
	if cmd == nil {
		t.Fatal("confirming should trigger a write with the assertion removed")
	}
}

// skipBackgroundMsg filters out the cursor-blink and animation-tick messages
// that would otherwise loop forever (or block on a timer) while pumping.
func skipBackgroundMsg(msg tea.Msg) bool {
	switch msg.(type) {
	case spinner.TickMsg, cursor.BlinkMsg:
		return true
	}
	if rt := reflect.TypeOf(msg); rt != nil && strings.Contains(rt.PkgPath(), "/cursor") {
		return true // cursor's unexported initialBlinkMsg
	}
	return false
}

// collectCmd runs a command (recursing into batches) and enqueues the resulting
// messages, mimicking the Bubble Tea runtime so async command results actually
// flow back into the model. It gives up on a command that doesn't return within
// 40ms: the long timer commands we'd discard anyway (cursor blink, ambient
// drift) block for far longer, so abandoning them keeps the pump fast.
func collectCmd(cmd tea.Cmd, queue *[]tea.Msg) { collectLate(cmd, queue, nil) }

// collectLate is collectCmd that, when late is non-nil, keeps each command it
// gave up on there, so drive can still take its result.
func collectLate(cmd tea.Cmd, queue *[]tea.Msg, late *[]chan tea.Msg) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		enqueueMsg(msg, queue, late)
	case <-time.After(40 * time.Millisecond):
		if late != nil {
			*late = append(*late, done)
		}
	}
}

// enqueueMsg queues what a command returned: a batch's commands run in turn,
// and nil and background messages are dropped.
func enqueueMsg(msg tea.Msg, queue *[]tea.Msg, late *[]chan tea.Msg) {
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			collectLate(c, queue, late)
		}
	case nil:
	default:
		if !skipBackgroundMsg(msg) {
			*queue = append(*queue, msg)
		}
	}
}

// pump feeds messages into the model and keeps processing every follow-up
// command until the model settles, returning the final model.
func pump(t *testing.T, m tea.Model, msgs ...tea.Msg) tea.Model {
	t.Helper()
	return drive(t, m, msgs, nil, "", nil)
}

// pumpUntil pumps like pump, then keeps feeding in the results of the commands
// pump gave up on until done holds, failing the test after 10s with what it was
// waiting for. A step that waits on a test server needs it: on a loaded runner
// the round trip can outlast collectCmd's 40ms, and pump alone drops the reply.
func pumpUntil(t *testing.T, m tea.Model, what string, done func(Model) bool, msgs ...tea.Msg) tea.Model {
	t.Helper()
	return drive(t, m, msgs, nil, what, done)
}

// drive runs cmd, then feeds the queue and every follow-up command into m until
// the model settles and, when done is set, until done holds.
func drive(t *testing.T, m tea.Model, queue []tea.Msg, cmd tea.Cmd, what string, done func(Model) bool) tea.Model {
	t.Helper()
	var late []chan tea.Msg
	keep := &late
	if done == nil {
		keep = nil
	}
	collectLate(cmd, &queue, keep)
	deadline := time.Now().Add(10 * time.Second)
	for n := 0; ; {
		for len(queue) > 0 {
			if n++; n > 1000 {
				t.Fatal("pump did not settle")
			}
			msg := queue[0]
			queue = queue[1:]
			var c tea.Cmd
			m, c = m.Update(msg)
			collectLate(c, &queue, keep)
		}
		if done == nil || done(m.(Model)) {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after 10s waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
		waiting := late
		late = nil
		for _, ch := range waiting {
			select {
			case msg := <-ch:
				enqueueMsg(msg, &queue, keep)
			default:
				late = append(late, ch)
			}
		}
	}
}

// startCmds runs cmd and every command in its batches in the background
// without feeding the results back, for a test that only needs the requests
// they send to reach the server.
func startCmds(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				startCmds(c)
			}
		}
	}()
}

// waitFor polls cond until it holds, failing the test after 10s with what it
// was waiting for.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after 10s waiting for %s", what)
		}
	}
}

// TestQueryFormEnterNavigationRunsCheck types into all three check fields,
// advancing with enter, and asserts the form completed and dispatched a check carrying every typed value.
func TestQueryFormEnterNavigationRunsCheck(t *testing.T) {
	var got struct{ user, relation, object string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/check") {
			var body struct {
				TupleKey struct {
					User     string `json:"user"`
					Relation string `json:"relation"`
					Object   string `json:"object"`
				} `json:"tuple_key"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			got.user = body.TupleKey.User
			got.relation = body.TupleKey.Relation
			got.object = body.TupleKey.Object
			_, _ = w.Write([]byte(`{"allowed":true}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	cl, _ := openfga.NewClient(srv.URL)
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mdl := newModel(context.Background(), a, cl, "store-1", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}}})

	m, _ = m.Update(key("6")) // Query section (default mode: check)
	m, _ = m.Update(key("i")) // a digit jump lands on the panel without editing
	if !m.(Model).editing {
		t.Fatal("expected the query form to be in editing mode")
	}

	for _, r := range "user:anne" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter")) // -> relation field
	for _, r := range "viewer" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter")) // -> object field
	for _, r := range "document:roadmap" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter"))                                                                     // -> context toggle (off, last field)
	m = pumpUntil(t, m, "the check result", func(m Model) bool { return m.hasResult }, key("enter")) // submit from the last field

	mod := m.(Model)
	if !mod.editing {
		t.Error("after running a query the form should stay in editing mode for immediate re-typing")
	}
	if got.user != "user:anne" || got.relation != "viewer" || got.object != "document:roadmap" {
		t.Errorf("check received user=%q relation=%q object=%q — field navigation lost values",
			got.user, got.relation, got.object)
	}
	if !mod.hasResult || !mod.result.ok {
		t.Errorf("expected an allowed check result; hasResult=%v ok=%v", mod.hasResult, mod.result.ok)
	}
}

// TestQueryEntersEditOnFirstField verifies that i starts editing the first
// field, and that down / up then move between fields without changing the mode.
func TestQueryEntersEditOnFirstField(t *testing.T) {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mdl := newModel(context.Background(), a, cl, "store-1", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 96, Height: 26})
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}}})
	m, _ = m.Update(key("6")) // jump to the section and focus its panel
	m, _ = m.Update(key("i")) // a jump does not edit; i starts editing the first field

	mod := m.(Model)
	if !mod.editing {
		t.Fatal("i in the query panel should begin editing the first field")
	}
	if queryModes[mod.qmode] != "check" {
		t.Fatalf("panel should open on the default mode; got %q", queryModes[mod.qmode])
	}
	for _, r := range "user:anne" {
		m = pump(t, m, key(string(r)))
	}
	if got := m.(Model).qform.Values()[0]; got != "user:anne" {
		t.Fatalf("first field = %q, want %q (typing not captured on entry)", got, "user:anne")
	}

	// down moves to the next field, as tab does, and leaves the mode alone.
	m = pump(t, m, key("down"))
	mod = m.(Model)
	if !mod.editing || queryModes[mod.qmode] != "check" || mod.qform.FocusedIndex() != 1 {
		t.Fatalf("down: editing=%v mode=%q focus=%d, want editing check on field 1", mod.editing, queryModes[mod.qmode], mod.qform.FocusedIndex())
	}

	// up reverses the direction.
	m = pump(t, m, key("up"))
	if got := m.(Model).qform.FocusedIndex(); got != 0 {
		t.Fatalf("up should go back to field 0, got %d", got)
	}
}

// TestHistoryCapsAtFive pushes 7 entries and checks the history is capped at
// 5, newest first (the most recently pushed entry lands at index 0, and the
// oldest surviving entry — the third pushed, since the first two are
// evicted — lands at index 4).
func TestHistoryCapsAtFive(t *testing.T) {
	mod := newTestModel().(Model)
	for i := 0; i < 7; i++ {
		mod.pushHistory(histEntry{mode: "check", vals: [3]string{"user:" + itoa(i)}, ok: i%2 == 0, ms: int64(i)})
	}
	if len(mod.history) != 5 {
		t.Fatalf("history len = %d, want 5", len(mod.history))
	}
	if mod.history[0].ms != 6 {
		t.Errorf("history[0].ms = %d, want 6 (newest pushed first)", mod.history[0].ms)
	}
	if mod.history[4].ms != 2 {
		t.Errorf("history[4].ms = %d, want 2 (oldest surviving entry)", mod.history[4].ms)
	}
}

// TestCheckCmdRecordsLatencyAndVals drives checkCmd directly against a slow
// mock server and asserts the returned message carries both the measured
// latency and the three values the query ran with.
func TestCheckCmdRecordsLatencyAndVals(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(`{"allowed":true}`))
	}))
	defer srv.Close()

	cl, _ := openfga.NewClient(srv.URL)
	cmd := checkCmd(context.Background(), cl, "store-1", "model-1", "user:anne", "viewer", "document:roadmap", queryCtx{}, 1)
	msg, ok := cmd().(queryResultMsg)
	if !ok {
		t.Fatal("checkCmd should return a queryResultMsg")
	}
	if msg.ms < 5 {
		t.Errorf("ms = %d, want >= 5 (server slept 5ms)", msg.ms)
	}
	want := [3]string{"user:anne", "viewer", "document:roadmap"}
	if msg.vals != want {
		t.Errorf("vals = %v, want %v", msg.vals, want)
	}
	// The selected model id must be pinned into the Check request.
	if !strings.Contains(string(gotBody), `"authorization_model_id":"model-1"`) {
		t.Errorf("check request missing model id; body = %s", gotBody)
	}
}

// TestVerdictFlashClearsAfterOneTick verifies a badge result sets the
// one-frame flash and schedules its own clear, and that the clear does not
// re-arm — mirroring the section fade, which also ends without re-arming.
func TestVerdictFlashClearsAfterOneTick(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6")) // Query
	m, cmd := m.Update(queryResultMsg{lines: []string{"user:anne viewer document:roadmap"}, ok: true, badge: true})
	mod := m.(Model)
	if !mod.flash {
		t.Fatal("a badge result should set flash=true")
	}
	if cmd == nil {
		t.Fatal("a badge result should schedule the flash-clear tick")
	}

	m2, cmd2 := mod.Update(flashMsg{})
	final := m2.(Model)
	if final.flash {
		t.Error("flashMsg should clear flash")
	}
	if cmd2 != nil {
		t.Error("flashMsg should not re-arm")
	}
}

// TestDigitKeyJumpsSectionInsteadOfRerunning drives a full check through the
// form so real history exists, then presses "1" in the Query section (not
// editing) and asserts it now jumps to Profiles (section index 0) rather
// than rerunning the history entry that binding used to own.
func TestDigitKeyJumpsSectionInsteadOfRerunning(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/check") {
			hits++
			_, _ = w.Write([]byte(`{"allowed":true}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	cl, _ := openfga.NewClient(srv.URL)
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mdl := newModel(context.Background(), a, cl, "store-1", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}}})

	m, _ = m.Update(key("6")) // Query section
	m, _ = m.Update(key("i")) // start editing
	for _, r := range "user:anne" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter")) // -> relation field
	for _, r := range "viewer" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter")) // -> object field
	for _, r := range "document:roadmap" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter"))                                                                           // -> context toggle (off, last field)
	m = pumpUntil(t, m, "the first run's result", func(m Model) bool { return m.hasResult }, key("enter")) // first run

	mod := m.(Model)
	if len(mod.history) != 1 {
		t.Fatalf("history len after first run = %d, want 1", len(mod.history))
	}
	if hits != 1 {
		t.Fatalf("server hits after first run = %d, want 1", hits)
	}

	// A query leaves editing on for immediate re-typing; esc drops to the panel
	// layer where digit jumps now live.
	var mq tea.Model = mod
	mq, _ = mq.Update(key("esc"))
	m2 := pump(t, mq.(Model), key("1")) // jump to Profiles, not a rerun
	mod2 := m2.(Model)
	if hits != 1 {
		t.Errorf("server hits after digit press = %d, want 1 (digit must not rerun the check)", hits)
	}
	if mod2.section != secProfiles {
		t.Errorf("digit should jump to Profiles; got %v", mod2.section)
	}
	if len(mod2.history) != 1 {
		t.Errorf("history len after digit press = %d, want 1 (unchanged)", len(mod2.history))
	}
}

// TestQueryDigitJumpsSectionWithoutHistory verifies that inside the Query
// panel a digit jumps sections even when there is no history to have
// addressed under the old binding.
func TestQueryDigitJumpsSectionWithoutHistory(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6"))     // Query, no history yet
	m, _ = m.Update(key("enter")) // descend into the panel (starts editing)
	m, _ = m.Update(key("esc"))   // drop editing, stay on the panel layer
	m, _ = m.Update(key("1"))     // jump to Profiles
	mod := m.(Model)
	if mod.section != secProfiles {
		t.Errorf("digit in the panel should jump to Profiles; got %v", mod.section)
	}
}

// TestDigitTypesIntoQueryFormFieldWhileEditing guards the invariant that
// keeps the global digit-jump guard from eating user input: handleKey routes
// to handleQueryForm before the digit-jump check runs, so a digit typed
// while editing a query field lands as a character, not a section jump.
func TestDigitTypesIntoQueryFormFieldWhileEditing(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6")) // Query section
	m, _ = m.Update(key("i")) // start editing
	m = pump(t, m, key("2"))
	mod := m.(Model)
	if mod.section != secQuery {
		t.Fatalf("typing a digit while editing must not jump sections; got %v", mod.section)
	}
	if got := mod.qform.Values()[0]; got != "2" {
		t.Fatalf("digit should have been typed into the field, got %q", got)
	}
}

// TestDigitJumpClosesStaleResolutionTree reproduces a leak the unconditional
// digit-jump guard opened up: showRes (the resolution-tree sub-mode) used to
// be unreachable from a digit press because digits were excluded in
// secQuery. Now that digits jump from every panel, leaving secQuery with the
// tree open must close it — otherwise re-entering finds queryBody() still
// rendering the stale tree ahead of the editing form.
func TestDigitJumpClosesStaleResolutionTree(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secQuery
	m.focus = shell.FocusPanel
	m.showRes = true
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}

	var tm tea.Model = m
	tm, _ = tm.Update(key("2")) // jump away to Stores
	if tm.(Model).showRes {
		t.Fatal("jumping away from Tuple Queries should close its resolution tree")
	}
	tm, _ = tm.Update(key("6")) // jump back to Tuple Queries, still panel focus
	if tm.(Model).showRes {
		t.Fatal("jumping back into Tuple Queries should not resurrect a stale resolution tree")
	}
}

// TestSelfDigitJumpClosesStaleResolutionTree covers the case the two
// section-changing tests around it cannot reach: pressing Tuple Queries' own
// digit while sitting in Tuple Queries. onEnterSection re-enters the query
// form regardless of whether the section actually changed, so a showRes clear
// guarded on "the section changed" left the stale tree painted over a focused,
// invisible form.
func TestSelfDigitJumpClosesStaleResolutionTree(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secQuery
	m.focus = shell.FocusPanel
	m.showRes = true
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}

	var tm tea.Model = m
	tm, _ = tm.Update(key("6")) // secQuery's own digit, the one its tab advertises
	mod := tm.(Model)
	if mod.showRes {
		t.Fatal("pressing the current section's own digit must close its resolution tree, not render it over the form")
	}
}

// TestCommandPaletteJumpClosesStaleResolutionTree covers the same leak as
// TestDigitJumpClosesStaleResolutionTree, reached through ctrl+k instead of a
// digit: the palette's "enter" handler used to be a second, independent
// implementation of "jump to a section" that never cleared showRes.
func TestCommandPaletteJumpClosesStaleResolutionTree(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secQuery
	m.focus = shell.FocusPanel
	m.showRes = true
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}

	openPalette := func(m Model) Model {
		var tm tea.Model = m
		tm, _ = tm.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		return tm.(Model)
	}
	choose := func(m Model, idx int) Model {
		m.paletteList.SelectIndex(idx)
		var tm tea.Model = m
		tm, _ = tm.Update(key("enter"))
		return tm.(Model)
	}

	m = openPalette(m)
	m = choose(m, int(secStores)) // "Go to Stores"
	if m.showRes {
		t.Fatal("jumping away via the palette should close the resolution tree")
	}

	m = openPalette(m)
	m = choose(m, int(secQuery)) // "Go to Tuple Queries"
	if m.showRes {
		t.Fatal("jumping back via the palette should not resurrect a stale resolution tree")
	}
}

// TestQueryBodyRendersNonBadgeResultInCard verifies list-objects/list-users
// results (badge=false) still render their title+bullets, under the same
// "Result" section header as badge results.
func TestQueryBodyRendersNonBadgeResultInCard(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6"))     // Query
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("m"))     // cycle to list-objects
	m, _ = m.Update(stackedSize)  // the two-column screen draws no title
	m, _ = m.Update(queryResultMsg{title: "objects", lines: []string{"document:roadmap"}})
	plain := stripANSIView(m.(Model).viewString())
	if !strings.Contains(plain, "objects") || !strings.Contains(plain, "document:roadmap") {
		t.Error("non-badge result should render title+bullets in the query body")
	}
}

// TestGraphSpringScrollSettles drives the spring-scroll animation and verifies
// the viewport reaches the requested offset and the clock settles.
func TestGraphSpringScrollSettles(t *testing.T) {
	// A tall real diagram (so content swapped in by hand would not survive
	// a re-render, as on every card-rise frame).
	m := loadedFocused(stressGraph(t))

	enableMotion(t) // after navigating: the section fade's tick is not pumped here
	mod := m.(Model)
	target := mod.graphMaxOffset()
	if target == 0 {
		t.Fatal("expected a scrollable graph viewport")
	}

	// "end" springs the viewport to the bottom. Step the frames directly rather
	// than through pump: each frame arrives as a 16ms tea.Tick, and pump's
	// collectCmd abandons any command that takes longer than 40ms, so on a loaded
	// runner a single late frame drops the tick and strands the spring short of
	// its target. The spring is deterministic (fixed dt), so feeding frames
	// straight in settles in a fixed count with no wall clock involved.
	var m2 tea.Model = mod
	m2, cmd := m2.Update(key("end"))
	m2 = driveFrames(m2, cmd, 600, func(m Model) bool { return !m.clock.Animating() })

	final := m2.(Model)
	if final.clock.Animating() {
		t.Error("animation should have settled")
	}
	if final.graphVP.YOffset() != target {
		t.Errorf("YOffset = %d, want %d", final.graphVP.YOffset(), target)
	}
}

func TestCreateStoreRendersAsOverlay(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2")) // Stores
	m, _ = m.Update(key("a")) // create form -> overlay
	plain := stripANSIView(m.(Model).viewString())
	if !strings.Contains(plain, "Create Store") {
		t.Error("overlay should show the dialog title")
	}
	if !strings.Contains(plain, "Stores") {
		t.Error("the sidebar nav should stay visible, dimmed, behind the dialog")
	}
	if !strings.Contains(plain, "◆ ofga") {
		t.Error("the top bar should still be visible behind the dialog")
	}
}

func TestCommandPaletteJumpsToSection(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2")) // Stores
	m, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if !m.(Model).paletteOpen {
		t.Fatal("ctrl+k should open the command palette")
	}
	if !strings.Contains(stripANSIView(m.(Model).viewString()), "Add tuple") {
		t.Error("palette overlay should be visible")
	}
	m, _ = m.Update(key("esc"))
	if m.(Model).paletteOpen {
		t.Error("esc should close the palette")
	}
}

// TestCommandPaletteDialogCornersStayOnScreen guards against the palette
// dialog growing taller than the terminal: if its list is sized to the full
// main-pane budget instead of the dialog's own interior budget, the dialog's
// total height (list + hint + title/blank + border) exceeds the terminal
// height and the modal's rounded corners clip off-screen.
func TestCommandPaletteDialogCornersStayOnScreen(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if !m.(Model).paletteOpen {
		t.Fatal("ctrl+k should open the command palette")
	}
	view := m.(Model).viewString()
	hasTop, hasBottom := strings.Contains(view, "╭"), strings.Contains(view, "╰")
	if !hasTop || !hasBottom {
		t.Fatalf("dialog corners must both be on screen: top=%v bottom=%v", hasTop, hasBottom)
	}
}

// stripANSIView is the text of a drawn view, without colours or region marks.
func stripANSIView(s string) string { return ansi.Strip(s) }

// TestQueryDashboardHeightCapKeepsStatusBarVisible guards against the query
// dashboard (mode chip + form + result card + history strip) growing taller
// than the available content area on short terminals: renderMain doesn't cap
// its content height, so an over-tall body pushed the status bar off the
// bottom of the frame (clampFrame truncates the tail, not the overflowing
// section). At 100x12 the uncapped body is tall enough to trigger it.
func TestQueryDashboardHeightCapKeepsStatusBarVisible(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	m, _ = m.Update(key("6")) // Query
	m, _ = m.Update(key("esc"))
	m, _ = m.Update(key("esc")) // back to the sidebar, where "q quit" is advertised

	mod := m.(Model)
	for i := 0; i < 5; i++ {
		mod.pushHistory(histEntry{mode: "check", vals: [3]string{"user:anne", "viewer", "document:" + itoa(i)}, ok: true, ms: int64(i)})
	}
	mod.hasResult = true
	mod.result = queryResultMsg{title: "Check", lines: []string{"user:anne viewer document:roadmap"}, ok: true, badge: true, ms: 12}

	view := stripANSIView(mod.viewString())
	lines := strings.Split(view, "\n")
	if len(lines) != 12 {
		t.Fatalf("frame has %d lines, want 12 (height)", len(lines))
	}
	last := lines[len(lines)-1]
	if strings.TrimSpace(last) == "" {
		t.Fatalf("status bar missing from the final frame line at height 12")
	}
	if w := lipgloss.Width(last); w > 100 {
		t.Errorf("status bar is %d wide, want <= 100: %q", w, last)
	}
	if !strings.Contains(last, "q quit") {
		t.Errorf("status bar must keep its exit hint at height 12: %q", last)
	}
}

func TestQueryBodyShowsModeChipAndResult(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6")) // Query
	m, _ = m.Update(queryResultMsg{title: "Check", lines: []string{"user:anne viewer document:roadmap"}, ok: true, badge: true})
	plain := stripANSIView(m.(Model).viewString())
	if !strings.Contains(plain, "check") {
		t.Error("query body should show the mode chip")
	}
	if !strings.Contains(plain, "ALLOWED") {
		t.Error("query body should show the check result above the input")
	}
}

// stackedSize is a terminal one column short of Tuple Queries' two-column screen.
var stackedSize = tea.WindowSizeMsg{Width: 89, Height: 32}

// TestQueryBodyUsesSubLabels verifies the stacked query body's result and history
// blocks sit under plain dim "Result"/"Recent" sub-labels (no rule, no box),
// and that nothing in the body paints a background but the mode in use, the
// verdict and the fields' surface: the history chips are foreground-only.
func TestQueryBodyUsesSubLabels(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6")) // Query
	m, _ = m.Update(stackedSize)
	m, _ = m.Update(queryResultMsg{title: "Check", lines: []string{"user:anne viewer document:roadmap"}, ok: true, badge: true})
	mm := m.(Model)
	mm.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, ok: true}}
	raw := mm.queryBody()
	plain := stripANSIView(raw)
	// The mode strip's fill and the ALLOWED/DENIED status badge are painted on
	// purpose.
	raw = raw[strings.Index(raw, "\n"):]
	if i := strings.Index(raw, "ALLOWED"); i >= 0 {
		raw = raw[:strings.LastIndex(raw[:i], "\n")] + raw[i+strings.Index(raw[i:], "\n"):]
	}
	for _, label := range []string{"Result", "Recent"} {
		found := false
		for _, l := range strings.Split(plain, "\n") {
			if strings.TrimSpace(l) == label {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q must be a plain sub-label on its own line:\n%s", label, plain)
		}
	}
	if strings.Contains(plain, "─") {
		t.Fatalf("no rule in the query body:\n%s", plain)
	}
	// The fields stand on a surface of their own.
	surface, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.BgRaised).Render("|"), "|")
	form, below, found := strings.Cut(hit.Strip(raw), "Result")
	if !found {
		t.Fatalf("no result below the form:\n%q", raw)
	}
	raw = strings.ReplaceAll(form, surface, "") + below
	if strings.Contains(raw, "\x1b[48;") || strings.Contains(raw, ";48;") {
		t.Fatalf("query body paints a background:\n%q", raw)
	}
	if strings.Contains(plain, "╭") {
		t.Fatal("query body must not contain boxes")
	}
}

// TestVerdictFlashGatedOnBadge verifies the verdict flash tint (green/red) is
// only applied to badge results. With correct gating, flash only changes the tint
// when badge=true; flash must not affect non-badge renders. The test compares
// unstripped queryBody() output to detect ANSI color differences.
func TestVerdictFlashGatedOnBadge(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6")) // Query
	m, _ = m.Update(stackedSize)
	mod := m.(Model)

	// Case 1: non-badge result with flash on/off must render identically.
	// With correct gating, flash only applies tint when badge=true, so a non-badge
	// result should ignore flash and produce the same string both ways.
	mod.hasResult = true
	mod.result = queryResultMsg{badge: false, title: "objects", lines: []string{"document:a"}}

	mod.flash = true
	a := mod.queryBody()

	mod.flash = false
	b := mod.queryBody()

	if a != b {
		t.Fatalf("non-badge result must be identical with and without flash\nwith flash=true:\n%s\n\nwith flash=false:\n%s", a, b)
	}

	// Case 2: badge denied result with flash on/off must render differently.
	// With correct gating, flash=true applies red tint to denied badge results,
	// changing the ANSI codes in the Result header, so the strings must differ.
	mod.result = queryResultMsg{badge: true, ok: false, title: "Check", lines: []string{}}

	mod.flash = true
	c := mod.queryBody()

	mod.flash = false
	d := mod.queryBody()

	if c == d {
		t.Fatalf("badge denied result must differ with and without flash; both produced:\n%s", c)
	}
}

// TestGraphViewportScrollOffsetsPreservedOnResize verifies that when the viewport
// is resized, the scroll offset is preserved via SetWidth/SetHeight instead of
// recreating the viewport.
func TestGraphViewportScrollOffsetsPreservedOnResize(t *testing.T) {
	m := newTestModel()
	// One type with many relations. The graph lays its card out in columns that
	// fit the viewport height, so the canvas is wider than the pane and the
	// offset to preserve is the horizontal one.
	rels := map[string]openfga.Userset{}
	meta := map[string]openfga.RelationMetadata{}
	for i := 0; i < 80; i++ {
		r := fmt.Sprintf("r%d", i)
		rels[r] = openfga.This()
		meta[r] = openfga.RelationMetadata{DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}}
	}
	tall := fga.ParseModel(&openfga.AuthorizationModel{ID: "tall", SchemaVersion: "1.1", TypeDefinitions: []openfga.TypeDefinition{
		{Type: "user"},
		{Type: "doc", Relations: rels, Metadata: &openfga.Metadata{Relations: meta}},
	}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 16})
	m, _ = m.Update(modelLoadedMsg{modelID: "tall", graph: tall})
	m, _ = m.Update(key("3"))     // Model section (graph view)
	m, _ = m.Update(key("enter")) // focus the pane
	m, _ = m.Update(key("enter")) // expand the card; collapsed it fits the pane

	mod := m.(Model)

	// Scroll to a nonzero offset.
	mod.graphVP.ScrollRight(2)
	originalOffset := mod.graphVP.XOffset()
	if originalOffset == 0 {
		t.Fatal("canvas not wider than the viewport, cannot test offset preservation")
	}

	// Resize the terminal. The resize should use SetWidth/SetHeight to preserve
	// the scroll offset, not recreate the viewport. Only the height changes: a
	// new width brings the selected card back into view.
	var m2 tea.Model = mod
	m2, _ = m2.Update(tea.WindowSizeMsg{Width: 110, Height: 17})

	// Verify the scroll offset is preserved.
	resized := m2.(Model)
	if resized.graphVP.XOffset() != originalOffset {
		t.Errorf("XOffset after resize = %d, want %d (width check should have taken SetWidth/SetHeight path)",
			resized.graphVP.XOffset(), originalOffset)
	}
}

// TestQueryHistoryRecordsMessageMode verifies that the query history entry
// records the mode from the completed message, not the live UI state. This
// regression test catches mode-mismatch bugs where pressing "m" (mode cycle)
// while a query is in flight causes the history entry to record the wrong mode.
func TestQueryHistoryRecordsMessageMode(t *testing.T) {
	m := newTestModel()
	mod := m.(Model)

	// Set the model's qmode to 1 (list-objects).
	mod.qmode = 1

	// Deliver a check result (mode "check") while qmode is 1 (list-objects).
	// The history entry should record mode: "check" from the message, not the live qmode.
	m, _ = mod.Update(queryResultMsg{
		badge: true,
		ok:    true,
		mode:  "check",
		vals:  [3]string{"user:anne", "viewer", "document:roadmap"},
		ms:    42,
	})

	final := m.(Model)
	if len(final.history) != 1 {
		t.Fatalf("history len = %d, want 1", len(final.history))
	}
	if final.history[0].mode != "check" {
		t.Errorf("history[0].mode = %q, want \"check\" (should come from message, not live qmode %d)", final.history[0].mode, final.qmode)
	}
	if final.history[0].ok != true {
		t.Errorf("history[0].ok = %v, want true", final.history[0].ok)
	}
	if final.history[0].ms != 42 {
		t.Errorf("history[0].ms = %d, want 42", final.history[0].ms)
	}
}

// TestMasterDetailSplitsWidth verifies masterDetail joins the list and the
// preview card into a single row that fills the requested width.
func TestMasterDetailSplitsWidth(t *testing.T) {
	out := ansi.Strip(masterDetail("L", "R", 40, 100, 10))
	first := strings.Split(out, "\n")[0]
	if lipgloss.Width(first) < 90 {
		t.Fatalf("master-detail should fill width, got %d", lipgloss.Width(first))
	}
}

// The detail pane starts a two-column gutter after the list pane.
func TestMasterDetailLeavesAGutter(t *testing.T) {
	out := ansi.Strip(masterDetail("LLL", "RRR", 20, 60, 3))
	first := strings.Split(out, "\n")[0]
	if want := "LLL" + strings.Repeat(" ", 19) + "RRR"; !strings.HasPrefix(first, want) {
		t.Errorf("row = %q, want prefix %q", first, want)
	}
}

// TestMasterDetailRealListContentFits verifies that a real list rendered at
// the split's list-pane width (splitListWidth) fits the box masterDetail
// wraps it in. If the list were instead sized to the full section width (as
// resize() used to do), its rows would already be padded to that full
// width; masterDetail's narrower Width(lw) box would then word-wrap those
// over-wide rows, mangling titles mid-word and pushing the total line count
// past the requested height (lipgloss's Height() pads short content but
// does not truncate content that's already too tall).
func TestMasterDetailRealListContentFits(t *testing.T) {
	l := uilist.New()
	l.SetItems([]uilist.Item{
		{TitleText: "alpha", DescText: "first store"},
		{TitleText: "a very long store name that just keeps going and going", DescText: "second store"},
		{TitleText: "gamma", DescText: "third store"},
	})
	l.SetSize(splitListWidth(100), 10)

	out := ansi.Strip(masterDetail(l.View(), "PREVIEW", splitListWidth(100), 100, 10))
	lines := strings.Split(out, "\n")
	if len(lines) > 10 {
		t.Fatalf("masterDetail output has %d lines, want <= 10 (height budget overflow): %d", len(lines), len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 100 {
			t.Errorf("line %d width = %d, want <= 100: %q", i, w, line)
		}
	}
}

// TestEmptyStateIsInline verifies an empty stores section renders its hint
// inline under the section header rather than centered with lipgloss.Place
// (which padded the hint with many blank rows).
func TestEmptyStateIsInline(t *testing.T) {
	mod := newTestModel().(Model)
	mod.section = secStores
	mod.stores = nil
	body := stripANSIView(mod.sectionBody())
	if strings.Contains(body, "\n\n\n\n\n\n\n\n") {
		t.Fatal("empty state must be inline under the header, not centered")
	}
	if !strings.Contains(body, "No stores yet") {
		t.Fatal("empty state copy missing")
	}
}

// TestArrowKeysSwitchSections verifies that up/down in the sidebar cycle
// sections, wrapping at both ends. Left/right no longer move sections: right
// enters the panel and left is inert.
func TestArrowKeysSwitchSections(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("down"))
	if got := m.(Model).section; got != secStores {
		t.Fatalf("down arrow: section = %v, want secStores", got)
	}
	m, _ = m.Update(key("up"))
	if got := m.(Model).section; got != secProfiles {
		t.Fatalf("up arrow: section = %v, want secProfiles", got)
	}
	// wraps backward from the first section (Profiles) to the last
	m, _ = m.Update(key("up"))
	if got := m.(Model).section; got != secAPILogs {
		t.Fatalf("up arrow wrap: section = %v, want secAPILogs", got)
	}
}

// TestArrowKeysSwitchSectionsFromModel verifies down moves on from a section
// other than the default Profiles tab too.
func TestArrowKeysSwitchSectionsFromModel(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key("down")) // Model
	if got := m.(Model).section; got != secModel {
		t.Fatalf("section = %v, want secModel", got)
	}
	m, _ = m.Update(key("down"))
	if got := m.(Model).section; got != secTuples {
		t.Fatalf("down arrow from secModel: section = %v, want secTuples", got)
	}
}

// TestArrowsDoNotSwitchSectionsDuringTakeoverForm verifies that left/right
// arrows are captured by an open takeover form (create-store) instead of
// switching sections, mirroring TestArrowsStayCursorMovementWhileEditing's
// coverage of the query form.
func TestArrowsDoNotSwitchSectionsDuringTakeoverForm(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2")) // Stores
	m, _ = m.Update(key("a")) // create store form -> takeover
	m2, _ := m.Update(key("left"))
	if m2.(Model).section != secStores {
		t.Fatal("left arrow while a takeover form is open must not switch sections")
	}
}

// TestArrowsStayCursorMovementWhileEditing verifies that once the query form
// is in editing mode, left/right move the field cursor instead of switching
// sections (the query-form guard in handleKey returns before the global
// switch that owns arrow-key section navigation).
func TestArrowsStayCursorMovementWhileEditing(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("6"))     // Query section
	m, _ = m.Update(key("enter")) // descend -> editing the first field
	if !m.(Model).editing {
		t.Fatal("expected the query form to be in editing mode")
	}
	m2, _ := m.Update(key("left"))
	if m2.(Model).section != secQuery {
		t.Fatal("left arrow while editing must not switch sections")
	}
}

// TestShiftArrowsPanModelGraph verifies that shift+down scrolls the Model
// graph viewport rather than switching sections. The scroll is spring
// animated, so the change is only observable after pumping graph ticks
// (see TestGraphSpringScrollSettles for the same pattern).
func TestShiftArrowsPanModelGraph(t *testing.T) {
	// A tall real diagram: the graph re-renders on every frame,
	// so content swapped in by hand would not survive.
	m := loadedFocused(stressGraph(t))

	enableMotion(t) // after navigating: the section fade's tick is not pumped here
	mod := m.(Model)
	before := mod.graphVP.YOffset()

	// Step the spring frames directly, as TestGraphSpringScrollSettles does:
	// through pump, one 16ms frame that a loaded runner delivers past
	// collectCmd's 40ms drops the tick and leaves the viewport where it was.
	var m2 tea.Model = mod
	m2, cmd := m2.Update(key("shift+down"))
	m2 = driveFrames(m2, cmd, 600, func(m Model) bool { return !m.clock.Animating() })

	final := m2.(Model)
	if got := final.graphVP.YOffset(); got == before {
		t.Fatal("shift+down must pan the graph")
	}
}

// TestAssertionWriteErrorShowsDialog verifies an API failure writing assertions
// opens a centered, dismissible error modal and stays out of the footer.
func TestAssertionWriteErrorShowsDialog(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("7"))     // Assertions
	m, _ = m.Update(key("enter")) // descend

	m, _ = m.Update(assertionsWrittenMsg{err: errors.New("boom: relation not defined")})
	mod := m.(Model)
	if mod.formErr == "" {
		t.Fatal("write error should populate the error modal")
	}
	if mod.status != "" {
		t.Errorf("api error must stay out of the footer; status = %q", mod.status)
	}
	title, body := mod.dialogContent()
	if title != "Error" || !strings.Contains(ansi.Strip(body), "relation not defined") {
		t.Fatalf("error dialog = %q / %q", title, ansi.Strip(body))
	}

	if m2, _ := m.Update(key("esc")); m2.(Model).formErr != "" {
		t.Error("esc should dismiss the error modal")
	}
	if m3, _ := m.Update(key("enter")); m3.(Model).formErr != "" {
		t.Error("enter should dismiss the error modal")
	}
}

// topBarRow is the first frame row: the badge and the profile, store and model
// pills.
func topBarRow(m tea.Model) string {
	return strings.SplitN(ansi.Strip(m.(Model).viewString()), "\n", 2)[0]
}

// TestTopBarShowsTheStoreAndFullModelID verifies the top bar's pills show the
// selected store's name and the model id in full (no truncation).
func TestTopBarShowsTheStoreAndElidedModelID(t *testing.T) {
	m := newTestModel()
	// A 26-character model id is mid-elided in the pill, like store ids.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 32})
	m, _ = m.Update(modelLoadedMsg{modelID: "01HXMODEL00000000000000000", graph: sampleGraph()})
	bar := topBarRow(m)
	ic := icons.I()
	if !strings.Contains(bar, strings.TrimSpace(ic.Model+" "+midElide("01HXMODEL00000000000000000"))) {
		t.Errorf("top bar should show the elided model id in its pill; got:\n%s", bar)
	}
	if !strings.Contains(bar, strings.TrimSpace(ic.Store+" demo")) {
		t.Errorf("top bar should show the selected store name; got:\n%s", bar)
	}
}

// TestAssertionAddFormErrorShowsDialog drives the real add-assertion form
// against a server that rejects the write, and asserts the API error lands in
// the centered modal (not the footer).
func TestAssertionAddFormErrorShowsDialog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"code":"validation_error","message":"relation 'viewer' is not defined"}`))
	}))
	defer srv.Close()

	cl, _ := openfga.NewClient(srv.URL)
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mdl := newModel(context.Background(), a, cl, "store-1", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}}})
	m, _ = m.Update(modelLoadedMsg{modelID: "model-1", graph: sampleGraph()})
	m, _ = m.Update(assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{}})
	m, _ = m.Update(key("7"))     // Assertions
	m, _ = m.Update(key("enter")) // descend

	m = pump(t, m, key("a")) // open add-assertion form
	for _, r := range "user:anne" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter"))
	for _, r := range "viewer" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter"))
	for _, r := range "document:roadmap" {
		m = pump(t, m, key(string(r)))
	}
	m = pump(t, m, key("enter")) // -> toggle field
	m = pump(t, m, key("enter")) // -> context switch (off)
	// submit -> write -> 400
	m = pumpUntil(t, m, "the failed write to populate the error modal", func(m Model) bool { return m.formErr != "" }, key("enter"))

	mod := m.(Model)
	if mod.status != "" {
		t.Errorf("api error must stay out of the footer; status = %q", mod.status)
	}
	if title, _ := mod.dialogContent(); title != "Error" {
		t.Fatalf("expected the Error dialog to be shown, got title %q", title)
	}
}

// TestTopBarStoreNameAndLatestTag verifies the top bar shows the store *name*
// (not id) and tags the model "(latest)" only when it is the store's newest.
func TestTopBarStoreNameAndLatestTag(t *testing.T) {
	m := newTestModel()
	ic := icons.I()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 32})
	// A ReadLatest load is tagged latest.
	m, _ = m.Update(modelLoadedMsg{modelID: "01HXNEW", graph: sampleGraph(), latest: true})
	bar := topBarRow(m)
	if !strings.Contains(bar, strings.TrimSpace(ic.Store+" demo")) {
		t.Errorf("top bar should show the store name, not the id; got:\n%s", bar)
	}
	if !strings.Contains(bar, strings.TrimSpace(ic.Model+" 01HXNEW (latest)")) {
		t.Errorf("the newest model should be tagged (latest); got:\n%s", bar)
	}

	// Picking an older model (not models[0]) drops the tag.
	m, _ = m.Update(modelsListedMsg{models: []openfga.AuthorizationModel{{ID: "01HXNEW"}, {ID: "01HXOLD"}}})
	m, _ = m.Update(modelLoadedMsg{modelID: "01HXOLD", graph: sampleGraph()})
	bar = topBarRow(m)
	if strings.Contains(bar, "(latest)") {
		t.Errorf("a non-newest model must not be tagged (latest); got:\n%s", bar)
	}
	if !strings.Contains(bar, strings.TrimSpace(ic.Model+" 01HXOLD")) {
		t.Errorf("top bar should show the picked model id; got:\n%s", bar)
	}
}

// TestTopBarStoreNameFromLoadedList verifies the top bar labels the active store
// with the name from the loaded stores list (the config-store startup path,
// where no selection cached the name yet).
func TestTopBarStoreNameFromLoadedList(t *testing.T) {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	mdl := newModel(context.Background(), a, cl, "cfg-store", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 28})
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{
		{ID: "other", Name: "staging"},
		{ID: "cfg-store", Name: "production"},
	}})
	bar := topBarRow(m)
	if !strings.Contains(bar, strings.TrimSpace(icons.I().Store+" production")) {
		t.Errorf("top bar should label the active store from the loaded list; got:\n%s", bar)
	}
}

// TestProfilesTabAddWithStoreAndModel drives the add-profile form and verifies
// the Store ID and Model ID fields are persisted onto the new profile.
func TestProfilesTabAddWithStoreAndModel(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://localhost:8080")
	mdl := newModel(context.Background(), a, cl, "", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(key("1"))     // Profiles
	m, _ = m.Update(key("enter")) // descend
	m, _ = m.Update(key("a"))     // add form: [name, api_url, store_id, model_id, auth_method]

	typeIn := func(s string) {
		for _, r := range s {
			m, _ = m.Update(key(string(r)))
		}
	}
	typeIn("prod")
	m, _ = m.Update(key("tab")) // -> api_url
	typeIn("https://api.example")
	m, _ = m.Update(key("tab")) // -> store_id
	typeIn("01STORE")
	m, _ = m.Update(key("tab")) // -> model_id
	typeIn("01MODEL")
	m, _ = m.Update(key("tab"))   // -> auth method (none)
	m, _ = m.Update(key("enter")) // submit (auth method is the last field for none)

	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Get("prod")
	if !ok {
		t.Fatal("profile was not created")
	}
	if p.StoreID != "01STORE" || p.ModelID != "01MODEL" {
		t.Fatalf("persisted store/model wrong: store=%q model=%q", p.StoreID, p.ModelID)
	}
	if p.APIURL != "https://api.example" {
		t.Errorf("api_url = %q, want https://api.example", p.APIURL)
	}
}

// TestProfilesTabAddClientCredentials drives the add-profile form with the auth
// selector to create a client_credentials profile and verifies the auth block
// is persisted.
func TestProfilesTabAddClientCredentials(t *testing.T) {
	keyring.MockInit() // Save now stores client_secret in the OS keyring
	cfg, _ := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://localhost:8080")
	mdl := newModel(context.Background(), a, cl, "", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(key("1"))     // Profiles
	m, _ = m.Update(key("enter")) // descend
	m, _ = m.Update(key("a"))     // add form: [name, api_url, store_id, model_id, auth method]

	typeIn := func(s string) {
		for _, r := range s {
			m, _ = m.Update(key(string(r)))
		}
	}
	typeIn("prod")
	m, _ = m.Update(key("tab")) // -> api_url
	typeIn("https://api.fga")
	m, _ = m.Update(key("tab"))   // -> store_id (left blank)
	m, _ = m.Update(key("tab"))   // -> model_id (left blank)
	m, _ = m.Update(key("tab"))   // -> auth method
	m, _ = m.Update(key("right")) // none -> api_token (rebuild)
	m, _ = m.Update(key("right")) // -> client_credentials (rebuild; focus stays on selector)
	m, _ = m.Update(key("tab"))   // -> Client ID
	typeIn("cid")
	m, _ = m.Update(key("tab")) // -> Client secret
	typeIn("sekret")
	m, _ = m.Update(key("tab")) // -> Token URL
	typeIn("https://iss/token")
	m, _ = m.Update(key("tab")) // -> Audience
	typeIn("aud")
	m, _ = m.Update(key("tab")) // -> Scopes
	typeIn("read write")
	m, _ = m.Update(key("enter")) // submit (last field)

	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Get("prod")
	if !ok {
		t.Fatal("client_credentials profile was not created")
	}
	if p.Auth.Method != config.AuthClientCredentials {
		t.Fatalf("auth method = %q, want client_credentials", p.Auth.Method)
	}
	// client_secret is keyring-managed as of the config keyring-secrets
	// feature: Save writes only the sentinel to disk and moves the real
	// value into the OS keyring, so it is verified there instead.
	if p.Auth.ClientID != "cid" || p.Auth.ClientSecret != "keyring:managed" ||
		p.Auth.TokenURL != "https://iss/token" || p.Auth.Audience != "aud" ||
		strings.Join(p.Auth.Scopes, " ") != "read write" {
		t.Fatalf("persisted auth wrong: %+v", p.Auth)
	}
	resolved, err := c.Resolve(config.Overrides{Profile: "prod"})
	if err != nil || resolved.Auth.ClientSecret != "sekret" {
		t.Fatalf("resolved client_secret = %q, %v; want \"sekret\"", resolved.Auth.ClientSecret, err)
	}
	if p.APIURL != "https://api.fga" {
		t.Errorf("api_url = %q, want https://api.fga", p.APIURL)
	}
}

// TestStoreDeleteConfirmFlow verifies deleting a store requires typing its ID.
func TestStoreDeleteConfirmFlow(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2")) // Stores tab
	m, _ = m.Update(key("d")) // request delete of the selected store
	if m.(Model).confirm == nil {
		t.Fatal("d should open the delete-confirmation modal")
	}
	if title, body := m.(Model).dialogContent(); !strings.Contains(title, "Delete store") {
		t.Fatalf("modal should confirm the store deletion; got title %q:\n%s", title, stripANSIView(body))
	}
	// esc cancels without deleting.
	m, _ = m.Update(key("esc"))
	if m.(Model).confirm != nil {
		t.Fatal("esc should cancel the confirmation")
	}
	// Enter with no typed ID must not confirm a destructive delete.
	m, _ = m.Update(key("d"))
	m, _ = m.Update(key("enter"))
	if m.(Model).confirm == nil {
		t.Fatal("enter without the store ID should keep the confirmation open")
	}
	storeID := m.(Model).confirm.require
	for _, r := range storeID {
		m, _ = m.Update(key(string(r)))
	}
	m, cmd := m.Update(key("enter"))
	if m.(Model).confirm != nil {
		t.Fatal("confirming should close the modal")
	}
	if !m.(Model).loading || cmd == nil {
		t.Fatal("confirming should issue the delete (loading + command)")
	}
}

func TestPreserveProfileSecretsIncludesManagedPrivateKey(t *testing.T) {
	next := config.Auth{Method: config.AuthPrivateKeyJWT}
	preserveProfileSecrets(&next, config.Auth{
		Method:     config.AuthPrivateKeyJWT,
		PrivateKey: "keyring:managed",
	})
	if next.PrivateKey != "keyring:managed" {
		t.Fatalf("private key = %q, want managed sentinel preserved", next.PrivateKey)
	}
	rotated := config.Auth{Method: config.AuthPrivateKeyJWT, KeyFile: "/new/key.pem"}
	preserveProfileSecrets(&rotated, config.Auth{
		Method:     config.AuthPrivateKeyJWT,
		PrivateKey: "keyring:managed",
	})
	if rotated.PrivateKey != "" {
		t.Fatalf("private key = %q, want it cleared when rotating to a key file", rotated.PrivateKey)
	}
}

func TestResolvedProfileOwnsTUIPersistence(t *testing.T) {
	configtest.Isolate(t)
	t.Setenv("OPENFGA_PROFILE", "staging")
	cfg := config.New()
	cfg.Set("staging", config.Profile{APIURL: "https://staging.example"})
	cl, _ := openfga.NewClient("https://staging.example")
	a := cli.New(log.New(io.Discard), cfg, "test")
	m := newModel(context.Background(), a, cl, "", "")

	if m.profile != "staging" || m.activeAPIURL() != "https://staging.example" {
		t.Fatalf("resolved identity = %q %q, want staging URL", m.profile, m.activeAPIURL())
	}
	m.storeID = "store-staging"
	if err := m.persistStore(); err != nil {
		t.Fatal(err)
	}
	staging, _ := cfg.Get("staging")
	def, _ := cfg.Get("default")
	if staging.StoreID != "store-staging" {
		t.Fatalf("resolved profile store = %q, want store-staging", staging.StoreID)
	}
	if def.StoreID != "" {
		t.Fatalf("disk-active profile was corrupted with store %q", def.StoreID)
	}
}

func TestTUIPSwitchOverridesInitialEnvironmentSelection(t *testing.T) {
	configtest.Isolate(t)
	t.Setenv("OPENFGA_PROFILE", "staging")
	cfg := config.New()
	cfg.Set("staging", config.Profile{APIURL: "https://staging.example"})
	cfg.Set("prod", config.Profile{APIURL: "https://prod.example"})
	cl, _ := openfga.NewClient("https://staging.example")
	a := cli.New(log.New(io.Discard), cfg, "test")
	m := newModel(context.Background(), a, cl, "", "")

	m.switchProfile("prod")
	r, err := a.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if m.profile != "prod" || r.Profile != "prod" || cfg.Active != "prod" {
		t.Fatalf("profile identity diverged: model=%q resolved=%q saved=%q", m.profile, r.Profile, cfg.Active)
	}
}

// TestHistNotation verifies the Recent strip renders queries in
// "user relation object", the notation the query result line already uses.
func TestHistNotation(t *testing.T) {
	got := histNotation(histEntry{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
	if want := "user:anne viewer document:roadmap"; got != want {
		t.Errorf("histNotation = %q, want %q", got, want)
	}
}

// TestListQueriesRecordedInHistory verifies list-objects and list-users queries
// (not just checks) land in the Recent strip and render in shorthand.
func TestListQueriesRecordedInHistory(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(queryResultMsg{lines: []string{"document:roadmap"}, vals: [3]string{"user:anne", "viewer", "document"}, mode: "list-objects"})
	m, _ = m.Update(queryResultMsg{lines: []string{"user:anne"}, vals: [3]string{"user", "viewer", "document:roadmap"}, mode: "list-users"})
	mod := m.(Model)
	if len(mod.history) != 2 {
		t.Fatalf("both list queries should be recorded; history len = %d, want 2", len(mod.history))
	}
	if mod.history[0].mode != "list-users" || mod.history[1].mode != "list-objects" {
		t.Fatalf("history newest-first should be list-users then list-objects; got %q, %q", mod.history[0].mode, mod.history[1].mode)
	}
	if strip := stripANSIView(mod.historyStrip(200)); !strings.Contains(strip, "user:anne viewer document") {
		t.Errorf("recent strip should show the list-objects shorthand; got:\n%s", strip)
	}
}

// TestAssertionsReloadOnModelSwitch verifies the Assertions tab reloads its set
// for the newly-selected model (assertions are per-model) instead of keeping the
// set it first loaded, while a plain re-entry with the same model does not.
func TestAssertionsReloadOnModelSwitch(t *testing.T) {
	m := newTestModel() // model-1 loaded; assertions loaded for model-1

	// Re-entering Assertions with the same model must NOT reload.
	m, _ = m.Update(key("7"))
	if m.(Model).loading {
		t.Fatal("opening Assertions with the current model's set already loaded must not reload")
	}
	m, _ = m.Update(key("esc")) // back to the sidebar

	// Switch to a different model, then open Assertions: it must reload.
	m, _ = m.Update(modelLoadedMsg{modelID: "model-2", graph: sampleGraph()})
	if m.(Model).modelID != "model-2" {
		t.Fatalf("model switch failed: %q", m.(Model).modelID)
	}
	m, cmd := m.Update(key("7"))
	if !m.(Model).loading || cmd == nil {
		t.Fatal("switching models then opening Assertions should reload for the new model")
	}
}

// loadIsolatedConfig points the config at a throwaway XDG dir so persistence
// tests never touch the developer's real config.toml, and returns the loaded
// config plus a reload helper that re-reads the on-disk file.
func loadIsolatedConfig(t *testing.T) (*config.Config, func() config.Profile) {
	t.Helper()
	configtest.Isolate(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	reload := func() config.Profile {
		c, err := config.Load()
		if err != nil {
			t.Fatalf("reload config: %v", err)
		}
		p, ok := c.Get(c.Active)
		if !ok {
			t.Fatalf("active profile %q missing from reloaded config", c.Active)
		}
		return p
	}
	return cfg, reload
}

// TestAutoSelectPersistsStoreAndModel verifies the config auto-persist path:
// the first store is adopted and written when nothing is selected yet, the
// loaded model id is written, and switching stores rewrites the store while
// clearing the stale model id — all reflected in the on-disk config.
func TestAutoSelectPersistsStoreAndModel(t *testing.T) {
	cfg, reload := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://localhost:8080")

	mdl := newModel(context.Background(), a, cl, "", "") // nothing selected yet
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})

	// Stores arrive: the first is auto-selected and persisted.
	m, _ = m.Update(storesLoadedMsg{stores: []openfga.Store{
		{ID: "store-A", Name: "alpha"}, {ID: "store-B", Name: "beta"},
	}})
	if got := m.(Model).storeID; got != "store-A" {
		t.Fatalf("auto-select: storeID = %q, want store-A", got)
	}
	if p := reload(); p.StoreID != "store-A" {
		t.Fatalf("auto-select must persist store_id; got %q", p.StoreID)
	}

	// A model load is persisted.
	m, _ = m.Update(modelLoadedMsg{modelID: "model-1", graph: sampleGraph(), latest: true})
	if p := reload(); p.ModelID != "model-1" {
		t.Fatalf("model load must persist model_id; got %q", p.ModelID)
	}

	// Switching stores rewrites store_id and clears the now-stale model_id.
	mm := m.(Model)
	mm.selectStore(openfga.Store{ID: "store-B", Name: "beta"})
	if p := reload(); p.StoreID != "store-B" || p.ModelID != "" {
		t.Fatalf("store switch must persist store-B and clear model_id; got store=%q model=%q", p.StoreID, p.ModelID)
	}
}

// TestRunSeededDoesNotPersistConfig verifies the fix for the RunSeeded
// config-clobber bug: a seeded playground run must set cli.Overrides.APIURL
// (as RunSeeded does) so persistModel's "flag URL override" guard fires and
// the ephemeral seeded store/model ids are never written onto the active
// profile's real, on-disk config.toml.
func TestRunSeededDoesNotPersistConfig(t *testing.T) {
	cfg, reload := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")

	// Seed the active profile with a real, already-persisted store/model, as
	// if the user had a genuine working profile before running a seeded test.
	p, _ := a.Config.Get(a.Config.Active)
	p.StoreID = "real-store"
	p.ModelID = "real-model"
	a.Config.Set(a.Config.Active, p)
	if err := a.Config.Save(); err != nil {
		t.Fatalf("seed real profile: %v", err)
	}

	// This is the fix under test: RunSeeded sets the API URL override before
	// building the model so persistStore/persistModel treat this connection
	// as ephemeral and refuse to write it back.
	a.Overrides.APIURL = "http://127.0.0.1:12345"

	cl, _ := openfga.NewClient("http://127.0.0.1:12345")
	mdl := newModel(context.Background(), a, cl, "seeded-store", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	_, _ = m.Update(modelLoadedMsg{modelID: "seeded-model-ulid", graph: sampleGraph()})

	got := reload()
	if got.StoreID != "real-store" || got.ModelID != "real-model" {
		t.Fatalf("seeded run must not persist ephemeral ids onto the real profile; got store=%q model=%q, want store=%q model=%q",
			got.StoreID, got.ModelID, "real-store", "real-model")
	}
}

// TestRunSeededShowsEphemeralProfile verifies that a seeded `--playground` run
// presents the seeded connection under a distinct, clearly-labeled EPHEMERAL
// profile shown as active — so the user isn't misled into thinking their real
// saved profile is now full of seeded data — while their real profiles stay
// listed (and switchable), and nothing about the ephemeral profile is ever
// written to config.toml.
func TestRunSeededShowsEphemeralProfile(t *testing.T) {
	cfg, reload := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")

	// Give the user a real, saved profile so we can prove it remains listed and
	// is not the one shown as active.
	realName := a.Config.Active
	rp, _ := a.Config.Get(realName)
	rp.APIURL = "https://real.example.com"
	a.Config.Set(realName, rp)
	if err := a.Config.Save(); err != nil {
		t.Fatalf("seed real profile: %v", err)
	}

	cl, _ := openfga.NewClient("http://127.0.0.1:12345")
	m := newSeededModel(context.Background(), a, SeedOptions{
		Client:   cl,
		StoreID:  "seeded-store",
		ModelID:  "seeded-model",
		Endpoint: "http://127.0.0.1:12345",
	})

	// The active/shown connection is the ephemeral profile, not the real one.
	if m.profile != ephemeralProfileName {
		t.Fatalf("active profile = %q, want ephemeral %q", m.profile, ephemeralProfileName)
	}

	// The profiles list holds both the (labeled) ephemeral profile and the real
	// profile; the ephemeral one carries the ✦ badge.
	var sawEphemeral, sawReal bool
	for _, li := range m.profilesList.Model.Items() {
		it := li.(uilist.Item)
		if it.ID == ephemeralProfileName {
			sawEphemeral = true
			if !strings.Contains(it.TitleText, style.IconSpark) {
				t.Errorf("ephemeral profile title %q missing badge %q", it.TitleText, style.IconSpark)
			}
		}
		if it.ID == realName {
			sawReal = true
		}
	}
	if !sawEphemeral {
		t.Errorf("ephemeral profile %q not present in the profiles list", ephemeralProfileName)
	}
	if !sawReal {
		t.Errorf("real profile %q must stay listed (and switchable) during a seeded session", realName)
	}

	// The ephemeral profile is pure Model state: reloading config from disk must
	// not turn it up, and the ephemeral store/model ids must not be written onto
	// the real profile.
	if got := reload(); got.APIURL != "https://real.example.com" || got.StoreID != "" || got.ModelID != "" {
		t.Fatalf("real profile on disk was mutated by the seeded run: %+v", got)
	}
	on, err := config.Load()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	for _, name := range on.ProfileNames() {
		if name == ephemeralProfileName {
			t.Fatalf("ephemeral profile %q was persisted to config.toml", ephemeralProfileName)
		}
	}
}

// TestProfilesTabAddAndSwitch drives the Profiles tab: adding a profile writes
// it to disk, and switching the active profile via enter persists the new
// active_profile.
func TestProfilesTabAddAndSwitch(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://localhost:8080")

	mdl := newModel(context.Background(), a, cl, "", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})

	// Profiles is the first tab; descend and add a profile via the form.
	m, _ = m.Update(key("1"))     // Profiles
	m, _ = m.Update(key("enter")) // descend into the panel
	m, _ = m.Update(key("a"))     // add-profile form
	if m.(Model).formKind != formAddProfile {
		t.Fatalf("a should open the add-profile form; got kind=%d", m.(Model).formKind)
	}
	for _, r := range "staging" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("enter")) // -> api_url field
	for _, r := range "http://example:9090" {
		m, _ = m.Update(key(string(r)))
	}
	m, _ = m.Update(key("enter")) // -> store_id (left blank)
	m, _ = m.Update(key("enter")) // -> model_id (left blank)
	m, _ = m.Update(key("enter")) // -> auth method (none)
	m, _ = m.Update(key("enter")) // submit

	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Get("staging")
	if !ok {
		t.Fatal("adding a profile must persist it to disk")
	}
	if p.APIURL != "http://example:9090" {
		t.Errorf("added profile api_url = %q, want http://example:9090", p.APIURL)
	}

	// Select the new profile (list is sorted: default, staging) and switch to it.
	m, _ = m.Update(key("down"))  // highlight "staging"
	_, _ = m.Update(key("enter")) // switch active profile
	if c, _ := config.Load(); c.Active != "staging" {
		t.Fatalf("switching profiles must persist active_profile; got %q", c.Active)
	}
}

func TestPopulateTuplesCompactIsSingleLine(t *testing.T) {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	m := newModel(context.Background(), a, cl, "store-1", "")
	m.tuples = []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}},
	}

	m.compact = false
	m.populateTuples()
	it, _ := m.tuplesList.Selected()
	if it.DescText == "" {
		t.Fatal("normal mode: expected a description on the tuple row")
	}

	m.compact = true
	m.populateTuples()
	it, _ = m.tuplesList.Selected()
	if it.DescText != "" {
		t.Fatalf("compact mode: expected empty DescText, got %q", it.DescText)
	}
	if !strings.Contains(it.TitleText, "user:anne") || !strings.Contains(it.TitleText, "owner") {
		t.Fatalf("compact mode: title should combine user and relation, got %q", it.TitleText)
	}
}

// TestPopulateAssertionsCompactFilterIsClean guards that compact mode keeps the
// assertion's "/" filter value free of the styled PASS/FAIL badge (which
// carries ANSI escapes) that compact folds into the visible title.
func TestPopulateAssertionsCompactFilterIsClean(t *testing.T) {
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), config.New(), "test")
	m := newModel(context.Background(), a, cl, "store-1", "")
	m.assertions = []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}, Expectation: true},
	}
	m.assertResults = []assertResult{{ran: true, pass: true}}

	m.compact = true
	m.populateAssertions()
	it, _ := m.assertionsList.Selected()
	if !strings.Contains(it.TitleText, "PASS") {
		t.Fatalf("precondition: compact title should carry the PASS badge, got %q", it.TitleText)
	}
	if strings.Contains(it.Filter, "PASS") || strings.Contains(it.Filter, "\x1b") {
		t.Fatalf("compact filter must stay clean of badge/ANSI, got %q", it.Filter)
	}
	if it.Filter != "user:anne owner document:roadmap" {
		t.Fatalf("compact filter should be the plain tuple, got %q", it.Filter)
	}
}

// TestCompactToggleInTuples verifies "v" flips compact mode on and off while
// the Tuples panel has focus, re-populating the list and setting a status
// message each time.
func TestCompactToggleInTuples(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("4")) // secTuples
	m, _ = m.Update(key("enter"))
	if m.(Model).compact {
		t.Fatal("compact should start false")
	}

	m, _ = m.Update(key("v"))
	mod := m.(Model)
	if !mod.compact {
		t.Fatal("v should enable compact mode")
	}
	if mod.status == "" {
		t.Fatal("v should set a status message")
	}
	body := stripANSIView(mod.sectionBody())
	if strings.Contains(body, objectHeading) {
		t.Fatalf("compact tuples body should not render the detail card, got:\n%s", body)
	}
	if !strings.Contains(body, "user:anne") {
		t.Fatalf("compact tuples body should still list the tuple, got:\n%s", body)
	}

	m, _ = m.Update(key("v"))
	mod = m.(Model)
	if mod.compact {
		t.Fatal("v again should disable compact mode")
	}
	if mod.status == "" {
		t.Fatal("v should set a status message when reverting too")
	}
	if !strings.Contains(stripANSIView(mod.sectionBody()), objectHeading) {
		t.Fatal("detail card should return when compact is off")
	}
}

// TestCompactToggleIsNoOpInStores verifies "v" does nothing outside the
// Tuples/Changes/Assertions sections.
func TestCompactToggleIsNoOpInStores(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2")) // Stores, sidebar focus
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("v"))
	if m.(Model).compact {
		t.Fatal("v should be a no-op outside Tuples/Changes/Assertions")
	}
}

// TestProfilesTabEditStoreAndModel verifies the edit form pre-fills the existing
// store/model and persists edits to them.
func TestProfilesTabEditStoreAndModel(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	cfg.Set("prod", config.Profile{APIURL: "https://api.example", StoreID: "01OLD", ModelID: "01OLDM"})
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://localhost:8080")
	mdl := newModel(context.Background(), a, cl, "", "")
	mdl.profileEditName = "prod"
	mdl.profileAuthMethod = config.AuthNone
	nm, _ := mdl.enterForm(formEditProfile)
	mm := nm.(Model)
	// Seed the edited values directly (no reliable clear key in the field
	// package to overwrite the pre-filled 01OLD/01OLDM) and submit by pressing
	// enter through the remaining fields.
	mm.form.SetValues(profileFormValues(false, "https://api.example", "01NEW", "01NEWM", config.Auth{Method: config.AuthNone}))
	var m tea.Model = mm
	m, _ = m.Update(key("enter")) // -> store_id
	m, _ = m.Update(key("enter")) // -> model_id
	m, _ = m.Update(key("enter")) // -> auth method
	_, _ = m.Update(key("enter")) // submit

	c, _ := config.Load()
	p, _ := c.Get("prod")
	if p.StoreID != "01NEW" || p.ModelID != "01NEWM" {
		t.Fatalf("edit did not persist store/model: store=%q model=%q", p.StoreID, p.ModelID)
	}
}

// TestSelectingStoreOpensModelPane: picking a store lands in the Model
// section with the diagram pane focused, so its keys work straight away.
func TestSelectingStoreOpensModelPane(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("2"))     // Stores
	m, _ = m.Update(key("down"))  // highlight store-2
	m, _ = m.Update(key("enter")) // select it

	mod := m.(Model)
	if mod.storeID != "store-2" {
		t.Fatalf("storeID = %q, want store-2", mod.storeID)
	}
	if mod.section != secModel {
		t.Fatalf("section = %v, want secModel", mod.section)
	}
	if mod.focus != shell.FocusPanel {
		t.Fatal("model pane should be focused after selecting a store")
	}
}

func TestTuplesEmptyStateAndQueriesCounter(t *testing.T) {
	m := newTestModel().(Model)
	m.storeID = "01HSTORE"
	m.section = secTuples
	m.tuples = nil
	body := ansi.Strip(m.sectionBody())
	if !strings.Contains(body, "No tuples yet") || !strings.Contains(body, "add a tuple") {
		t.Errorf("tuples empty state missing:\n%s", body)
	}
	m.section = secQuery
	if got := m.sectionStatus(); got != "0 recent queries" {
		t.Errorf("queries counter = %q", got)
	}
}

func TestStoreRowsAreOneLineWithTheElidedID(t *testing.T) {
	m := newTestModel().(Model)
	m.stores = []openfga.Store{{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "demo"}}
	m.populateStores()
	m.resize()
	it, ok := m.storesList.Selected()
	if !ok {
		t.Fatal("expected a selected store")
	}
	if strings.Contains(it.TitleText, "\n") {
		t.Fatalf("a store row must be one line: %q", it.TitleText)
	}
	plain := ansi.Strip(it.TitleText)
	if !strings.HasPrefix(plain, "demo") || !strings.HasSuffix(plain, "01MA55…GB9Q") {
		t.Errorf("row must be name then the right-aligned elided ID: %q", plain)
	}
	if h := lipgloss.Height(ansi.Strip(m.storesList.Model.View())); h > m.storesList.Model.Height() {
		t.Errorf("list is %d rows tall, budget %d", h, m.storesList.Model.Height())
	}
}

// The scrollbar of a long list must not cut the IDs off.
func TestStoreIDsStayWholeBesideTheScrollbar(t *testing.T) {
	m := newTestModel().(Model)
	m.section = secStores
	m.width, m.height = 120, 30
	for i := range 60 {
		m.stores = append(m.stores, openfga.Store{ID: fmt.Sprintf("01MA55ABCDEFGHJKMNPQRS%04d", i), Name: fmt.Sprintf("store-%02d", i)})
	}
	m.resize()
	m.populateStores()
	frame := ansi.Strip(m.viewString())
	if !strings.Contains(frame, "01MA55…0003") {
		t.Errorf("the ID of the fourth store is cut:\n%s", frame)
	}
}

// Stores rows are one line each, so a click must select the row drawn under it.
func TestClickingAOneLineStoreRowSelectsIt(t *testing.T) {
	m := newTestModel().(Model)
	m.stores = []openfga.Store{
		{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "alpha"},
		{ID: "01MA56ABCDEFGHJKMNPQRSGB9Q", Name: "bravo"},
		{ID: "01MA57ABCDEFGHJKMNPQRSGB9Q", Name: "charlie"},
	}
	m.section = secStores
	m.width, m.height = 120, 30
	m.resize()
	m.populateStores()
	frame := strings.Split(ansi.Strip(m.viewString()), "\n")
	row := -1
	for i, l := range frame {
		if strings.Contains(l, "charlie") {
			row = i
		}
	}
	if row < 0 {
		t.Fatalf("charlie not drawn:\n%s", strings.Join(frame, "\n"))
	}
	bx, _ := m.sh.MainBodyOrigin()
	next, _ := m.Update(tea.MouseClickMsg{X: bx + 2, Y: row, Button: tea.MouseLeft})
	it, ok := next.(Model).storesList.Selected()
	if !ok || it.Index != 2 {
		t.Errorf("click on the charlie row selected %+v (ok=%v), want index 2", it, ok)
	}
}

// Filtering Stores by an ID suffix must not highlight inside the faint ID's
// escape sequence, which would leak SGR fragments into the row.
func TestStoreFilterByIDSuffixLeavesNoEscapeDebris(t *testing.T) {
	m := newTestModel().(Model)
	m.stores = []openfga.Store{{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "a-much-longer-store-name"}}
	m.section = secStores
	m.width, m.height = 160, 30 // room for the ID beside the name
	m.resize()
	m.populateStores()
	m.storesList.Model.SetFilterText("GB9Q")
	m.storesList.SetItems(m.storeItems())
	plain := ansi.Strip(m.storesList.Model.View())
	if strings.ContainsAny(plain, ";[") || !strings.Contains(plain, "01MA55…GB9Q") {
		t.Errorf("escape debris or damaged ID in filtered row:\n%s", plain)
	}
}
