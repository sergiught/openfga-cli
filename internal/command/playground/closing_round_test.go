package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// The rows of the store that was left are gone with it: the footer over a lost
// server offers nothing to do with them.
func TestASwitchToALostServerLeavesNoRowsBehind(t *testing.T) {
	for name, k := range map[string]string{"tuples": "4", "changes": "5", "assertions": "7"} {
		t.Run(name, func(t *testing.T) {
			m, a, _ := newTestSandbox(t)
			m = sized(t, m, 150, 42)
			m.selectStore(openfga.Store{ID: "s1", Name: "github"})
			m.modelID = "model-1"
			m = feed(t, m, tuplesLoadedMsg{storeID: "s1", gen: m.tuplesGen, tuples: []openfga.Tuple{{Key: toastKey}}})
			m.changesGen++
			m = feed(t, m, changesLoadedMsg{storeID: "s1", gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{{TupleKey: toastKey}}}})
			m = feed(t, m, assertionsLoadedMsg{storeID: "s1", modelID: "model-1", gen: m.assertLoadGen, assertions: []openfga.Assertion{{TupleKey: openfga.CheckRequestTupleKey{User: toastKey.User, Relation: toastKey.Relation, Object: toastKey.Object}}}})
			m.models = []openfga.AuthorizationModel{{ID: "model-1"}}
			m.populateModels()
			m.historyList.SetItems([]uilist.Item{{TitleText: "check"}})
			for _, l := range m.storeLists() {
				require.NotEmpty(t, l.Model.Items())
			}

			a.Config.Set("real", config.Profile{APIURL: "http://127.0.0.1:1"})
			require.NoError(t, a.Config.Save())
			m.switchProfile("real")
			m = feed(t, m, storesLoadedMsg{gen: m.storesGen, err: unreachable()})
			m = keyed(t, m, k)

			v := seen(m)
			assert.Contains(t, v, "press r to try again")
			for _, no := range []string{"open details", "/ filter"} {
				assert.NotContains(t, v, no)
			}
			for _, l := range m.storeLists() {
				assert.Empty(t, l.Model.Items())
			}
		})
	}
}
