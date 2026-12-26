package playground

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

func apiErr() error {
	return fmt.Errorf("write: %w", &openfga.ErrorResponse{
		Response: &http.Response{StatusCode: http.StatusBadRequest},
		Code:     "validation_error", Message: "type 'document' not found",
	})
}

func TestErrStrUsesServerMessage(t *testing.T) {
	got := errStr(apiErr())
	if !strings.Contains(got, "type 'document' not found") || strings.Contains(got, "POST") || strings.Contains(got, "http://") {
		t.Fatalf("errStr = %q", got)
	}
	if got := errStr(&openfga.ErrorResponse{Code: "internal_error"}); got != "internal_error" {
		t.Fatalf("code fallback = %q", got)
	}
	if got := errStr(errors.New("plain boom")); got != "plain boom" {
		t.Fatalf("non-API error changed: %q", got)
	}
}

// submitTupleForm opens the add-tuple form, types a tuple and submits it.
func submitTupleForm(t *testing.T) Model {
	t.Helper()
	m := newTestModel().(Model)
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	m.form.SetValues([]string{"user:anne", "owner", "document:budget", "", ""})
	nm, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	m = nm.(Model)
	if m.formKind != formNone || !m.tupleMutating {
		t.Fatalf("submit did not dispatch: formKind=%v mutating=%v", m.formKind, m.tupleMutating)
	}
	return m
}

func TestFailedTupleWriteReopensForm(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: apiErr()})
	got := nm.(Model)
	if got.formKind != formWriteTuple {
		t.Fatalf("formKind = %v, want formWriteTuple", got.formKind)
	}
	vals := got.form.Values()
	if vals[0] != "user:anne" || vals[1] != "owner" || vals[2] != "document:budget" {
		t.Fatalf("form values = %q", vals)
	}
	if !strings.Contains(got.formErr, "type 'document' not found") {
		t.Fatalf("formErr = %q", got.formErr)
	}
}

func TestFailedTupleWriteAfterLeavingDoesNotReopen(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	m.section = secModel
	nm, cmd := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: apiErr()})
	got := nm.(Model)
	if got.formKind != formNone || got.formErr != "" {
		t.Fatalf("form reopened after the user moved on: kind=%v err=%q", got.formKind, got.formErr)
	}
	if cmd == nil {
		t.Fatal("expected an error toast")
	}
}

// The form comes back with its values, and says that a request which was sent
// may have been carried out.
func TestFailedTupleWriteConnectionErrorReopens(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: errors.New("read: connection reset by peer")})
	got := nm.(Model)
	if got.formKind != formWriteTuple || !got.connLost || !strings.Contains(got.formErr, maybeArrived) {
		t.Fatalf("kind=%v connLost=%v err=%q", got.formKind, got.connLost, got.formErr)
	}
}

// A click outside any dialog acts exactly like esc; a click inside keeps it.
func TestOutsideClickActsAsEsc(t *testing.T) {
	configtest.Isolate(t)
	click := tea.MouseClickMsg{Button: tea.MouseLeft, X: 0, Y: 0}

	m := newTestModel().(Model)
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	m.form.SetValues([]string{"user:anne", "", "", "", ""})
	_ = m.viewString()
	if m.sh.InDialog(0, 0) {
		t.Fatal("test premise: 0,0 must be outside the dialog")
	}
	inside := tea.MouseClickMsg{Button: tea.MouseLeft, X: m.width / 2, Y: m.height / 2}
	if !m.sh.InDialog(inside.X, inside.Y) {
		t.Fatal("test premise: the screen centre must be inside the dialog")
	}
	nm, _ = m.handleClick(inside)
	if got := nm.(Model); got.formKind != formWriteTuple || got.form.Values()[0] != "user:anne" {
		t.Fatalf("inside click disturbed the form: kind=%v vals=%q", got.formKind, got.form.Values())
	}
	m.View()
	nm, _ = m.handleClick(click)
	if got := nm.(Model); got.formKind != formNone {
		t.Fatalf("outside click left the form open: kind=%v", got.formKind)
	}

	m = newTestModel().(Model)
	m.confirm = &confirmAction{action: "delete", subject: "x"}
	m.View()
	nm, _ = m.handleClick(click)
	if nm.(Model).confirm != nil {
		t.Fatal("outside click left the confirm dialog open")
	}

	m = newTestModel().(Model)
	m.formErr = "boom"
	m.View()
	nm, _ = m.handleClick(click)
	if nm.(Model).formErr != "" {
		t.Fatal("outside click left the error dialog open")
	}

	m = newTestModel().(Model)
	m.helpOpen = true
	m.View()
	nm, _ = m.handleClick(click)
	if nm.(Model).helpOpen {
		t.Fatal("outside click must close help")
	}

	m = newTestModel().(Model)
	m.openPalette()
	m.View()
	nm, _ = m.handleClick(click)
	if nm.(Model).pal != nil {
		t.Fatal("outside click must close the palette")
	}
}

// dupTupleErr is the embedded server's reply to writing a tuple that already
// exists, captured from a real double write.
func dupTupleErr() error {
	return &openfga.InternalError{ErrorResponse: &openfga.ErrorResponse{
		Message: "cannot write a tuple which already exists: user: 'user:anne', relation: 'viewer', object: 'document:budget': tuple to be written already existed or the tuple to be deleted did not exist",
	}}
}

func TestDuplicateTupleErrorUsesTupleNotation(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: dupTupleErr()})
	got := nm.(Model)
	first, rest, _ := strings.Cut(got.formErr, "\n")
	if first != "tuple user:anne viewer document:budget already exists" {
		t.Fatalf("first line = %q", first)
	}
	if !strings.Contains(rest, "user: 'user:anne', relation: 'viewer'") {
		t.Fatalf("raw server text missing below: %q", rest)
	}
}

func TestOtherTupleWriteErrorStaysRaw(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: apiErr()})
	if got := nm.(Model).formErr; got != "type 'document' not found" {
		t.Fatalf("formErr = %q", got)
	}
}

func TestDuplicateTupleErrorKeepsCondition(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	m.tupleDraft = []string{"user:anne", "viewer", "document:budget", "non_expired_grant", `{"grant_duration":"10m"}`}
	want := fga.FormatTuple(openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "document:budget",
		Condition: &openfga.RelationshipCondition{Name: "non_expired_grant"}})
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: dupTupleErr()})
	first, _, _ := strings.Cut(nm.(Model).formErr, "\n")
	if first != "tuple "+want+" already exists" || !strings.Contains(first, "[non_expired_grant]") {
		t.Fatalf("first line = %q, want tuple %q", first, want)
	}
}

// An empty user, relation or object is flagged on the field itself, with focus
// on the first one missing, not in a modal error dialog.
func TestWriteFormsFlagEmptyPartsInline(t *testing.T) {
	for name, kind := range map[string]formKind{"tuple": formWriteTuple, "assertion": formWriteAssertion} {
		for idx, want := range []string{"user required", "relation required", "object required"} {
			t.Run(name+"/"+want, func(t *testing.T) {
				m := newTestModel().(Model)
				nm, _ := m.enterForm(kind)
				m = nm.(Model)
				vals := m.form.Values()
				vals[0], vals[1], vals[2] = "user:anne", "viewer", "document:budget"
				vals[idx] = ""
				m.form.SetValues(vals)
				nm, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
				m = nm.(Model)
				if m.formErr != "" || m.formKind != kind {
					t.Fatalf("want the form still open with no modal, got formKind=%v formErr=%q", m.formKind, m.formErr)
				}
				if m.form.FocusedIndex() != idx || m.form.FocusedError() != want {
					t.Fatalf("focus=%d err=%q, want %d %q", m.form.FocusedIndex(), m.form.FocusedError(), idx, want)
				}
			})
		}
	}
}
