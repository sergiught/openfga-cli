package playground

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

var toastKey = openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}

func inTuples(t *testing.T) Model {
	t.Helper()
	m := playground(t, 150, 42)
	m = keyed(t, m, "4")
	if m.section != secTuples {
		t.Fatalf("section %v", m.section)
	}
	return m
}

func TestWriteAnotherLeavesWithTuples(t *testing.T) {
	m := inTuples(t)
	m.offerAnother(toastKey, "tuple written")
	if v := seen(m); !strings.Contains(v, "Write another") {
		t.Fatalf("not offered:\n%s", v)
	}
	m = keyed(t, m, "esc", "5")
	if v := seen(m); strings.Contains(v, "Write another") {
		t.Fatalf("still offered outside Tuples:\n%s", v)
	}
}

func TestADeleteTakesWriteAnotherAway(t *testing.T) {
	m := inTuples(t)
	m.offerAnother(toastKey, "tuple written")
	m.offerUndo(toastKey, "tuple deleted")
	// The status row draws the newest alone, a narrow terminal every one.
	if v := toastWords(m); strings.Contains(v, "Write another") || strings.Contains(v, "Tuple written") {
		t.Fatalf("write offer stays beside the undo:\n%s", v)
	}
}

// namesUndosKey is whether the drawn Undo button underlines its key.
func namesUndosKey(t *testing.T, m Model) bool {
	t.Helper()
	drawn := m.toasts.View() + m.toasts.Line()
	button := func(key string) string {
		return widget.Button{ID: "do:undo-tuple", Label: "Undo", Key: key}.View()
	}
	with, without := strings.Contains(drawn, button("u")), strings.Contains(drawn, button(""))
	if with == without || !strings.Contains(seen(m), "Undo") {
		t.Fatalf("no one Undo button:\n%s", seen(m))
	}
	return with
}

func TestUndoIsDrawnWithoutItsKeyOutsideTuples(t *testing.T) {
	m := inTuples(t)
	m.offerUndo(toastKey, "tuple deleted")
	if !namesUndosKey(t, m) {
		t.Fatal("no key in Tuples")
	}
	m = keyed(t, m, "esc", "5")
	if namesUndosKey(t, m) {
		t.Fatal("key named outside Tuples")
	}
	m = keyed(t, m, "4")
	if !namesUndosKey(t, m) {
		t.Fatal("key not back")
	}
	m = feed(t, m, undoExpiredMsg{until: m.undoUntil})
	if v := seen(m); strings.Contains(v, "Undo ") && strings.Contains(v, "Tuple deleted") {
		t.Fatalf("outlived its time:\n%s", v)
	}

	// Deleted while looking elsewhere.
	m = keyed(t, m, "esc", "5")
	m.offerUndo(toastKey, "tuple deleted")
	if namesUndosKey(t, m) {
		t.Fatal("key named outside Tuples")
	}
}

func unreachable() error {
	return &url.Error{Op: "Get", URL: "http://localhost:8080/stores", Err: errors.New("connection refused")}
}

func TestNoStoreOverALostServerSaysOneThing(t *testing.T) {
	for section, k := range map[string]string{"model": "3", "tuples": "4", "changes": "5", "queries": "6", "assertions": "7"} {
		t.Run(section, func(t *testing.T) {
			configtest.Isolate(t)
			m := newTestModel().(Model)
			m.storeID, m.stores = "", nil
			m.storesList.SetItems(nil)
			m.tuples = nil
			m.tuplesList.SetItems(nil)
			m.changes = nil
			m.changesList.SetItems(nil)
			m = sized(t, m, 150, 42)
			m = feed(t, m, storesLoadedMsg{gen: m.storesGen, err: unreachable()})
			m = keyed(t, m, k)
			v := strings.Join(strings.Fields(seen(m)), " ")
			if !strings.Contains(v, "r tries again") {
				t.Fatalf("advice:\n%s", v)
			}
			for _, no := range []string{"press 2", "open details", "↵ edit", "tab mode", "H recent"} {
				if strings.Contains(v, no) {
					t.Errorf("offers %q:\n%s", no, v)
				}
			}
			gen := m.storesGen
			if m = keyed(t, m, "r"); m.storesGen == gen {
				t.Fatalf("r did not try again:\n%s", seen(m))
			}
		})
	}
}

func TestOfflineAdviceInsideThePlaygroundLeadsBackToIt(t *testing.T) {
	m, _, _ := newTestSandbox(t)
	m = sized(t, m, 150, 42)
	m.profile = "local"
	m.answered = false
	m = feed(t, m, storesLoadedMsg{gen: m.storesGen, err: unreachable()})
	m = keyed(t, m, "2")
	v := strings.Join(strings.Fields(seen(m)), " ")
	if strings.Contains(v, "run ofga playground") || !strings.Contains(v, "1, then e changes the address") || !strings.Contains(v, "open playground on 1 Profiles") {
		t.Fatalf("advice:\n%s", seen(m))
	}
}

func TestSwitchingConnectionsDropsTheOldLoadFailure(t *testing.T) {
	m := keyed(t, playground(t, 150, 42), "2")
	m.toastLoad("stores", unreachable())
	m.toasts.Push(toast.Error, "could not write the tuple: refused")
	if v := seen(m); !strings.Contains(v, "reach") {
		t.Fatalf("no load toast:\n%s", v)
	}
	cl, _ := openfga.NewClient("http://localhost:9999")
	m.activateResolved(config.Resolved{Profile: "other", APIURL: "http://localhost:9999"}, cl, "switched")
	v := seen(m)
	if strings.Contains(v, "Can't reach") {
		t.Fatalf("old connection's error stays:\n%s", v)
	}
	if !strings.Contains(v, "write the tuple") {
		t.Fatalf("the write's toast is gone:\n%s", v)
	}
}

func TestAssertionsThatDoNotFitAreNotOffered(t *testing.T) {
	for _, n := range []int{1, 2} {
		s := newSaveServer(t)
		before := writeModel(t, s, "viewer", "editor")
		var set []openfga.Assertion
		for _, u := range []string{"user:a", "user:b"}[:n] {
			a := assertionOf(u)
			a.TupleKey.Relation = "editor"
			set = append(set, a)
		}
		if err := s.cl.Assertions.Write(t.Context(), before,
			&openfga.WriteAssertionsRequest{Assertions: set}, openfga.WithStore(s.store)); err != nil {
			t.Fatal(err)
		}
		now := writeModel(t, s, "viewer")

		m := s.screen(t)
		m.modelID = now
		tm, _ := m.Update(key("esc"))
		m = pumpUntil(t, tm, "the answer", func(m Model) bool { return !m.loading && len(m.prevSet) > 0 }, key("7")).(Model)
		v := strings.Join(strings.Fields(seen(sized(t, m, 150, 42))), " ")
		want := "The previous one has 1, but it does not fit this model."
		if n == 2 {
			want = "The previous one has 2, none of which fits this model."
		}
		if strings.Contains(v, "Copy it") || strings.Contains(v, "Copy them") || strings.Contains(v, "c copy") ||
			!strings.Contains(v, want) || !strings.Contains(v, "a add") {
			t.Fatalf("pane:\n%s", seen(sized(t, m, 150, 42)))
		}
	}
}

func TestAssertionOnATypeTheModelLacksIsNotSent(t *testing.T) {
	for name, vals := range map[string][]string{
		"object": {"user:anne", "viewer", "org:1"},
		"user":   {"org:1", "viewer", "document:1"},
		"set":    {"org:1#member", "viewer", "document:1"},
	} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			m := newTestModel().(Model)
			m.section = secAssertions
			nm, _ := m.enterForm(formWriteAssertion)
			m = nm.(Model)
			v := m.form.Values()
			copy(v, vals)
			m.form.SetValues(v)
			m, _ = submit(m)
			if m.assertionsWriting || !strings.Contains(dialogText(m), `Type "org" is not defined in the model`) {
				t.Fatalf("writing %v:\n%s", m.assertionsWriting, seen(m))
			}
		})
	}
}

func TestFormRefusalsStartWithACapital(t *testing.T) {
	g := dslGraph(t, "type user\ntype repo\n  relations\n    define owner: [user]\n")
	m := writeForm(t, *g, "user:anne", "owner", "repos:x")
	if m, _ = submit(m); !strings.Contains(dialogText(m), `Type "repos"`) {
		t.Fatalf("form:\n%s", seen(m))
	}
	// A relation that comes first is a name and keeps its case.
	m = writeForm(t, *g, "repo:x", "owner", "repo:y")
	if m, _ = submit(m); !strings.Contains(dialogText(m), "owner on a repo takes") {
		t.Fatalf("name raised:\n%s", seen(m))
	}

	q := playground(t, 150, 42)
	q = keyed(t, q, "6")
	q = feed(t, q, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	v := seen(q)
	if !strings.Contains(v, "User, relation and object are required") {
		t.Fatalf("query:\n%s", v)
	}
}

func TestTheTestsButtonSaysAddAndTheFooterLeavesItToIt(t *testing.T) {
	m, _, _ := newTestSandbox(t)
	m = sized(t, m, 150, 42)
	m.selectStore(openfga.Store{ID: "s1", Name: "github"})
	m = keyed(t, m, "8")
	v := seen(m)
	if !strings.Contains(v, "Add file") || strings.Contains(v, "New file") || strings.Contains(v, "a add") {
		t.Fatalf("tests:\n%s", v)
	}
}
