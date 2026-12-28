package playground

import (
	"slices"
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
)

// typingAFindWithNoHit is Tuples with one row and a find that misses it.
func typingAFindWithNoHit(t *testing.T) Model {
	t.Helper()
	m := sectionOf(sizedModel(t, 130, 34), secTuples)
	m.storeID, m.storeName = "store-1", "one"
	m.tuples = []openfga.Tuple{{Key: openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "doc:1"}}}
	m.tuplesLoaded = true
	m.populateTuples()
	m = typed(t, m, "/", "z", "z", "q")
	_ = plainView(m)
	return m
}

// Enter and the pointer leave a find with no hit, as any other find.
func TestAFindWithNoHitIsLeftByEnterAndByClicks(t *testing.T) {
	m := typingAFindWithNoHit(t)
	if got := m.statusKeys(); slices.Contains(got, "↵ apply") {
		t.Errorf("there is nothing to apply: %v", got)
	}
	if m = typed(t, m, "enter"); m.filterTyping() {
		t.Error("enter seems dead")
	}
	if m = clickID(t, typingAFindWithNoHit(t), "key:a"); m.formKind == formNone {
		t.Errorf("Add did not open the form:\n%s", plainView(m))
	}
	if m = clickID(t, typingAFindWithNoHit(t), nav(secChanges)); m.section != secChanges || m.tuplesList.SettingFilter() {
		t.Errorf("section %s, Tuples still typing %v", sectionNames[m.section], m.tuplesList.SettingFilter())
	}
}

// A store that goes while its rows are being filtered leaves the typing alone,
// and its rows are not left on screen.
func TestAStoreDeletedLateDoesNotEndTheTyping(t *testing.T) {
	for name, gone := range map[string]func(Model) Model{
		"deleted here": func(m Model) Model {
			m, _ = send(t, m, storeDeletedMsg{origin: m.mutationOrigin("", "", m.storeDeleteGen), id: "store-1"})
			return m
		},
		"deleted by somebody else": func(m Model) Model {
			m.loseStore()
			return m
		},
	} {
		m := gone(typingAFindWithNoHit(t))
		m = typed(t, m, "d")
		v := plainView(m)
		if !strings.Contains(v, "/ zzqd") || m.confirm != nil || m.formKind != formNone || strings.Contains(v, "user:anne") {
			t.Errorf("%s: question %v:\n%s", name, m.confirm != nil, v)
		}
		if m = typed(t, m, "esc"); strings.Contains(plainView(m), "user:anne") {
			t.Errorf("%s: the rows came back:\n%s", name, plainView(m))
		}
	}
}

// A key pressed right after the text of a find acts on the rows of that text,
// not on those the list showed before.
func TestAKeyAfterAFindActsOnItsRows(t *testing.T) {
	m := sectionOf(sizedModel(t, 130, 34), secTuples)
	m.storeID, m.storeName = "store-1", "one"
	m.tuples = []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "doc:1"}},
		{Key: openfga.TupleKey{User: "user:bob", Relation: "viewer", Object: "doc:2"}},
	}
	m.tuplesLoaded = true
	m.populateTuples()
	m = typed(t, m, "/", "b", "o", "b", "enter", "d")
	if m.confirm == nil || !strings.Contains(m.confirm.subject, "user:bob") {
		t.Errorf("d after /bob asks about %+v\n%s", m.confirm, plainView(m))
	}
}
