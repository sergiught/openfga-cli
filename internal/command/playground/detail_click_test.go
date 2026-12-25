package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// listSections are the sections that draw a list beside its detail.
var listSections = map[string]section{
	"profiles":   secProfiles,
	"stores":     secStores,
	"tuples":     secTuples,
	"changes":    secChanges,
	"assertions": secAssertions,
}

// twoRowsEach is a model w columns wide whose list sections hold two or more rows.
func twoRowsEach(t *testing.T, w int) Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.cli.Config.Set("alpha", config.Profile{APIURL: "https://alpha.example"})
	m.cli.Config.Set("zeta", config.Profile{APIURL: "https://zeta.example"})
	m.populateProfiles()
	anne := openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}
	bob := openfga.TupleKey{User: "user:bob", Relation: "viewer", Object: "document:roadmap"}
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: w, Height: 40},
		tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: []openfga.Tuple{{Key: anne}, {Key: bob}}},
		changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{{TupleKey: anne}, {TupleKey: bob}}}},
		assertionsLoadedMsg{storeID: m.storeID, modelID: "model-1", gen: m.assertLoadGen, assertions: []openfga.Assertion{
			{TupleKey: checkKey(anne)}, {TupleKey: checkKey(bob)},
		}},
	} {
		m, _ = send(t, m, msg)
	}
	return m
}

func checkKey(k openfga.TupleKey) openfga.CheckRequestTupleKey {
	return openfga.CheckRequestTupleKey{User: k.User, Relation: k.Relation, Object: k.Object}
}

// A row is only as wide as its list: a click over the detail beside it leaves
// the selection alone, and the wheel never moves the selection at all.
func TestMouseOverTheDetailLeavesTheListAlone(t *testing.T) {
	for name, sec := range listSections {
		t.Run(name, func(t *testing.T) {
			m := sectionOf(twoRowsEach(t, 150), sec)
			lst := m.sectionList()
			off := 0 // the rows above the list
			if sec == secAssertions && m.assertHasResults() {
				off = 1
			}
			bx, by := m.sh.MainBodyOrigin()
			w, _ := m.contentSize()
			mw, _ := m.sh.MainSize()
			row := by + off
			for lst.IndexAt(row-by-off) != 1 {
				row++
			}
			for _, tc := range []struct {
				at   string
				x    int
				want int
			}{
				{"the row's start", bx, 1},
				{"the row's end", bx + w - 1, 1},
				{"the gap", bx + w, 0},
				{"the detail", bx + w + 4, 0},
				{"the detail's end", bx + mw - 1, 0},
			} {
				lst.SelectIndex(0)
				m.View()
				m.guard = hit.Repeat{}
				m, _ = send(t, m, tea.MouseClickMsg{X: tc.x, Y: row, Button: tea.MouseLeft})
				if got := lst.Model.Index(); got != tc.want {
					t.Errorf("a click on %s selects row %d, want %d", tc.at, got, tc.want)
				}
				lst.SelectIndex(0)
				m.View()
				m, _ = send(t, m, tea.MouseWheelMsg{X: tc.x, Y: row, Button: tea.MouseWheelDown})
				if got := lst.Model.Index(); got != 0 {
					t.Errorf("the wheel over %s selects row %d, want 0", tc.at, got)
				}
			}
		})
	}
}

// Without a detail beside it the list has the whole pane, so its rows do too.
func TestClickAtTheEndOfAFullWidthRowSelectsIt(t *testing.T) {
	for name, m := range map[string]Model{
		"narrow":  twoRowsEach(t, 85),
		"compact": func() Model { m, _ := send(t, sectionOf(twoRowsEach(t, 150), secTuples), key("v")); return m }(),
	} {
		t.Run(name, func(t *testing.T) {
			m = sectionOf(m, secTuples)
			bx, by := m.sh.MainBodyOrigin()
			w, _ := m.contentSize()
			row := by
			for m.tuplesList.IndexAt(row-by) != 1 {
				row++
			}
			m.tuplesList.SelectIndex(0)
			m.View()
			m, _ = send(t, m, tea.MouseClickMsg{X: bx + w - 1, Y: row, Button: tea.MouseLeft})
			if got := m.tuplesList.Model.Index(); got != 1 {
				t.Errorf("row %d selected, want 1", got)
			}
		})
	}
}

func sectionOf(m Model, s section) Model {
	m.section, m.focus = s, shell.FocusPanel
	return m
}
