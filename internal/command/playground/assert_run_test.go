package playground

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// A run's answer is for the set it was asked about, never for the rows that have
// taken their place.
func TestAssertionRunDoesNotLandOnAnotherSet(t *testing.T) {
	configtest.Isolate(t)

	edited := assertionOf("user:bob")
	edited.Expectation = false
	written := func(set ...openfga.Assertion) func(*testing.T, Model) Model {
		return func(t *testing.T, m Model) Model {
			t.Helper()
			m.assertOrderNext = set
			m, _ = send(t, m, assertionsWrittenMsg{origin: m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), modelID: m.assertModelID})
			return m
		}
	}
	a, b, c := assertionOf("user:anne"), assertionOf("user:bob"), assertionOf("user:cy")
	changes := map[string]func(*testing.T, Model) Model{
		"delete above": func(t *testing.T, m Model) Model {
			t.Helper()
			m, _ = send(t, m, key("k"))
			m, _ = send(t, m, key("d"))
			m, _ = send(t, m, key("y"))
			return written(b, c)(t, m)
		},
		"edit": written(a, edited, c),
		"reload, changed": func(t *testing.T, m Model) Model {
			t.Helper()
			m, _ = send(t, m, assertionsLoadedMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertLoadGen, assertions: []openfga.Assertion{c, a}})
			return m
		},
		"model switch": func(t *testing.T, m Model) Model {
			t.Helper()
			m.clearResourcePending()
			m, _ = send(t, m, assertionsLoadedMsg{storeID: m.storeID, modelID: m.modelID, gen: m.assertLoadGen, assertions: []openfga.Assertion{c, a, b}})
			return m
		},
	}
	for name, change := range changes {
		for _, run := range []string{"enter", "t"} {
			t.Run(name+", "+run, func(t *testing.T) {
				m := threeAssertions(t, 150, 42)
				m, _ = send(t, m, key("j"))
				m, _ = send(t, m, key(run))
				gen, model := m.assertGen, m.assertModelID
				if !strings.Contains(seen(m), "running") {
					t.Fatalf("not running:\n%s", seen(m))
				}
				m = change(t, m)
				check := func(when string) {
					t.Helper()
					if got := stripANSIView(m.assertionsList.View()); strings.Contains(got, "running") || strings.Contains(got, "passed") {
						t.Errorf("%s:\n%s", when, got)
					}
				}
				check("after the change")
				ok := assertResult{ran: true, expected: true, got: true, pass: true}
				if run == "t" {
					m, _ = send(t, m, assertTestMsg{storeID: m.storeID, modelID: model, gen: gen, results: []assertResult{ok, ok, ok}, passed: 3, total: 3})
				} else {
					m, _ = send(t, m, assertOneMsg{storeID: m.storeID, modelID: model, gen: gen, idx: 1, result: ok})
				}
				check("after the answer")
			})
		}
	}
}

func TestAssertionRunSurvivesAReloadOfTheSameSet(t *testing.T) {
	configtest.Isolate(t)

	m := threeAssertions(t, 150, 42)
	m, _ = send(t, m, key("enter"))
	gen := m.assertGen
	m, _ = send(t, m, assertionsLoadedMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertLoadGen, assertions: slices.Clone(m.assertions)})
	if got := stripANSIView(m.assertionsList.View()); !strings.Contains(got, "running") {
		t.Fatalf("the run was dropped:\n%s", got)
	}
	ok := assertResult{ran: true, expected: true, got: true, pass: true}
	m, _ = send(t, m, assertOneMsg{storeID: m.storeID, modelID: m.assertModelID, gen: gen, idx: 0, result: ok})
	if got := stripANSIView(m.assertionsList.View()); strings.Count(got, "passed") != 1 || strings.Contains(got, "running") {
		t.Errorf("want the verdict:\n%s", got)
	}
}

// Rows rebuilt under a "/" filter keep the selected one.
func TestFilteredSelectionSurvivesRebuilds(t *testing.T) {
	m := agedChangesModel(t, time.Now())
	m.changes, m.assertions, m.assertionsLoaded = nil, nil, true
	for i := range 200 {
		u := "user:" + strconv.Itoa(i)
		m.changes = append(m.changes, openfga.TupleChange{TupleKey: tupleOn(u, "document:a").Key, Operation: "TUPLE_OPERATION_WRITE", Timestamp: time.Now()})
		m.assertions = append(m.assertions, assertionOf(u))
	}
	m.populateChanges()
	m.populateAssertions()
	for name, sec := range map[string]section{"changes": secChanges, "assertions": secAssertions} {
		t.Run(name, func(t *testing.T) {
			m := sized(t, m, 150, 24)
			m.section = sec
			list := m.changesList
			if sec == secAssertions {
				list = m.assertionsList
			}
			list.Model.SetFilterText("user:1")
			list.Model.Select(40)
			selected := func() string {
				it, _ := list.Selected()
				return it.TitleText + " " + strconv.Itoa(it.Index)
			}
			want := selected()
			check := func(when string) {
				t.Helper()
				if got := selected(); got != want {
					t.Errorf("%s: selected %q, want %q", when, got, want)
				}
			}
			m = sized(t, m, 80, 24)
			check("narrower")
			m = sized(t, m, 150, 24)
			check("wider again")
			if sec == secChanges {
				m.populateChanges()
				check("ages")
				return
			}
			m.beginAssertRun(-1)
			check("run started")
			next, _ := m.Update(assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, results: make([]assertResult, 200)})
			m = next.(Model)
			check("run answered")
		})
	}
}

// Names are the last to be cut.
func TestLongNameTakesExpectedAndTimeBeforeItIsCut(t *testing.T) {
	const long = "user:nobody-with-a-really-long-identifier@example.com"
	m := agedChangesModel(t, time.Now())
	m.changes[0].TupleKey.User = long
	m.assertions, m.assertionsLoaded = []openfga.Assertion{assertionOf(long)}, true
	m.populateChanges()
	m.populateAssertions()
	// Each list at a width where its name only fits without the last column.
	for name, got := range map[string]string{"changes": sized(t, m, 92, 30).changesList.View(), "assertions": sized(t, m, 102, 30).assertionsList.View()} {
		got = stripANSIView(got)
		if strings.Contains(got, "When") || strings.Contains(got, "Expected") {
			t.Errorf("%s: the last column stays:\n%s", name, got)
		}
		if !strings.Contains(got, long) {
			t.Errorf("%s: the name is cut:\n%s", name, got)
		}
	}
}

func TestCompactChangeNamesItsCondition(t *testing.T) {
	m := agedChangesModel(t, time.Now())
	m.changes[0].TupleKey.Condition = &openfga.RelationshipCondition{Name: "office_hours"}
	m.populateChanges()
	m = sized(t, m, 150, 42)
	m, _ = send(t, m, tea.KeyPressMsg{Code: 'v', Text: "v"})
	if got := stripANSIView(m.changesList.View()); !strings.Contains(got, "document:a [office_hours]") {
		t.Errorf("no condition:\n%s", got)
	}
	m.changesList.Model.SetFilterText("office_hours")
	if n := len(m.changesList.Model.VisibleItems()); n != 1 {
		t.Errorf("filter finds %d rows", n)
	}
}
