package playground

import (
	"slices"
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
	m.tuplesList.ResyncFilter() // the list matches in the background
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
