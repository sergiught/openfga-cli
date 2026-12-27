package playground

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const annesRow = "user:anne owner document:roadmap"

// pressY presses y and returns what the command sends to the clipboard.
func pressY(t *testing.T, m Model) (Model, []tea.Msg) {
	t.Helper()
	m, cmd := pressCmd(m, "y")
	var copied []tea.Msg
	for _, msg := range collectMsgs(cmd) {
		if reflect.TypeOf(msg) == reflect.TypeOf(tea.SetClipboard("x")()) {
			copied = append(copied, msg)
		}
	}
	return m, copied
}

func wantCopied(t *testing.T, m Model, want, said string) Model {
	t.Helper()
	m, got := pressY(t, m)
	if len(got) != 1 || got[0] != tea.SetClipboard(want)() {
		t.Fatalf("y copied %q, want %q (status %q)", got, want, m.status)
	}
	wantToast(t, m, toast.Success, said)
	return m
}

func wantNothingCopied(t *testing.T, m Model) Model {
	t.Helper()
	m, got := pressY(t, m)
	if len(got) != 0 {
		t.Fatalf("y copied %q, want nothing", got)
	}
	wantToast(t, m, toast.Info, "Nothing to copy yet")
	if m.status != "nothing to copy yet" {
		t.Fatalf("status = %q", m.status)
	}
	return m
}

func inPanelOf(t *testing.T, s section, w int) Model {
	t.Helper()
	m := sizedModel(t, w, 32)
	m.section, m.focus = s, shell.FocusPanel
	return m
}

// offersCopy is whether y is listed for "?" and the palette as it stands.
func offersCopy(m Model) bool {
	return slices.ContainsFunc(m.actions(), func(a action) bool { return a.key == "y" })
}

func TestCopyTheSelectedTuple(t *testing.T) {
	m := inPanelOf(t, secTuples, 160)
	if !offersCopy(m) {
		t.Fatal("no y copy hint")
	}
	wantCopied(t, m, annesRow, "Copied the tuple")

	m.tuples[0].Key.Condition = &openfga.RelationshipCondition{Name: "in_office"}
	wantCopied(t, m, annesRow, "Copied the tuple")

	narrow := inPanelOf(t, secTuples, 70)
	narrow, _ = pressCmd(narrow, "enter")
	if !narrow.detailShown() {
		t.Fatal("the detail did not open")
	}
	if !offersCopy(narrow) {
		t.Fatal("no y copy hint with the detail open")
	}
	wantCopied(t, narrow, annesRow, "Copied the tuple")
}

func TestCopyNothingFromAnEmptyList(t *testing.T) {
	m := inPanelOf(t, secTuples, 160)
	tm, _ := m.Update(tuplesLoadedMsg{gen: m.tuplesGen})
	m = tm.(Model)
	if offersCopy(m) {
		t.Fatal("y copy offered for an empty list")
	}
	wantNothingCopied(t, m)
}

func TestCopyAStoreID(t *testing.T) {
	m := inPanelOf(t, secStores, 160)
	m, _ = pressCmd(m, "down")
	if !offersCopy(m) {
		t.Fatal("no y copy hint")
	}
	wantCopied(t, m, "store-2", "Copied the store ID")
}

func TestCopyAModelID(t *testing.T) {
	m := inPanelOf(t, secModel, 160)
	if !offersCopy(m) {
		t.Fatal("no y copy hint")
	}
	m = wantCopied(t, m, "model-1", "Copied the model ID")

	m.models = []openfga.AuthorizationModel{{ID: "model-2"}, {ID: "model-1"}}
	m.populateModels()
	m.modelPicking = true
	if !strings.Contains(footer(m), "y copy") {
		t.Fatalf("switcher footer = %s", footer(m))
	}
	if v := plainView(m); !strings.Contains(v, "y copy") {
		t.Fatalf("switcher hints miss y:\n%s", v)
	}
	m = wantCopied(t, m, "model-2", "Copied the model ID")
	if !m.modelPicking || m.modelID != "model-1" {
		t.Fatalf("picking=%v model=%s after y", m.modelPicking, m.modelID)
	}

	m, _ = pressCmd(m, "/")
	if v := plainView(m); strings.Contains(v, "y copy") {
		t.Fatalf("y copy named while the filter is typed:\n%s", v)
	}
	m, got := pressY(t, m)
	if len(got) != 0 || m.modelsList.Model.FilterValue() != "y" {
		t.Fatalf("y in the switcher filter: copied %q, filter %q", got, m.modelsList.Model.FilterValue())
	}
}

func TestCopyFromTheSidebar(t *testing.T) {
	for s, want := range map[section]string{secStores: "store-1", secTuples: annesRow, secModel: "model-1"} {
		m := inPanelOf(t, s, 200)
		m.focus = shell.FocusSidebar
		if !offersCopy(m) {
			t.Fatalf("section %d: no y copy hint from the sidebar", s)
		}
		m, got := pressY(t, m)
		if len(got) != 1 || got[0] != tea.SetClipboard(want)() || m.focus != shell.FocusPanel {
			t.Fatalf("section %d: copied %q, want %q", s, got, want)
		}
	}
	m := answeredList(inPanelOf(t, secQuery, 200), "list-objects", "doc:1")
	m.focus = shell.FocusSidebar
	if _, got := pressY(t, m); len(got) != 1 || got[0] != tea.SetClipboard("doc:1")() {
		t.Fatalf("copied %q from the sidebar", got)
	}
}

func TestYDoesNotCopyAHiddenModel(t *testing.T) {
	for _, view := range []optView{optReview, optBench} {
		m := inPanelOf(t, secModel, 160)
		m.opt.view = view
		for _, focus := range []shell.Focus{shell.FocusPanel, shell.FocusSidebar} {
			m.focus = focus
			if offersCopy(m) {
				t.Fatalf("view %d, focus %v: y copy offered", view, focus)
			}
			after, got := pressY(t, m)
			if len(got) != 0 || len(after.toasts.Levels()) != 0 {
				t.Fatalf("view %d, focus %v: copied %q, status %q", view, focus, got, after.status)
			}
		}
		m.opt.view, m.focus = optNone, shell.FocusPanel
		wantCopied(t, m, "model-1", "Copied the model ID")
	}
}

// answeredList is Tuple Queries showing the answer of a list query.
func answeredList(m Model, mode string, lines ...string) Model {
	for queryModes[m.qmode] != mode {
		m.cycleQueryMode(1)
	}
	vals := [3]string{"user:anne", "reader", "repo"}
	if mode == "list-relations" {
		vals = [3]string{"user:anne", "repo:x", ""}
	}
	m.qform.SetValues(vals[:])
	return answered(m, mode, vals, queryCtx{}, lines...).(Model)
}

func TestCopyWhatAQueryFound(t *testing.T) {
	m := queryAt(t, 100, 30, false, "user:anne", "reader", "repo:x")
	m.editing = false
	if offersCopy(m) {
		t.Fatal("y copy offered before any answer")
	}
	m = wantNothingCopied(t, m)

	tm, _ := m.Update(queryResultMsg{mode: "check", badge: true, vals: [3]string{"user:anne", "reader", "repo:x"}, qctx: queryCtx{}})
	m = tm.(Model)
	if !offersCopy(m) {
		t.Fatal("no y copy hint")
	}
	wantCopied(t, m, "user:anne reader repo:x", "Copied the question")

	many := make([]string, 1000)
	for i := range many {
		many[i] = "doc:" + itoa(i)
	}
	objects := answeredList(m, "list-objects", many...)
	wantCopied(t, objects, strings.Join(many, "\n"), "Copied 1,000 objects")
	wantCopied(t, answeredList(m, "list-users", "user:*"), "user:*", "Copied user:*")
	wantCopied(t, answeredList(m, "list-users", "user:anne"), "user:anne", "Copied 1 user")
	wantCopied(t, answeredList(m, "list-users", "user:*", "user:bob"), "user:*\nuser:bob", "Copied 2 users")
	wantCopied(t, answeredList(m, "list-relations", "reader", "writer"), "reader\nwriter", "Copied 2 relations")

	wantNothingCopied(t, answeredList(m, "list-objects"))

	pending := objects
	pending.queryPendingGen = 1
	if offersCopy(pending) {
		t.Fatal("y copy offered while a query runs")
	}
	wantNothingCopied(t, pending)
}

func TestYTypesInAFieldAndAFilter(t *testing.T) {
	m := queryAt(t, 100, 30, false)
	m, got := pressY(t, m)
	if len(got) != 0 || m.qform.Values()[0] != "y" {
		t.Fatalf("copied %q, field %q", got, m.qform.Values()[0])
	}

	m = inPanelOf(t, secTuples, 160)
	m, _ = pressCmd(m, "/")
	m, got = pressY(t, m)
	if len(got) != 0 || m.tuplesList.Model.FilterValue() != "y" {
		t.Fatalf("copied %q, filter %q", got, m.tuplesList.Model.FilterValue())
	}
}

func TestYStillConfirmsADelete(t *testing.T) {
	m := inPanelOf(t, secTuples, 160)
	m, _ = pressCmd(m, "d")
	m, got := pressY(t, m)
	if len(got) != 0 || m.confirm != nil || !m.tupleMutating {
		t.Fatalf("copied %q, confirm %v, deleting %v", got, m.confirm, m.tupleMutating)
	}
}

func TestTheCopyToastIsClean(t *testing.T) {
	m := inPanelOf(t, secTuples, 160)
	raw := "user:\x1b[31manne" + strings.Repeat("x", 200)
	m.tuples[0].Key.User = raw
	m, got := pressY(t, m)
	if len(got) != 1 || got[0] != tea.SetClipboard(raw+" owner document:roadmap")() {
		t.Fatalf("copied %q", got)
	}
	if view := m.toasts.View(); strings.Contains(view, "\x1b[31m") || strings.Contains(view, "anne") {
		t.Fatalf("toast = %q", view)
	}

	// Public access is the one answer the toast quotes.
	public := "user:\x1b[31manne" + strings.Repeat("x", 200) + ":*"
	m = answeredList(queryAt(t, 100, 30, false), "list-users", public)
	m.editing = false
	m, got = pressY(t, m)
	if len(got) != 1 || got[0] != tea.SetClipboard(public)() {
		t.Fatalf("copied %q", got)
	}
	view := m.toasts.View()
	if strings.Contains(view, "\x1b[31m") || !strings.Contains(view, "…") {
		t.Fatalf("toast = %q", view)
	}
}

func TestACutListSaysYCopiesAll(t *testing.T) {
	many := make([]string, 600)
	for i := range many {
		many[i] = "doc:" + itoa(i)
	}
	for _, w := range []int{100, 140} {
		m := answeredList(queryAt(t, w, 30, false), "list-objects", many...)
		m.editing = false
		if v := plainView(m); !strings.Contains(v, "more · y copies all") {
			t.Fatalf("%d columns:\n%s", w, v)
		}
		m.focus = shell.FocusSidebar
		if v := plainView(m); strings.Contains(v, "copies all") || !strings.Contains(v, " more") {
			t.Fatalf("%d columns, sidebar:\n%s", w, v)
		}
		m.focus, m.editing = shell.FocusPanel, true
		if v := plainView(m); strings.Contains(v, "copies all") {
			t.Fatalf("%d columns, editing:\n%s", w, v)
		}
	}
	msg := queryResultMsg{mode: "list-objects", lines: many}
	if got := ansi.Strip(listAnswer(msg, 20, 6, true)); !strings.Contains(got, " more") || strings.Contains(got, "copies") {
		t.Fatalf("too narrow for both halves:\n%s", got)
	}
}

func TestCopyTheAssertionBeingExplained(t *testing.T) {
	m := queryAt(t, 140, 30, false, "user:bob", "writer", "repo:typed")
	m.editing = false
	m.resFromAssert = true
	tm, _ := m.Update(queryResultMsg{mode: "check", badge: true, vals: [3]string{"user:anne", "reader", "repo:x"}})
	m = tm.(Model)
	m.resFromAssert, m.showRes = true, false
	if !m.explaining() {
		t.Fatal("not explaining")
	}
	wantCopied(t, m, "user:anne reader repo:x", "Copied the question")
}

func TestHelpNamesCopy(t *testing.T) {
	for _, name := range []string{"Stores", "Model", "Tuples", "query allowed"} {
		if h := ansi.Strip(walkStates(t)[name](t, 160, 42).helpBody()); !strings.Contains(h, "copy") {
			t.Fatalf("%s: help misses y:\n%s", name, h)
		}
	}
}

// The switcher's hints, y among them, are one status row and none in the box.
func TestTheSwitcherHintDoesNotWrapForCopy(t *testing.T) {
	for _, w := range []int{60, 100, 110, 130, 160} {
		m := sizedModel(t, w, 30)
		m.section, m.modelPicking = secModel, true
		m.modelID = "model-0" // on the open version there is nothing to load
		lines := strings.Split(plainView(m), "\n")
		row := lines[len(lines)-1]
		for _, hint := range []string{"↑↓ choose", "/ filter", "↵ load", "y copy", "esc cancel"} {
			if !strings.Contains(row, hint) {
				t.Errorf("%d columns: status row misses %q: %q", w, hint, row)
			}
		}
		if _, body := m.dialogContent(); strings.Contains(ansi.Strip(body), "↑↓ choose") {
			t.Errorf("%d columns: hints in the box:\n%s", w, ansi.Strip(body))
		}
	}
}
