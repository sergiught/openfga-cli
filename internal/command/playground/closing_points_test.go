package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"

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
	if v := seen(m); strings.Contains(v, "Write another") || strings.Contains(v, "Tuple written") {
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

