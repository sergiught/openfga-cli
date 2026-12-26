package playground

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
)

// inHours is a contextual tuple on document:roadmap under in_hours.
func inHours(user string, hour int) openfga.TupleKey {
	k := openfga.TupleKey{User: user, Relation: "viewer", Object: "document:roadmap"}
	if hour > 0 {
		k.Condition = &openfga.RelationshipCondition{Name: "in_hours", Context: map[string]any{"hour": float64(hour)}}
	}
	return k
}

// editContextual stores an assertion with these contextual tuples on an
// embedded server and opens its edit form with the tuples' text replaced.
func editContextual(t *testing.T, tuples []openfga.TupleKey, text string) (*saveServer, string, tea.Model) {
	t.Helper()
	s := newSaveServer(t)
	model := hoursModel(t, s, "hour: int")
	a := assertionOf("user:a")
	a.ContextualTuples = tuples
	if err := s.cl.Assertions.Write(t.Context(), model, &openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{a}}, openfga.WithStore(s.store)); err != nil {
		t.Fatal(err)
	}
	m := s.screen(t)
	m.modelID = model
	tm, _ := m.Update(key("esc"))
	tm = pumpUntil(t, tm, "the assertion", func(m Model) bool { return !m.loading && len(m.assertions) == 1 }, key("7"))
	tm, _ = tm.Update(key("e"))
	form := tm.(Model).form
	vals := form.Values()
	if text != "" {
		vals[6] = text
	}
	form.SetValues(vals)
	form.MarkDirty()
	return s, model, tm
}

// save presses ctrl+s and waits for the write, if one started.
func saveForm(t *testing.T, tm tea.Model) tea.Model {
	t.Helper()
	return pumpUntil(t, tm, "the save", func(m Model) bool { return !m.assertionsWriting },
		tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
}

func contextualStored(t *testing.T, s *saveServer, model string) string {
	t.Helper()
	set := s.stored(t, model)
	if len(set) != 1 {
		t.Fatalf("stored %+v", set)
	}
	var out []string
	for _, k := range set[0].ContextualTuples {
		part := k.User
		if k.Condition != nil {
			part += " " + formatContextJSON(k.Condition.Context)
		}
		out = append(out, part)
	}
	return strings.Join(out, ", ")
}

func TestSavingKeepsTheConditionOfEachContextualTuple(t *testing.T) {
	for name, c := range map[string]struct {
		tuples     []openfga.TupleKey
		text, want string
	}{
		"same triple twice": {
			[]openfga.TupleKey{inHours("user:a", 9), inHours("user:a", 17)}, "",
			`user:a {"hour":9}, user:a {"hour":17}`,
		},
		"one tuple edited": {
			[]openfga.TupleKey{inHours("user:a", 9), inHours("user:b", 17)},
			"user:c viewer document:roadmap; user:b viewer document:roadmap",
			`user:c {"hour":9}, user:b {"hour":17}`,
		},
		"a tuple removed": {
			[]openfga.TupleKey{inHours("user:a", 9), inHours("user:b", 17)},
			"user:b viewer document:roadmap",
			`user:b {"hour":17}`,
		},
		"a tuple added": {
			[]openfga.TupleKey{inHours("user:a", 9)},
			"user:b viewer document:roadmap; user:a viewer document:roadmap",
			`user:b, user:a {"hour":9}`,
		},
	} {
		s, model, tm := editContextual(t, c.tuples, c.text)
		tm = saveForm(t, tm)
		if e := tm.(Model).formErr; e != "" {
			t.Errorf("%s: %s", name, e)
			continue
		}
		if got := contextualStored(t, s, model); got != c.want {
			t.Errorf("%s: stored %s, want %s", name, got, c.want)
		}
	}
}

// What the form can't carry over is said first, and saved only when asked again.
func TestSavingSaysWhichConditionsGoBeforeItDropsThem(t *testing.T) {
	for name, c := range map[string]struct {
		tuples                 []openfga.TupleKey
		text, said, want, kept string
	}{
		"two tuples edited": {
			[]openfga.TupleKey{inHours("user:a", 9), inHours("user:b", 17)},
			"user:c viewer document:roadmap; user:d viewer document:roadmap",
			"2 conditions", "user:c, user:d", `user:a {"hour":9}, user:b {"hour":17}`,
		},
		"another tuple in its place": {
			[]openfga.TupleKey{inHours("user:a", 9)},
			"user:b viewer document:other",
			"the condition in_hours on user:a viewer document:roadmap", "user:b", `user:a {"hour":9}`,
		},
		"one of two alike": {
			[]openfga.TupleKey{inHours("user:a", 9), inHours("user:a", 17)},
			"user:a viewer document:roadmap",
			"the condition in_hours on user:a viewer document:roadmap", `user:a {"hour":9}`, `user:a {"hour":9}, user:a {"hour":17}`,
		},
	} {
		s, model, tm := editContextual(t, c.tuples, c.text)
		tm = saveForm(t, tm)
		m := tm.(Model)
		m.width, m.height = 140, 40
		m.resize()
		view := strings.Join(strings.Fields(plainView(m)), " ")
		if m.formKind != formWriteAssertion || !strings.Contains(m.formErr, c.said) || !strings.Contains(view, "Save again") {
			t.Errorf("%s: form %v, said %q", name, m.formKind == formWriteAssertion, m.formErr)
		}
		if got := contextualStored(t, s, model); got != c.kept {
			t.Errorf("%s: written before the second save: %s", name, got)
		}
		tm, _ = tm.Update(key("enter")) // closes the dialog
		saveForm(t, tm)
		if got := contextualStored(t, s, model); got != c.want {
			t.Errorf("%s: stored %s, want %s", name, got, c.want)
		}
	}
}

// A model that lands while the form offers to add a lost entry as a new one must
// not take the original, and its conditions, away.
func TestAddingAsNewAfterTheModelMovedKeepsTheConditions(t *testing.T) {
	s, model, tm := editContextual(t, []openfga.TupleKey{inHours("user:a", 9)}, "")
	// Somebody else removes the entry, so the save offers it as a new one.
	if err := s.cl.Assertions.Write(t.Context(), model, &openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{}}, openfga.WithStore(s.store)); err != nil {
		t.Fatal(err)
	}
	tm = saveForm(t, tm)
	if m := tm.(Model); !m.assertAsNew || m.formKind != formWriteAssertion {
		t.Fatalf("no offer to add it as new: %q", m.formErr)
	}
	newer := hoursModel(t, s, "hour: int")
	m := tm.(Model)
	tm = pumpUntil(t, tm, "the newer model", func(m Model) bool { return m.modelID == newer && !m.loading },
		loadModelCmd(t.Context(), s.cl, s.store, m.modelGen)())
	tm, _ = tm.Update(key("enter")) // closes the dialog
	saveForm(t, tm)
	if got := contextualStored(t, s, newer); got != `user:a {"hour":9}` {
		t.Errorf("stored %s", got)
	}
}

// A second save drops only what the first one named: another loss is said too.
func TestSavingAsksAgainWhenAnotherConditionWouldGo(t *testing.T) {
	const doc = " viewer document:roadmap"
	before := []openfga.TupleKey{inHours("user:a", 9), inHours("user:b", 17), inHours("user:c", 3)}
	s, model, tm := editContextual(t, before,
		"user:x viewer document:other; user:y viewer document:other; user:c"+doc)
	tm = saveForm(t, tm)
	tm, _ = tm.Update(key("enter")) // closes the dialog
	form := tm.(Model).form
	vals := form.Values()
	// b is typed back, and c is replaced instead: two again, the first still a.
	vals[6] = "user:x viewer document:other; user:b" + doc + "; user:z viewer document:other"
	form.SetValues(vals)
	tm = saveForm(t, tm)
	if m := tm.(Model); m.formKind != formWriteAssertion || m.formErr == "" {
		t.Fatalf("saved unasked: %s", contextualStored(t, s, model))
	}
	if got := contextualStored(t, s, model); got != `user:a {"hour":9}, user:b {"hour":17}, user:c {"hour":3}` {
		t.Errorf("written before the second save: %s", got)
	}
}

// A condition stays with its tuple, or with one retyped where it stands. Every
// other way it would go is named.
func TestKeepConditionsByShape(t *testing.T) {
	a, b := inHours("user:a", 9), inHours("user:b", 0)
	zed, newer := inHours("user:zed", 0), inHours("user:new", 0)
	bare := inHours("user:a", 0)
	a17 := inHours("user:a", 17)
	for name, c := range map[string]struct {
		before, edited []openfga.TupleKey
		kept           []openfga.TupleKey
		lost           int
	}{
		"delete":                  {[]openfga.TupleKey{a, b}, []openfga.TupleKey{b}, []openfga.TupleKey{b}, 0},
		"delete and append":       {[]openfga.TupleKey{a, b}, []openfga.TupleKey{b, zed}, []openfga.TupleKey{b, zed}, 1},
		"insert before":           {[]openfga.TupleKey{a, b}, []openfga.TupleKey{newer, a, b}, []openfga.TupleKey{newer, a, b}, 0},
		"swap":                    {[]openfga.TupleKey{a, b, zed}, []openfga.TupleKey{zed, b, a}, []openfga.TupleKey{zed, b, a}, 0},
		"retype one":              {[]openfga.TupleKey{a, b}, []openfga.TupleKey{zed, b}, []openfga.TupleKey{inHours("user:zed", 9), b}, 0},
		"retype and swap":         {[]openfga.TupleKey{a, b}, []openfga.TupleKey{b, zed}, []openfga.TupleKey{b, zed}, 1},
		"retype and delete":       {[]openfga.TupleKey{a, b, a17}, []openfga.TupleKey{zed, b}, []openfga.TupleKey{zed, b}, 2},
		"twins, one deleted":      {[]openfga.TupleKey{a, a17}, []openfga.TupleKey{bare}, []openfga.TupleKey{a}, 1},
		"twins, the bare one too": {[]openfga.TupleKey{bare, a}, []openfga.TupleKey{bare}, []openfga.TupleKey{bare}, 1},
		// The one left has the text and the condition of the first.
		"twins, the bare one last": {[]openfga.TupleKey{a, bare}, []openfga.TupleKey{bare}, []openfga.TupleKey{a}, 0},
	} {
		// The form's text has no conditions.
		edited := slices.Clone(c.edited)
		for i := range edited {
			edited[i].Condition = nil
		}
		lost := keepConditions(edited, c.before)
		if !reflect.DeepEqual(edited, c.kept) || len(lost) != c.lost {
			t.Errorf("%s: kept %s, lost %d", name, describeTuples(edited), len(lost))
		}
	}
}

func describeTuples(tuples []openfga.TupleKey) (out []string) {
	for _, k := range tuples {
		if k.Condition != nil {
			k.User += " " + formatContextJSON(k.Condition.Context)
		}
		out = append(out, k.User)
	}
	return out
}
