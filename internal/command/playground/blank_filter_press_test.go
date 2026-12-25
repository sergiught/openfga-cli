package playground

import (
	"context"
	"io"
	"reflect"
	"runtime"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// twoRows is the playground with two rows in every list that takes "/".
func twoRows(t *testing.T) Model {
	t.Helper()
	configtest.Isolate(t)
	cfg := config.New()
	cfg.Set("alpha", config.Profile{APIURL: "https://alpha.example"})
	cfg.Set("zeta", config.Profile{APIURL: "https://zeta.example"})
	require.NoError(t, cfg.Use("zeta"))
	cl, err := openfga.NewClient("http://localhost:8080")
	require.NoError(t, err)
	m := newModel(context.Background(), cli.New(log.New(io.Discard), cfg, "test"), cl, "store-1", "")
	m = sized(t, m, 150, 42)
	keys := []openfga.TupleKey{
		{User: "user:anne", Relation: "owner", Object: "document:a"},
		{User: "user:bob", Relation: "owner", Object: "document:b"},
	}
	for _, msg := range []tea.Msg{
		storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}, {ID: "store-2", Name: "other"}}},
		modelLoadedMsg{modelID: "model-1", graph: sampleGraph()},
		modelsListedMsg{models: []openfga.AuthorizationModel{{ID: "model-2", SchemaVersion: "1.1"}, {ID: "model-1", SchemaVersion: "1.1"}}},
		tuplesLoadedMsg{tuples: []openfga.Tuple{{Key: keys[0]}, {Key: keys[1]}}},
		changesLoadedMsg{gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
			{TupleKey: keys[0], Operation: "TUPLE_OPERATION_WRITE"},
			{TupleKey: keys[1], Operation: "TUPLE_OPERATION_WRITE"},
		}}},
		assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{
			{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:a"}, Expectation: true},
			{TupleKey: openfga.CheckRequestTupleKey{User: "user:bob", Relation: "viewer", Object: "document:b"}, Expectation: true},
		}},
	} {
		m = feed(t, m, msg)
	}
	return m
}

// A filter with nothing typed draws no selection, so no press under one may
// open a row.
func TestPressingARowUnderABlankFilterOnlySelectsIt(t *testing.T) {
	for name, s := range map[string]section{
		"profiles": secProfiles, "stores": secStores, "tuples": secTuples,
		"changes": secChanges, "assertions": secAssertions,
	} {
		for row := range 2 {
			t.Run(name+" row "+strconv.Itoa(row), func(t *testing.T) {
				m := clickID(t, twoRows(t), nav(s))
				m = press(t, m, "/")
				require.True(t, m.filterTyping(), "%s", seen(m))
				compact := m.compact
				x, y := regionAt(t, m, "row:"+name+":"+strconv.Itoa(row))
				m.guard = hit.Repeat{}
				nm, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				m = nm.(Model)

				// A selection that moves starts its animation's tick, and no more.
				if cmd != nil {
					assert.Contains(t, runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name(), "bubbletea/v2.Tick", "nothing is sent")
				}
				assert.False(t, m.filterTyping())
				require.NotNil(t, m.activeList(), "the press left the list:\n%s", seen(m))
				assert.False(t, m.activeList().FilterApplied())
				assert.Equal(t, row, m.activeList().Model.Index())
				assert.Equal(t, "store-1", m.storeID)
				assert.Equal(t, "zeta", m.cli.Config.Active)
				assert.Equal(t, compact, m.compact)
			})
		}
	}
}

// In a picker a press is the choice, under a blank filter too.
func TestPressingAPickerRowUnderABlankFilterChoosesIt(t *testing.T) {
	m := clickID(t, twoRows(t), nav(secModel))
	m = press(t, m, "m")
	m = press(t, m, "/")
	require.True(t, m.filterTyping(), "%s", seen(m))
	x, y := regionAt(t, m, "row:models:0")
	m.guard = hit.Repeat{}
	nm, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	assert.False(t, nm.(Model).modelPicking)
	assert.NotNil(t, cmd, "the chosen model is loaded")
}
