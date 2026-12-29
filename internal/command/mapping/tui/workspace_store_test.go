package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const otherStoreID = "01BX5ZZKBKACTAV9WEVGEMMVRZ"

// choose presses s, after the keys before it, and lets the list arrive.
func choose(h *wsHarness, before ...string) {
	h.press(before...)
	h.press("s")
	h.run()
}

// storeChoices is options whose profile can read the stores given, with
// Apply on the store that is picked.
func storeChoices(store *fakeStore, listErr error, stores ...Store) Options {
	return Options{
		Stores: func(context.Context) ([]Store, error) { return stores, listErr },
		UseStore: func(id string) (*ApplyTarget, string) {
			a := applyTarget(store)
			a.StoreID, a.Name = id, nil
			return a, ""
		},
	}
}

var twoStores = []Store{{ID: applyStoreID, Name: "acme"}, {ID: otherStoreID, Name: "staging"}}

func TestApplyWithoutAStoreOffersTheStores(t *testing.T) {
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil, twoStores...))
	h.resize(130, 40)
	h.press("4")
	if !slices.Contains(h.w.keys(), "s store") {
		t.Fatalf("keys = %v", h.w.keys())
	}
	h.clickID(titleRegion + "s")
	h.run()
	view := plain(h.view())
	for _, want := range []string{"Choose a store", "acme", "staging", applyStoreID, "Type a store ID"} {
		if !strings.Contains(view, want) {
			t.Fatalf("no %q:\n%s", want, view)
		}
	}
	h.press("down", "enter")
	if a := h.w.opts.Apply; a == nil || a.StoreID != otherStoreID {
		t.Fatalf("Apply = %+v\n%s", a, h.view())
	}
	if view := plain(h.view()); !strings.Contains(view, "store staging ("+otherStoreID+")") ||
		!strings.Contains(view, "for this session") {
		t.Fatalf("does not name the chosen store:\n%s", view)
	}
}

func TestAnotherStoreDropsThePlanAndIsNamedBeforeWriting(t *testing.T) {
	store := &fakeStore{}
	opts := storeChoices(store, nil, twoStores...)
	opts.Apply = applyTarget(store)
	h := loadedWsWith(t, twoRules, opts)
	h.resize(130, 40)
	h.press("4", "space", "p")
	h.run()
	if h.w.apply.plan == nil {
		t.Fatalf("no plan:\n%s", h.view())
	}
	// The store in use, chosen again, keeps what was worked out for it.
	choose(h)
	h.press("enter")
	if h.w.apply.plan == nil || h.w.opts.Apply.StoreID != applyStoreID {
		t.Fatalf("the plan went with no change of store:\n%s", h.view())
	}
	// The footer's hint is the mouse's way to the list.
	h.clickID("key:s")
	h.run()
	h.press("down", "enter")
	if h.w.apply.plan != nil {
		t.Fatalf("the plan of the store before is still up:\n%s", h.view())
	}
	// A name arriving late for the store before is not this one's.
	h.send(storeNameMsg{id: applyStoreID, name: "acme"})
	if h.w.storeName != "staging" {
		t.Fatalf("store name = %q", h.w.storeName)
	}
	h.press("p")
	h.run()
	h.press("a")
	if view := plain(h.view()); !strings.Contains(view, "staging ("+otherStoreID+")") {
		t.Fatalf("the question does not name the store:\n%s", view)
	}
}

func TestAServerWithoutStoresSaysHowToMakeOne(t *testing.T) {
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil))
	h.resize(130, 40)
	choose(h, "4")
	if view := plain(h.view()); !strings.Contains(view, "ofga store create") || !strings.Contains(view, "<name>") {
		t.Fatalf("no way to make one:\n%s", view)
	}
	h.press("esc")
	if h.w.overlay != nil {
		t.Fatal("esc did not close")
	}
}

func TestAListThatCannotBeReadTakesATypedID(t *testing.T) {
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, errors.New("403 forbidden")))
	h.resize(130, 40)
	choose(h, "4")
	if view := plain(h.view()); !strings.Contains(view, "Could not list the stores: 403 forbidden") {
		t.Fatalf("does not say why:\n%s", view)
	}
	h.typeText("nonsense")
	h.press("enter")
	if h.w.opts.Apply != nil || !strings.Contains(plain(h.view()), "ULID") {
		t.Fatalf("took a bad ID:\n%s", h.view())
	}
	for range len("nonsense") {
		h.press("backspace")
	}
	h.typeText(otherStoreID)
	h.press("enter")
	if a := h.w.opts.Apply; a == nil || a.StoreID != otherStoreID {
		t.Fatalf("Apply = %+v\n%s", a, h.view())
	}
}

func TestAStoreListThatArrivesAfterEscIsDropped(t *testing.T) {
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil, twoStores...))
	h.resize(130, 40)
	h.press("4")
	gen := h.w.storesGen + 1
	choose(h)
	h.press("esc")
	h.send(storesMsg{gen: gen, stores: twoStores})
	if h.w.overlay != nil || strings.Contains(plain(h.view()), "staging") {
		t.Fatalf("a late list came back:\n%s", h.view())
	}
}

func TestMoreStoresThanFitCanAllBeReached(t *testing.T) {
	var many []Store
	for i := range 60 {
		many = append(many, Store{ID: fmt.Sprintf("01BX5ZZKBKACTAV9WEVGEMMV%02d", i), Name: fmt.Sprintf("store-%02d", i)})
	}
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil, many...))
		h.resize(size[0], size[1])
		choose(h, "4")
		h.press("/")
		h.typeText("store-57")
		h.press("enter", "enter")
		if a := h.w.opts.Apply; a == nil || a.StoreID != many[57].ID {
			t.Fatalf("%v: Apply = %+v\n%s", size, a, h.view())
		}
	}
}

// What a run wrote to one store stays on screen, with how to resume there,
// when another is chosen; r would write to the wrong one and goes.
func TestAnotherStoreKeepsTheRecordOfAHalfAppliedRun(t *testing.T) {
	store := &fakeStore{}
	h := failedAtThree(t, store, added(4))
	stores := storeChoices(&fakeStore{}, nil, twoStores...)
	h.w.opts.Stores, h.w.opts.UseStore = stores.Stores, stores.UseStore
	h.resize(130, 40)
	old := h.w.storeName
	resume := h.w.apply.resumeHow[0]
	for _, key := range []string{"down", "up"} {
		choose(h)
		h.press(key, "enter")
		h.run()
	}
	// Back and forth: the record is headed once, by the store it is about.
	body := strings.ReplaceAll(h.applyBody(), `\`, "")
	heading := "Run on store " + old + " (" + applyStoreID + ")"
	for _, want := range []string{heading, "applied events 1-2; event 3 failed", resume} {
		if !strings.Contains(body, flat(strings.ReplaceAll(want, `\`, ""))) {
			t.Fatalf("lacks %q:\n%s", want, body)
		}
	}
	if strings.Count(body, flat("Run on store")) != 1 {
		t.Fatalf("headed twice:\n%s", body)
	}
	if strings.Contains(body, flat("r resume from")) || slices.Contains(h.w.keys(), "r resume") {
		t.Fatalf("r is still offered:\n%s", body)
	}
	// Planning for the new store does not wipe it.
	h.press("p")
	h.run()
	if h.w.apply.plan == nil || !strings.Contains(flat(strings.Join(h.w.apply.below(0), "\n")), flat(heading)) {
		t.Fatalf("p lost the record:\n%s", h.view())
	}
}

// A server with more stores than are listed says so, and the row that takes an
// ID stays where a filter finds nothing.
func TestACappedListSaysSoAndKeepsTheTypedID(t *testing.T) {
	many := func(n int) []Store {
		var out []Store
		for i := range n {
			out = append(out, Store{ID: fmt.Sprintf("01BX5ZZKBKACTAV9WEVGEMM%03d", i), Name: fmt.Sprintf("store-%03d", i)})
		}
		return out
	}
	for n, capped := range map[int]bool{maxStores: false, maxStores + 1: true} {
		h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil, many(n)...))
		h.resize(80, 24)
		choose(h, "4")
		if got := strings.Contains(plain(h.view()), "First 500 stores"); got != capped {
			t.Fatalf("%d stores: said capped = %v\n%s", n, got, h.view())
		}
		h.press("/")
		h.typeText("nowhere")
		h.press("enter")
		if !strings.Contains(plain(h.view()), "Type a store ID") {
			t.Fatalf("no way to type one:\n%s", h.view())
		}
		h.press("enter")
		if !strings.Contains(plain(h.view()), "Store ID") || h.w.opts.Apply != nil {
			t.Fatalf("no form:\n%s", h.view())
		}
	}
}

func TestTheTypedIDRowShowsWithoutScrolling(t *testing.T) {
	stores := []Store{{ID: applyStoreID, Name: "acme"}}
	for i := range 8 {
		stores = append(stores, Store{ID: fmt.Sprintf("01BX5ZZKBKACTAV9WEVGEMM%03d", i), Name: fmt.Sprintf("store-%d", i)})
	}
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil, stores...))
	h.resize(80, 24)
	choose(h, "4")
	if view := plain(h.view()); !strings.Contains(view, "Type a store ID") || !strings.Contains(view, "acme") {
		t.Fatalf("out of sight:\n%s", view)
	}
}

// The typed-ID row stays under a filter, but a store that matches comes first
// and is what enter takes.
func TestAFilterPicksAStoreBeforeTheTypedID(t *testing.T) {
	stores := []Store{{ID: applyStoreID, Name: "acme"}, {ID: otherStoreID, Name: "staging"}}
	for i := range 5 {
		stores = append(stores, Store{ID: fmt.Sprintf("01BX5ZZKBKACTAV9WEVGEMM%03d", i), Name: fmt.Sprintf("store-%02d", i)})
	}
	for term, want := range map[string]string{
		"store": stores[2].ID, "st": otherStoreID, "a": applyStoreID, "staging": otherStoreID,
	} {
		var picked string
		opts := storeChoices(&fakeStore{}, nil, stores...)
		use := opts.UseStore
		opts.UseStore = func(id string) (*ApplyTarget, string) {
			picked = id
			return use(id)
		}
		h := loadedWsWith(t, twoRules, opts)
		h.resize(80, 24)
		choose(h, "4")
		h.press("/")
		h.typeText(term)
		h.press("enter")
		h.press("end")
		if !strings.Contains(plain(h.view()), "Type a store ID") {
			t.Fatalf("%q: no way to type one:\n%s", term, h.view())
		}
		h.press("home", "enter")
		h.run()
		if picked != want {
			t.Errorf("%q: picked %q, want %q\n%s", term, picked, want, h.view())
		}
	}
}

func TestAStoreIDInTheFilterFillsTheForm(t *testing.T) {
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, nil, Store{ID: applyStoreID, Name: "acme"}))
	choose(h, "4")
	h.press("/")
	h.typeText(otherStoreID)
	h.press("enter", "enter")
	if view := plain(h.view()); !strings.Contains(view, "Store ID") || !strings.Contains(view, otherStoreID) {
		t.Fatalf("not filled in:\n%s", view)
	}
}

// "ofga model list" alone lists the configured store's models, so the hint for
// the placeholder names the one that lists the chosen store's.
func TestTheModelIDHintListsTheChosenStoresModels(t *testing.T) {
	store := &fakeStore{failAt: 3}
	h := teamWs(t, store, added(4))
	a := h.w.opts.Apply
	a.ListModels = "ofga model list --store-id " + otherStoreID
	a.Resume = func(string, string, int) string {
		return "ofga mappings apply m.yaml --from-event 3 --model-id " + ModelIDPlaceholder
	}
	h.resize(130, 40)
	h.planned()
	h.confirmApply()
	h.settleApply()
	if body := h.applyBody(); !strings.Contains(body, flat("MODEL_ID, which this lists: ofga model list --store-id "+otherStoreID)) {
		t.Fatalf("hint:\n%s", body)
	}
}

// The record is of a run left unfinished. One that later goes through on that
// store ends it; one on another store does not.
func TestASuccessfulRunReplacesItsStoresRecord(t *testing.T) {
	h := failedAtThree(t, &fakeStore{}, added(4))
	stores := storeChoices(&fakeStore{}, nil, twoStores...)
	h.w.opts.Stores, h.w.opts.UseStore = stores.Stores, stores.UseStore
	h.resize(130, 40)
	apply := func(key string, recorded bool) {
		t.Helper()
		choose(h)
		h.press(key, "enter")
		h.run()
		h.planned()
		h.confirmApply()
		h.settleApply()
		below := flat(strings.Join(h.w.apply.below(0), "\n"))
		if got := strings.Contains(below, flat("Run on store")); got != recorded {
			t.Fatalf("after %s: recorded = %v:\n%s", h.w.opts.Apply.StoreID, got, h.view())
		}
	}
	apply("down", true)
	apply("up", false)
}

// A store has one record, of the last run that wrote to it. One that wrote
// nothing, and one on another store, leave the older record true.
func TestAStoreKeepsTheRecordOfItsLastRunThatWrote(t *testing.T) {
	const old, fresh = "applied events 1-2; event 3 failed", "applied event 1; event 2 failed"
	for name, tc := range map[string]struct {
		failAt int // the write of the second run that fails, 0 for none
		cancel bool
		want   string // what is on record of the store afterwards, "" for nothing
	}{
		"fails after writing":              {failAt: 2, want: fresh},
		"succeeds":                         {},
		"refused at its first write":       {failAt: 1, want: old},
		"cancelled before the first event": {cancel: true, want: old},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := &fakeStore{}, &fakeStore{failAt: 4}
			h := failedAtThree(t, a, added(4))
			stores := storeChoices(a, nil, twoStores...)
			h.w.opts.Stores = stores.Stores
			h.w.opts.UseStore = func(id string) (*ApplyTarget, string) {
				store := a
				if id == otherStoreID {
					store = b
				}
				return storeChoices(store, nil).UseStore(id)
			}
			h.resize(130, 40)
			use := func(key string) {
				choose(h)
				h.press(key, "enter")
				h.run()
			}
			// records is what the pane says of the runs on the first store.
			records := func(report string, on bool) {
				t.Helper()
				below := flat(strings.Join(h.w.apply.below(0), "\n"))
				if got := strings.Contains(below, flat(report)); got != on {
					t.Fatalf("%q shown = %v:\n%s", report, got, below)
				}
			}

			use("down")
			records(old, true)
			h.planned()
			h.confirmApply()
			h.settleApply()
			records(old, true)

			use("up")
			a.tuples, a.failAt = nil, 0
			if tc.failAt > 0 {
				a.failAt = a.written() + tc.failAt
			}
			h.planned()
			h.confirmApply()
			if tc.cancel {
				h.press("ctrl+c")
			}
			h.settleApply()
			records(old, tc.want == old)
			use("down")
			records(old, tc.want == old)
			records(fresh, tc.want == fresh)
			records("no events applied", false)
			below := flat(strings.Join(h.w.apply.below(0), "\n"))
			if n, want := strings.Count(below, flat("("+applyStoreID+")")), min(len(tc.want), 1); n != want {
				t.Fatalf("%d records of the store, want %d:\n%s", n, want, below)
			}
		})
	}
}

func TestTheModelListCommandIsNotSplitInAFlag(t *testing.T) {
	store := &fakeStore{failAt: 3}
	h := teamWs(t, store, added(4))
	a := h.w.opts.Apply
	a.ListModels = "ofga model list --store-id " + otherStoreID
	a.Resume = func(string, string, int) string {
		return "ofga mappings apply m.yaml --from-event 3 --model-id " + ModelIDPlaceholder
	}
	h.resize(80, 24)
	h.planned()
	h.confirmApply()
	h.settleApply()
	// Its own line, and wrapped as a command: every row but the last goes on.
	rows := h.w.apply.below(40)
	i := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "ofga model list") })
	var got []string
	for ; i >= 0 && i < len(rows); i++ {
		row, more := strings.CutSuffix(rows[i], ` \`)
		got = append(got, strings.TrimSpace(row))
		if !more {
			break
		}
	}
	if strings.Join(got, " ") != a.ListModels {
		t.Fatalf("rows:\n%s", strings.Join(rows, "\n"))
	}
}

func TestAServerThatCannotBeReachedIsSaidOnce(t *testing.T) {
	h := loadedWsWith(t, twoRules, storeChoices(&fakeStore{}, errors.New("could not reach the server. Is it running?")))
	h.resize(130, 40)
	choose(h, "4")
	view := plain(h.view())
	if !strings.Contains(view, "Could not reach the server.") || strings.Contains(view, "Could not list") {
		t.Fatalf("says it twice:\n%s", view)
	}
}
