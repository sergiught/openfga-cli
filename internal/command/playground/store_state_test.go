package playground

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// fill gives v, and what it holds, values that are not the zero ones.
func fill(v reflect.Value, depth int) {
	if !v.CanSet() {
		v = reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem() //nolint:gosec // a test reads and fills unexported fields
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		v.SetString("x")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(7)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Func:
		v.Set(reflect.MakeFunc(v.Type(), func([]reflect.Value) []reflect.Value { return nil }))
	case reflect.Interface:
		for _, x := range []any{context.TODO(), errors.New("x"), "x"} {
			if reflect.TypeOf(x).Implements(v.Type()) {
				v.Set(reflect.ValueOf(x))
				return
			}
		}
	case reflect.Array:
		if depth < 4 {
			fill(v.Index(0), depth+1)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if depth < 4 {
				fill(v.Field(i), depth+1)
			}
		}
	}
}

// storeSwitches are the ways the open store, or all that was read from it, is
// left.
var storeSwitches = map[string]func(m Model) (Model, tea.Cmd){
	"picked in Stores": func(m Model) (Model, tea.Cmd) {
		m.populateStores()
		m.storesList.SelectID("store-2")
		nm, cmd, _ := storesKeys(m, key("enter"))
		return nm.(Model), cmd
	},
	"picked in the palette": func(m Model) (Model, tea.Cmd) {
		for _, c := range m.paletteCommands() {
			if c.id == "store:store-2" {
				nm, cmd := c.run(m)
				return nm.(Model), cmd
			}
		}
		panic("no palette row for store-2")
	},
	"another profile": func(m Model) (Model, tea.Cmd) {
		cmd := m.activateResolved(config.Resolved{Profile: "alpha", APIURL: "https://alpha.example", StoreID: "store-1"}, m.client, "switched")
		return m, cmd
	},
	"deleted here": func(m Model) (Model, tea.Cmd) {
		nm, cmd := m.Update(storeDeletedMsg{origin: m.mutationOrigin("", "", m.storeDeleteGen), id: "store-1"})
		return nm.(Model), cmd
	},
	"found gone": func(m Model) (Model, tea.Cmd) {
		nm, cmd := m.Update(storeCheckedMsg{gen: m.storesGen, storeID: "store-1", err: errors.New("404 store_id_not_found: Store ID not found")})
		return nm.(Model), cmd
	},
}

// A store is left as a whole: nothing of it is there afterwards, whatever
// fields it has.
func TestStoreSwitchResetsEverything(t *testing.T) {
	for name, leave := range storeSwitches {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			clean := newTestModel().(Model)
			clean.storeState = storeState{storeID: "store-1"}
			dirty := newTestModel().(Model)
			dirty.storeState = storeState{}
			fill(reflect.ValueOf(&dirty.storeState).Elem(), 0)
			all := reflect.ValueOf(&dirty.storeState).Elem()
			for i := range all.NumField() {
				if all.Field(i).IsZero() {
					t.Fatalf("%s was not filled", all.Type().Field(i).Name)
				}
			}
			dirty.storeID = "store-1"

			clean, _ = leave(clean)
			dirty, _ = leave(dirty)

			want := reflect.ValueOf(&clean.storeState).Elem()
			got := reflect.ValueOf(&dirty.storeState).Elem()
			for i := range got.NumField() {
				field := got.Type().Field(i)
				w := reflect.NewAt(field.Type, unsafe.Pointer(want.Field(i).UnsafeAddr())).Elem() //nolint:gosec // a test reads and fills unexported fields
				g := reflect.NewAt(field.Type, unsafe.Pointer(got.Field(i).UnsafeAddr())).Elem()  //nolint:gosec // a test reads and fills unexported fields
				same := reflect.DeepEqual(w.Interface(), g.Interface())
				switch field.Type.Kind() {
				case reflect.Func, reflect.Interface: // a context or what stops it
					same = w.IsNil() == g.IsNil()
				}
				if !same {
					t.Errorf("%s came along: %v, want %v", field.Name, g, w)
				}
			}
		})
	}
}

// What the old store was asked for is dropped when it lands, after every way
// of leaving it.
func TestLateAnswersOfTheStoreLeftAreDropped(t *testing.T) {
	for name, leave := range storeSwitches {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			m := newTestModel().(Model)
			old := m
			m, _ = leave(m)
			before := m.storeState

			for _, late := range []tea.Msg{
				modelLoadedMsg{storeID: "store-1", gen: old.modelGen, modelID: "model-old", graph: sampleGraph()},
				modelsListedMsg{storeID: "store-1", gen: old.modelsGen, models: []openfga.AuthorizationModel{{ID: "model-old"}}},
				tuplesLoadedMsg{storeID: "store-1", gen: old.tuplesGen, tuples: []openfga.Tuple{{}}},
				changesLoadedMsg{storeID: "store-1", gen: old.changesGen, feed: changeFeed{changes: []openfga.TupleChange{{}}}},
				assertionsLoadedMsg{storeID: "store-1", gen: old.assertLoadGen, modelID: "model-1", assertions: []openfga.Assertion{{}}},
				queryResultMsg{storeID: "store-1", gen: old.queryGen, modelID: "model-1", mode: "check"},
				resolutionMsg{storeID: "store-1", gen: old.resGen, modelID: "model-1"},
			} {
				nm, _ := m.Update(late)
				m = nm.(Model)
			}
			if got := m.storeState; !reflect.DeepEqual(got.tuples, before.tuples) || got.modelID != before.modelID ||
				len(got.models) != len(before.models) || len(got.changes) != len(before.changes) ||
				len(got.assertions) != len(before.assertions) || got.hasResult || got.showRes || got.modelLoaded != before.modelLoaded {
				t.Errorf("a late answer of the store left was taken: %+v", got)
			}
		})
	}
}

// A "/" find was typed against rows that are gone with the store.
func TestStoreSwitchEndsTheFinds(t *testing.T) {
	for name, leave := range storeSwitches {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			m := newTestModel().(Model)
			m.tuplesList.Model.SetFilterText("anne")
			m.changesList.Model.SetFilterText("anne")
			m.assertionsList.Model.SetFilterText("anne")

			m, _ = leave(m)

			for list, got := range map[string]string{"tuples": m.tuplesList.Model.FilterValue(), "changes": m.changesList.Model.FilterValue(), "assertions": m.assertionsList.Model.FilterValue()} {
				if got != "" {
					t.Errorf("%s are still filtered by %q", list, got)
				}
			}
		})
	}
}
