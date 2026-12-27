package playground

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// openStore is the test model, sized, on a section with the panel focused.
func openStore(t *testing.T, sec section) Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section, m.focus = sec, shell.FocusPanel
	return m
}

func otherStores(m Model) storesLoadedMsg {
	return storesLoadedMsg{gen: m.storesGen, stores: []openfga.Store{{ID: "store-2", Name: "other"}}}
}

// oneStore points the model at a server that answers a read of one store with
// this status and body.
func oneStore(t *testing.T, m Model, status int, body string) Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m.client = cl
	return m
}

func storeIsGone(t *testing.T, m Model) Model {
	t.Helper()
	return oneStore(t, m, http.StatusNotFound, `{"code":"store_id_not_found","message":"Store ID not found"}`)
}

// listed hands the model a list of stores, and then what it asked for.
func listed(t *testing.T, m Model, msg storesLoadedMsg) Model {
	t.Helper()
	m, cmd := send(t, m, msg)
	for _, answer := range collectMsgs(cmd) {
		m, _ = send(t, m, answer)
	}
	return m
}

// The delete was on the profile left behind, so the new one says nothing of it.
func TestProfileSwitchForgetsTheStoreDeletedBeforeIt(t *testing.T) {
	m := openStore(t, secStores)
	m, _ = send(t, m, storeDeletedMsg{id: "store-1"})
	m.activateResolved(config.Resolved{Profile: "other", APIURL: "http://other"}, m.client, "switched")
	m, _ = send(t, m, otherStores(m))
	if view := plainView(m); strings.Contains(view, "Store deleted, now on") {
		t.Errorf("the new profile speaks of the delete:\n%s", view)
	}
}

// A server may list only the stores a token is allowed to see, so a store that
// is not listed is asked for by name before it is given up.
func TestOpenStoreNotListedStaysUnlessTheServerHasNone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		stores []openfga.Store
	}{
		{"a list without it", http.StatusOK, `{"id":"store-1","name":"demo"}`, []openfga.Store{{ID: "store-2", Name: "other"}}},
		{"an empty list", http.StatusOK, `{"id":"store-1","name":"demo"}`, nil},
		{"no right to read the one store", http.StatusForbidden, `{"code":"forbidden","message":"no"}`, []openfga.Store{{ID: "store-2", Name: "other"}}},
		{"a server error", http.StatusInternalServerError, `{"code":"internal_error","message":"no"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := oneStore(t, openStore(t, secTuples), tc.status, tc.body)
			before := len(m.tuples)
			m = listed(t, m, storesLoadedMsg{gen: m.storesGen, stores: tc.stores})
			if m.storeID != "store-1" || m.section != secTuples || len(m.tuples) != before || m.storeGone {
				t.Errorf("the store was left: store %q, section %v, %d tuples", m.storeID, m.section, len(m.tuples))
			}
			if view := plainView(m); strings.Contains(view, "gone from the server") {
				t.Errorf("a warning for a store that works:\n%s", view)
			}
		})
	}
}

// A late answer about a store that is not open any more says nothing of the one
// that is.
func TestLateAnswerAboutAStoreLeftBehindIsDropped(t *testing.T) {
	m := storeIsGone(t, openStore(t, secTuples))
	m, cmd := send(t, m, otherStores(m))
	answers := collectMsgs(cmd)
	m.storeID = "store-2"
	for _, answer := range answers {
		m, _ = send(t, m, answer)
	}
	if m.storeID != "store-2" || m.storeGone {
		t.Errorf("store %q, gone %v", m.storeID, m.storeGone)
	}
}

func TestOpenStoreDeletedElsewhereSaysSoAndOpensStores(t *testing.T) {
	m := storeIsGone(t, openStore(t, secTuples))
	m = listed(t, m, otherStores(m))
	view := plainView(m)
	if !strings.Contains(view, "This store is gone from the server") {
		t.Errorf("the view does not say the store is gone:\n%s", view)
	}
	if m.section != secStores || m.storeID != "" {
		t.Errorf("section %v, store %q; want Stores with no store open", m.section, m.storeID)
	}
	// The next list must not open another store for the person.
	m = listed(t, m, otherStores(m))
	if m.storeID != "" {
		t.Errorf("store %q was opened unasked", m.storeID)
	}
}

// The toast passes; Stores keeps saying why no store is open.
func TestStoresSaysTheStoreIsGoneUntilOneIsOpened(t *testing.T) {
	const said = "This store is gone from the server."
	for _, sz := range [][2]int{{40, 12}, {110, 32}} {
		for _, stores := range [][]openfga.Store{nil, {{ID: "store-2", Name: "other"}}} {
			m := storeIsGone(t, openStore(t, secStores))
			m, _ = send(t, m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			m = listed(t, m, storesLoadedMsg{gen: m.storesGen, stores: stores})
			m.toasts = newTestModel().(Model).toasts
			if view := spoken(plainView(m)); !strings.Contains(view, said) && !strings.Contains(view, "gone from the") {
				t.Errorf("%v, %d stores: Stores does not say it:\n%s", sz, len(stores), plainView(m))
			}
			if len(stores) == 0 {
				continue
			}
			m = press(t, m, "enter")
			m.toasts = newTestModel().(Model).toasts
			m = press(t, m, "1")
			if view := spoken(plainView(m)); strings.Contains(view, "gone from the") {
				t.Errorf("%v: still said with a store open:\n%s", sz, plainView(m))
			}
		}
	}
}

func TestStoreNotFoundFromALoadLeavesTheStore(t *testing.T) {
	m := openStore(t, secTuples)
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen, err: errors.New("404 store_id_not_found: Store ID not found")})
	view := plainView(m)
	if !strings.Contains(view, "This store is gone from the server") || m.section != secStores {
		t.Errorf("section %v, view:\n%s", m.section, view)
	}
}

// The read of the model that found the store gone leaves no error behind.
func TestStoreGoneFromTheModelReadLeavesNoErrorInTheGraph(t *testing.T) {
	m := openStore(t, secModel)
	m, _ = send(t, m, modelLoadedMsg{storeID: "store-1", gen: m.modelGen, err: errors.New("404 store_id_not_found: Store ID not found")})
	if !m.storeGone {
		t.Fatal("the store was not left")
	}
	if pane := ansi.Strip(m.graphVP.View()); strings.Contains(pane, "no model") {
		t.Errorf("the graph pane holds the error:\n%s", pane)
	}
}

func TestFormOpenWhenTheStoreGoesWritesNowhere(t *testing.T) {
	m := storeIsGone(t, openStore(t, secTuples))
	m = press(t, m, "a")
	m.form.SetValues([]string{"user:anne", "viewer", "document:x"})
	m = listed(t, m, otherStores(m))
	if m.formKind != formWriteTuple || m.section != secTuples {
		t.Fatalf("the form and what was typed must stay: form %v, section %v", m.formKind, m.section)
	}
	m, _ = send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.tupleMutating {
		t.Error("a write was sent")
	}
	if view := plainView(m); !strings.Contains(view, "This store is gone from the server") {
		t.Errorf("the form does not say why:\n%s", view)
	}
}

// Only a question about what went with the store goes with it.
func TestStoreGoneDropsOnlyTheQuestionsAboutIt(t *testing.T) {
	for _, c := range []struct {
		sec  section
		keep bool
	}{{secTuples, false}, {secAssertions, false}, {secStores, false}, {secProfiles, true}} {
		m := storeIsGone(t, openStore(t, c.sec))
		if c.sec == secProfiles {
			m.confirm = &confirmAction{title: "Delete this profile?", action: "Delete profile"}
		} else {
			m = press(t, m, "d")
		}
		if m.confirm == nil {
			t.Fatalf("%s: no question was asked", sectionNames[c.sec])
		}
		m = listed(t, m, otherStores(m))
		if !m.storeGone || (m.confirm != nil) != c.keep {
			t.Errorf("%s: gone %v, question kept %v", sectionNames[c.sec], m.storeGone, m.confirm != nil)
		}
		if c.keep && m.section != c.sec {
			t.Errorf("%s: the question was left for %s", sectionNames[c.sec], sectionNames[m.section])
		}
	}
}

func TestDeletingTheOpenStoreSaysWhichOneIsOpenNow(t *testing.T) {
	m := openStore(t, secStores)
	m, _ = send(t, m, storeDeletedMsg{id: "store-1"})
	m, _ = send(t, m, otherStores(m))
	view := plainView(m)
	if !strings.Contains(view, "Store deleted, now on other") {
		t.Errorf("the view does not say which store is open now:\n%s", view)
	}
}

// cutTuples is a list that holds only part of the store's tuples.
func cutTuples(t *testing.T, m Model) Model {
	t.Helper()
	tuples := make([]openfga.Tuple, tuplesDisplayCap)
	for i := range tuples {
		tuples[i].Key = openfga.TupleKey{User: "user:u" + itoa(i), Relation: "owner", Object: "document:d"}
	}
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen, tuples: tuples, capped: true})
	return m
}

func tupleBadge(m Model) string { return m.sidebarNav()[secTuples].Badge }

func TestCutCountReadsTheSameEverywhere(t *testing.T) {
	m := cutTuples(t, openStore(t, secTuples))
	if got, badge := m.sectionStatus(), tupleBadge(m); got != "500+" || badge != "500+" {
		t.Errorf("title %q, sidebar %q; want 500+ in both", got, badge)
	}
	m.tuplesList.Model.SetFilterText("u499")
	if got := m.sectionStatus(); got != "1 of 500+" {
		t.Errorf("filtered title %q, want %q", got, "1 of 500+")
	}
}

func TestServerFilteredCountIsNotTheStoresCount(t *testing.T) {
	m := openStore(t, secTuples)
	f := tupleFilter{Object: "document:roadmap"}
	m.tupleFilters.request(f)
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen, filter: f, tuples: m.tuples})
	if badge := tupleBadge(m); badge != "" {
		t.Errorf("sidebar %q for a filtered list, want none", badge)
	}
}

func TestOpenStoreOverviewCountsWhatTheSidebarCounts(t *testing.T) {
	m := openStore(t, secStores)
	// An older read of the same store: it says eight, the list holds one.
	m, _ = send(t, m, overviewLoadedMsg{storeID: "store-1", ov: &storeOverview{
		types: 1, relations: 1, tuples: 8, byType: []typeCount{{"document", 8}},
	}})
	card := ansi.Strip(m.storeOverviewBody(m.stores[0]))
	if !strings.Contains(card, "▆ 1\n") || strings.Contains(card, "▆ 8") {
		t.Errorf("the overview disagrees with the sidebar (%q):\n%s", tupleBadge(m), card)
	}
}

func TestReloadingStoresReadsTheOpenStoresTuplesAgain(t *testing.T) {
	m := openStore(t, secStores)
	gen := m.tuplesGen
	m = press(t, m, "r")
	if m.tuplesGen == gen {
		t.Error("r read the stores and left the open store's count as it was")
	}
}

func TestFilterWithNoHitInACutListSaysWhereElseToLook(t *testing.T) {
	m := cutTuples(t, openStore(t, secTuples))
	m = press(t, m, "/")
	for _, r := range "zzz" {
		var cmd tea.Cmd
		m, cmd = send(t, m, key(string(r)))
		for _, msg := range collectMsgs(cmd) {
			m, _ = send(t, m, msg)
		}
	}
	says := func(want string) {
		t.Helper()
		if view := plainView(m); !strings.Contains(view, want) {
			t.Fatalf("view does not say %q:\n%s", want, view)
		}
	}
	// The keys it names, pressed as it names them.
	says("Not in the first 500: enter, then f opens the server filter")
	m = press(t, m, "enter")
	says("Not in the first 500: f opens the server filter")
	m = press(t, m, "f")
	if m.formKind != formTupleFilter {
		t.Fatalf("f did not open the server filter: form %v", m.formKind)
	}
	m = press(t, m, "esc") // the form
	m = press(t, m, "esc") // the find
	if m.tuplesList.Model.FilterValue() != "" || len(m.tuplesList.Model.VisibleItems()) != tuplesDisplayCap {
		t.Errorf("esc did not clear the find: %q", m.tuplesList.Model.FilterValue())
	}
}

func TestClearingAFilterKeepsTheSelectedRow(t *testing.T) {
	for _, sec := range []section{secStores, secTuples, secChanges, secAssertions} {
		t.Run(sectionNames[sec], func(t *testing.T) {
			configtest.Isolate(t)
			m := sevenRowsModel()
			m.section, m.focus = sec, shell.FocusPanel
			l := m.activeList()
			l.Model.SetFilterText("qqq")
			m = press(t, m, "esc")
			it, ok := m.activeList().Selected()
			if !ok || it.Index != 3 || m.activeList().FilterApplied() {
				t.Errorf("selected row %d after clearing, want 3", it.Index)
			}
		})
	}
}

const noModelSaid = "This store has no model yet. 3, then e: a small example is ready to edit."

// spoken is the drawn view with its frame and line breaks taken out, so that a
// sentence wrapped by its pane reads as one.
func spoken(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(ansi.Strip(s))), " ")
}

func noModelStore(t *testing.T, sec section) Model {
	t.Helper()
	m := openStore(t, sec)
	m.modelID = ""
	m.modelGen++
	m, _ = send(t, m, modelLoadedMsg{storeID: "store-1", gen: m.modelGen, err: errors.New("openfga: no authorization models found")})
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen})
	m, _ = send(t, m, changesLoadedMsg{storeID: "store-1", gen: m.changesGen})
	m, _ = send(t, m, assertionsLoadedMsg{storeID: "store-1", gen: m.assertLoadGen})
	return m
}

// A 3 pressed while fields are typed in is a 3 in the field.
func TestTheNextStepWithoutAModelStartsWithEscWhileTyping(t *testing.T) {
	const said = "This store has no model yet. esc, 3, then e"
	m := press(t, noModelStore(t, secTuples), "6")
	if body := spoken(m.sectionBody()); !m.editing || !strings.Contains(body, said) {
		t.Errorf("editing %v, body: %s", m.editing, body)
	}
	if _, got := noModelStore(t, secTuples).tupleMisfit(openfga.TupleKey{User: "user:a", Relation: "r", Object: "doc:1"}); !strings.Contains(got, said) {
		t.Errorf("the write form says %q", got)
	}
}

func TestEverySectionOfAStoreWithoutAModelSaysTheNextStep(t *testing.T) {
	for _, sec := range []section{secStores, secModel, secTuples, secChanges, secQuery, secAssertions, secTestResults} {
		for _, size := range [][2]int{{120, 36}, {80, 24}} {
			t.Run(sectionNames[sec]+" "+itoa(size[0]), func(t *testing.T) {
				m := noModelStore(t, sec)
				m, _ = send(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				if sec == secStores {
					m, _ = send(t, m, overviewLoadedMsg{storeID: "store-1", ov: &storeOverview{}})
					if card := spoken(m.storeOverviewBody(m.stores[0])); !strings.Contains(card, noModelSaid) {
						t.Errorf("overview:\n%s", card)
					}
					return
				}
				body := spoken(m.sectionBody())
				// A test file brings its own model, so Tests names its own step.
				want := noModelSaid
				if sec == secTestResults {
					want = "ofga model test init"
				}
				if sec == secModel { // already there: the button writes one
					want = "This store has no model yet."
				}
				if !strings.Contains(body, want) {
					t.Errorf("body: %s", body)
				}
			})
		}
	}
}

func TestThreeThenEOpensAnExampleModel(t *testing.T) {
	for _, sec := range []section{secTuples, secChanges, secQuery, secAssertions, secTestResults} {
		m := noModelStore(t, sec)
		m = press(t, press(t, m, "3"), "e")
		if m.section != secModel || !m.editorOpen || !strings.Contains(m.editor.Value(), "type ") {
			t.Errorf("from %s: section %v, editor open %v", sectionNames[sec], m.section, m.editorOpen)
		}
	}
}

func TestAddingATupleWithoutAModelSaysSoBeforeTheForm(t *testing.T) {
	m := press(t, noModelStore(t, secTuples), "a")
	if m.formKind != formNone {
		t.Error("the whole form was offered")
	}
	if view := spoken(m.View().Content); !strings.Contains(view, "a small example is ready") {
		t.Errorf("view: %s", view)
	}
}

func TestDeleteQuestionsNameTheStoreAndTheProfile(t *testing.T) {
	for _, c := range []struct {
		sec  section
		want string
	}{
		{secStores, "Delete this store?"},
		{secTuples, "Delete this tuple from de<U+200B>mo on production?"},
		{secAssertions, "Delete this assertion from de<U+200B>mo on production?"},
	} {
		m := openStore(t, c.sec)
		// A hidden character in a name from the server is drawn as its mark.
		m.storeName, m.profile = "de\u200bmo", "production"
		m = press(t, m, "d")
		if view := words(m.View().Content); !strings.Contains(view, c.want) || strings.Contains(view, "\u200b") {
			t.Errorf("%s: view does not ask %q: %s", sectionNames[c.sec], c.want, view)
		}
	}
}

// insideFrame is what stands inside the dialog's frame, without any space.
func insideFrame(view string) string {
	var out strings.Builder
	for _, l := range strings.Split(ansi.Strip(view), "\n") {
		if first, last := strings.Index(l, "│"), strings.LastIndex(l, "│"); first >= 0 && last > first {
			out.WriteString(strings.Join(strings.Fields(l[first+len("│"):last]), ""))
		}
	}
	return out.String()
}

// A delete that cannot be undone shows what it deletes before anything else.
func TestStoreDeleteQuestionOpensOnTheNameAndTheProfile(t *testing.T) {
	const id = "01HAAAAAAAAAAAAAAAAAAAAAAA"
	for _, name := range []string{"demo", "acme-customer-portal-authorization-staging-europe-west-000001"} {
		for _, sz := range [][2]int{{40, 12}, {80, 24}} {
			t.Run(itoa(sz[0])+"x"+itoa(sz[1])+" "+name, func(t *testing.T) {
				m := openStore(t, secStores)
				m.storeID, m.profile = id, "production-eu-west"
				m.stores = []openfga.Store{{ID: id, Name: name}}
				m.populateStores()
				m, _ = send(t, m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				m = press(t, m, "d")
				// A long name wraps, so compare the box alone, without spaces.
				shown := insideFrame(m.viewString())
				// Short of room a long name loses its middle, never its ends.
				wants := []string{"Deletethisstore?", name[len(name)-4:] + "onproduction-eu-west", "Goneforgood", name[:4]}
				if sz[0] >= 80 {
					wants = append(wants, name+"onproduction-eu-west")
				}
				for _, want := range wants {
					if !strings.Contains(shown, want) {
						t.Errorf("the opening view does not show %q:\n%s", want, plainView(m))
					}
				}
				// Typing brings the answer into view.
				m = press(t, m, "0")
				if !inputRowShown(ansi.Strip(m.viewString()), "0") {
					t.Errorf("what is typed is not shown:\n%s", plainView(m))
				}
			})
		}
	}
}

func TestLongStoreNameIsCutInTheMiddleOfADeleteQuestion(t *testing.T) {
	for sec, what := range map[section]string{secTuples: "tuple", secAssertions: "assertion"} {
		m := openStore(t, sec)
		m.profile = "production-eu-west"
		m.storeName = "acme-customer-portal-authorization-staging-europe-west-000001"
		m, _ = send(t, m, tea.WindowSizeMsg{Width: 40, Height: 12})
		m = press(t, m, "d")
		title, _ := m.dialogContent()
		for _, want := range []string{"Delete this " + what + " from acme-", "…", "-000001 on production-eu-west?"} {
			if !strings.Contains(title, want) {
				t.Errorf("title %q lacks %q", title, want)
			}
		}
		// The words and the ends of the name fit in three rows of the box.
		w, _ := m.sh.DialogSize()
		if rows := strings.Count(ansi.Wrap(title, w, ""), "\n") + 1; rows > 3 {
			t.Errorf("title %q takes %d rows", title, rows)
		}
	}
}

func TestWriteInProgressTextIsSanitized(t *testing.T) {
	m := openStore(t, secTuples)
	m.mutationStatus = "deleting tuple user:a\u202eb…"
	if view := m.View().Content; strings.Contains(view, "\u202e") {
		t.Errorf("a direction override reached the screen: %q", view)
	}
}

func TestOverviewListsTheTenLargestTypes(t *testing.T) {
	m := openStore(t, secStores)
	ov := &storeOverview{}
	for i := range 13 {
		ov.byType = append(ov.byType, typeCount{"type" + itoa(10+i), 20 - i})
	}
	rows := ansi.Strip(strings.Join(overviewBarRows(ov, 1, m.kvWidth()), "\n"))
	if !strings.Contains(rows, "type19") || strings.Contains(rows, "type20") || !strings.Contains(rows, "and 3 more") {
		t.Errorf("rows:\n%s", rows)
	}
}

func TestProfileSwitchAfterAGoneStoreGivesTheStoresListItsRowBack(t *testing.T) {
	m := storeIsGone(t, openStore(t, secStores))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 110, Height: 32})
	whole := m.storesList.Model.Height()
	m = listed(t, m, otherStores(m))
	if m.storesList.Model.Height() >= whole {
		t.Fatal("the list gave no row to the note")
	}
	m.activateResolved(config.Resolved{Profile: "other", APIURL: "http://other"}, m.client, "switched")
	if got := m.storesList.Model.Height(); got != whole {
		t.Errorf("the list is %d rows high, want %d", got, whole)
	}
}

func TestFindTextAsAServerFilter(t *testing.T) {
	g := fga.Graph{Types: []fga.TypeNode{
		{Name: "user"},
		{Name: "document", Relations: []fga.Relation{{Name: "viewer"}}},
	}}
	for find, want := range map[string]tupleFilter{
		"user:anne":          {User: "user:anne"},
		"document:roadmap":   {Object: "document:roadmap"},
		"folder:x":           {Object: "folder:x"},
		"document:x#viewer":  {User: "document:x#viewer"},
		"viewer":             {Relation: "viewer"},
		"anne":               {},
		"user:anne viewer":   {},
		"":                   {},
		" document:roadmap ": {Object: "document:roadmap"},
	} {
		if got := findAsFilter(find, g); got != want {
			t.Errorf("%q: %+v, want %+v", find, got, want)
		}
	}
}

// What was typed after "/" is not typed again after "f".
func TestServerFilterStartsFromAFindWithNoHit(t *testing.T) {
	graph := fga.Graph{Types: []fga.TypeNode{
		{Name: "user"},
		{Name: "document", Relations: []fga.Relation{{Name: "viewer"}}},
	}}
	for _, c := range []struct {
		find    string
		applied tupleFilter
		want    []string
		focus   int
	}{
		{find: "user:zzz", want: []string{"user:zzz", "", ""}, focus: 2},
		{find: "document:zzz", want: []string{"", "", "document:zzz"}, focus: 0},
		{find: "zzz", want: []string{"", "", ""}, focus: 0},
		{find: "user:zzz", applied: tupleFilter{Object: "document:a"}, want: []string{"", "", "document:a"}, focus: 0},
	} {
		m := cutTuples(t, openStore(t, secTuples))
		m.graph = graph
		if c.applied.Active() {
			m.tupleFilters.request(c.applied)
			m.tupleFilters.draft, m.tupleFilters.applied = c.applied, c.applied
		}
		m = press(t, m, "/")
		for _, r := range c.find {
			var cmd tea.Cmd
			m, cmd = send(t, m, key(string(r)))
			for _, msg := range collectMsgs(cmd) {
				m, _ = send(t, m, msg)
			}
		}
		m = press(t, m, "enter")
		m = press(t, m, "f")
		if m.formKind != formTupleFilter {
			t.Fatalf("%q: no filter form", c.find)
		}
		if got := m.form.Values(); !slices.Equal(got, c.want) || m.form.FocusedIndex() != c.focus {
			t.Errorf("%q: fields %q, caret in %d; want %q, %d", c.find, got, m.form.FocusedIndex(), c.want, c.focus)
		}
	}
}
