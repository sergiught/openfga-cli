package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// storeModels is storeChoices whose stores have models: loads counts the reads
// by store, and a store not in models has none to give.
func storeModels(t *testing.T, loads *[]string, models ...string) Options {
	t.Helper()
	lm, err := modeltest.LoadModelBytes([]byte(twoTypeModel))
	if err != nil {
		t.Fatal(err)
	}
	load := func(id string) func(context.Context) (*openfga.AuthorizationModel, error) {
		return func(context.Context) (*openfga.AuthorizationModel, error) {
			*loads = append(*loads, id)
			for _, has := range models {
				if has == id {
					return lm.SDK, nil
				}
			}
			return nil, errors.New("no model there")
		}
	}
	store := &fakeStore{}
	opts := storeChoices(store, nil, twoStores...)
	use := opts.UseStore
	opts.UseStore = func(id string) (*ApplyTarget, string) {
		a, why := use(id)
		a.LoadModel = load(id)
		return a, why
	}
	return opts
}

func TestTheModelDialogFollowsThePickedStore(t *testing.T) {
	var loads []string
	h := loadedWsWith(t, twoRules, storeModels(t, &loads, otherStoreID))
	h.resize(130, 40)
	choose(h, "4")
	h.press("down", "enter")
	h.press("1", "m")
	if view := plain(h.view()); !strings.Contains(view, "The store model (profile") || !strings.Contains(view, "staging") {
		t.Fatalf("no row for the picked store:\n%s", view)
	}
	h.press("enter")
	h.run()
	if len(loads) != 1 || loads[0] != otherStoreID || h.w.sess.Index == nil {
		t.Fatalf("loads = %v, model = %q\n%s", loads, h.w.model.label, h.view())
	}
}

func TestALoadedStoreModelIsReadAgainFromThePickedStore(t *testing.T) {
	for name, tc := range map[string]struct {
		has  []string
		want string
		kept bool
	}{
		"read":   {[]string{applyStoreID, otherStoreID}, "Checking against the model of store staging", true},
		"failed": {[]string{applyStoreID}, "Could not read the model of store", false},
	} {
		t.Run(name, func(t *testing.T) {
			var loads []string
			opts := storeModels(t, &loads, tc.has...)
			first, _ := opts.UseStore(applyStoreID)
			opts.Apply, opts.Store, opts.LoadStoreModel = first, "profile p, store "+applyStoreID, first.LoadModel
			h := loadedWsWith(t, twoRules, opts)
			h.resize(160, 40)
			h.cmds = append(h.cmds, h.w.useModel(modelChoice{kind: modelStore}))
			h.run()
			choose(h, "4")
			h.press("down", "enter")
			h.run()
			if len(loads) != 2 || loads[1] != otherStoreID {
				t.Fatalf("loads = %v", loads)
			}
			if view := plain(h.view()); !strings.Contains(view, tc.want) {
				t.Fatalf("no %q:\n%s", tc.want, view)
			}
			if (h.w.sess.Index != nil) != tc.kept {
				t.Fatalf("model = %q", h.w.model.label)
			}
		})
	}
}

func TestAModelFromAFileStaysWhenTheStoreChanges(t *testing.T) {
	var loads []string
	h := loadedWsWith(t, twoRules, storeModels(t, &loads))
	h.resize(130, 40)
	path := h.w.path + ".fga"
	writeFile(t, path, twoTypeModel)
	h.cmds = append(h.cmds, h.w.useModel(modelChoice{kind: modelFile, path: path}))
	choose(h, "4")
	h.press("down", "enter")
	h.run()
	if len(loads) != 0 || h.w.model.path != path {
		t.Fatalf("loads = %v, model = %q", loads, h.w.model.label)
	}
}
