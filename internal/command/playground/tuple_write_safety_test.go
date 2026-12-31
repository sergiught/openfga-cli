package playground

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// flat is the view as text, on one line, so that a wrapped message still reads.
func flat(m Model) string {
	s := ansi.Strip(m.viewString())
	s = strings.NewReplacer("│", " ", "┃", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// toastText is the toasts as one line: they wrap inside their border.
func toastText(m Model) string {
	s := ansi.Strip(m.toasts.View())
	s = strings.NewReplacer("│", " ", "┃", " ", "▎", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// dialogText is what the error dialog draws, as one line: the screen behind it
// shares its rows.
func dialogText(m Model) string {
	lines := strings.Split(ansi.Strip(m.viewString()), "\n")
	for _, l := range lines {
		before, _, found := strings.Cut(l, "│ Error")
		if !found {
			continue
		}
		left := len([]rune(before))
		var words []string
		for _, row := range lines {
			r := []rune(row)
			if len(r) <= left || r[left] != '│' {
				continue
			}
			inside, _, _ := strings.Cut(string(r[left+1:]), "│")
			words = append(words, strings.Fields(inside)...)
		}
		return strings.Join(words, " ")
	}
	return ""
}

// writeForm opens the Write Tuple form in Tuples on a graph, with vals typed.
func writeForm(t *testing.T, g fga.Graph, vals ...string) Model {
	t.Helper()
	m := newTestModel().(Model)
	m.graph = g
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	m.form.SetValues(vals)
	return m
}

func submit(m Model) (Model, tea.Cmd) {
	nm, cmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	return nm.(Model), cmd
}

func TestContextWithoutAConditionIsRefused(t *testing.T) {
	configtest.Isolate(t)
	g := conditionGraph(t)
	m, _ := submit(writeForm(t, g, "user:anne", "viewer", "document:1", "", `{"current_time":"x"}`))
	if m.tupleMutating || m.formKind != formWriteTuple {
		t.Fatalf("the tuple was sent: mutating=%v kind=%v", m.tupleMutating, m.formKind)
	}
	if got := m.form.FocusedLabel(); got != "Condition" {
		t.Fatalf("focus on %q, want Condition", got)
	}
	if want := "This context needs a condition: pick one, or empty the context"; !strings.Contains(flat(m), want) {
		t.Fatalf("the view lacks %q:\n%s", want, ansi.Strip(m.viewString()))
	}
}

// conditionGraph is a model with a condition, so the form has its two fields.
func conditionGraph(t *testing.T) fga.Graph {
	t.Helper()
	return *dslGraph(t, `type organization
type repo
  relations
    define owner: [organization]
    define reader: [user, user with recent]
condition recent(current_time: timestamp) {
  current_time < timestamp("2030-01-01T00:00:00Z")
}`)
}

// netErr is what a request to a server that is away comes back with: op "dial"
// never left, anything later may have arrived.
func netErr(op string) error {
	return &url.Error{Op: "Post", URL: "http://localhost:8080/x", Err: &net.OpError{Op: op, Err: errors.New("connection broke")}}
}

const maybeArrived = "The write may or may not have arrived"

func TestFormsStayOpenWhenTheConnectionFails(t *testing.T) {
	configtest.Isolate(t)
	for _, op := range []string{"dial", "read"} {
		t.Run(op, func(t *testing.T) {
			sent := op != "dial"
			check := func(m Model, kind formKind, vals ...string) {
				t.Helper()
				if m.formKind != kind {
					t.Fatalf("kind = %v, want %v\n%s", m.formKind, kind, ansi.Strip(m.viewString()))
				}
				for i, v := range vals {
					if got := m.form.Values()[i]; got != v {
						t.Fatalf("value %d = %q, want %q", i, got, v)
					}
				}
				got := flat(m)
				if !strings.Contains(got, "Can't reach") || strings.Contains(got, maybeArrived) != sent {
					t.Fatalf("sent=%v: wrong error:\n%s", sent, ansi.Strip(m.viewString()))
				}
			}

			m := submitTupleForm(t)
			nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: netErr(op)})
			check(nm.(Model), formWriteTuple, "user:anne", "owner", "document:budget")

			m = newTestModel().(Model)
			m.section, m.assertionsWriting = secAssertions, true
			m.assertDraft = []string{"user:anne", "viewer", "document:budget", "true", "false", "", ""}
			nm, _ = m.Update(assertionsWrittenMsg{origin: m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), err: netErr(op)})
			check(nm.(Model), formWriteAssertion, "user:anne", "viewer", "document:budget")

			m = newTestModel().(Model)
			m.section = secStores
			tm, _ := m.enterForm(formCreateStore)
			m = tm.(Model)
			m.form.SetValues([]string{"new-store"})
			m, _ = submit(m)
			nm, _ = m.Update(storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), err: netErr(op)})
			check(nm.(Model), formCreateStore, "new-store")
		})
	}
}

func TestStoreFormStaysOpenOnARefusal(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secStores
	nm, _ := m.enterForm(formCreateStore)
	m = nm.(Model)
	m.form.SetValues([]string{"new-store"})
	m, _ = submit(m)
	nm, _ = m.Update(storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), err: apiErr()})
	m = nm.(Model)
	if m.formKind != formCreateStore || m.form.Values()[0] != "new-store" || !strings.Contains(flat(m), "type 'document' not found") {
		t.Fatalf("kind=%v\n%s", m.formKind, ansi.Strip(m.viewString()))
	}
}

func TestAWriteThatEndsAfterAStoreSwitchIsReported(t *testing.T) {
	configtest.Isolate(t)
	key := openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}
	refused := &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusForbidden}, Code: "forbidden", Message: "not yours"}
	for name, tc := range map[string]struct {
		msg  func(o mutationOrigin) tea.Msg
		want []string
	}{
		"written": {func(o mutationOrigin) tea.Msg { return tupleWrittenMsg{origin: o, key: key} },
			[]string{"Tuple written in store demo", "user:anne owner document:budget"}},
		"deleted": {func(o mutationOrigin) tea.Msg { return tupleWrittenMsg{origin: o, key: key, deleted: true} },
			[]string{"Tuple deleted in store demo"}},
		"refused": {func(o mutationOrigin) tea.Msg { return tupleWrittenMsg{origin: o, key: key, err: refused} },
			[]string{"Could not write tuple user:anne owner document:budget in store demo", "not yours"}},
		"sent": {func(o mutationOrigin) tea.Msg { return tupleWrittenMsg{origin: o, key: key, err: netErr("read")} },
			[]string{"store demo", "may or may not have arrived"}},
		"assertions": {func(o mutationOrigin) tea.Msg { return assertionsWrittenMsg{origin: o} },
			[]string{"Assertions saved in store demo"}},
		"assertions refused": {func(o mutationOrigin) tea.Msg { return assertionsWrittenMsg{origin: o, err: refused} },
			[]string{"Could not save the assertions in store demo", "not yours"}},
		"saved check refused": {func(o mutationOrigin) tea.Msg { return assertionSavedMsg{origin: o, err: refused} },
			[]string{"Could not save the assertions in store demo", "not yours"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.storeName = "demo"
			m.tupleMutationGen, m.assertionWriteGen = 1, 1
			origin := m.mutationOrigin(m.storeID, m.modelID, 1)
			_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
			nm, cmd := m.Update(tc.msg(origin))
			if cmd == nil {
				t.Fatal("nothing was said")
			}
			got := toastText(nm.(Model))
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("the view lacks %q:\n%s", want, ansi.Strip(nm.(Model).viewString()))
				}
			}
		})
	}
}

// After a model switch the store is still open, and its list is read again.
func TestALateWriteToTheOpenStoreReloads(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.tupleMutationGen = 1
	origin := m.mutationOrigin(m.storeID, m.modelID, 1)
	m.clearResourcePending()
	gen := m.tuplesGen
	nm, _ := m.Update(tupleWrittenMsg{origin: origin, key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}})
	got := nm.(Model)
	if got.tuplesGen == gen || !strings.Contains(toastText(got), "Tuple written") {
		t.Fatalf("gen %d\n%s", got.tuplesGen, ansi.Strip(got.viewString()))
	}
}

func TestARefusedUndoOrDeleteReloads(t *testing.T) {
	configtest.Isolate(t)
	key := openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget",
		Condition: &openfga.RelationshipCondition{Name: "recent"}}
	refusal := func(s string) error {
		return &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusBadRequest}, Code: "write_failed_due_to_invalid_input", Message: s}
	}
	for name, tc := range map[string]struct {
		deleted bool
		err     error
		want    string
	}{
		"delete": {true, refusal("cannot delete a tuple which does not exist: user: 'user:anne'"),
			"Could not delete the tuple: user:anne owner document:budget [recent] was already deleted elsewhere"},
		// The tuple that is there may have another condition, or none.
		"undo": {false, refusal("cannot write a tuple which already exists: user: 'user:anne'"),
			"Could not undo: tuple user:anne owner document:budget already exists"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.section = secTuples
			gen := m.tuplesGen
			nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, 0), key: key, deleted: tc.deleted, err: tc.err})
			got := nm.(Model)
			if got.tuplesGen == gen {
				t.Error("the list was not read again")
			}
			if !strings.Contains(toastText(got), tc.want) || strings.Contains(toastText(got), "cannot ") {
				t.Errorf("toasts = %q, want %q", toastText(got), tc.want)
			}
		})
	}
}

func TestUndoSaysTupleRestored(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secTuples
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, 0),
		key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}})
	if got := toastText(nm.(Model)); !strings.Contains(got, "Tuple restored") {
		t.Fatalf("toasts = %q", got)
	}
}

func TestWrongTupleIsCaughtBeforeSending(t *testing.T) {
	configtest.Isolate(t)
	g := dslGraph(t, `type organization
type repo
  relations
    define owner: [organization]
    define can_write: owner
`)
	for name, tc := range map[string]struct {
		vals []string
		at   int
		want string
	}{
		"relation":    {[]string{"organization:acme", "ownr", "repo:ofga"}, 1, "repo has no relation ownr, it has: can_write, owner"},
		"user type":   {[]string{"user:anne", "owner", "repo:ofga"}, 0, "owner on a repo takes: organization. You typed a user."},
		"userset":     {[]string{"organization:acme#member", "owner", "repo:ofga"}, 0, "You typed an organization#member."},
		"object type": {[]string{"user:anne", "owner", "repos:ofga"}, 2, `Type "repos" is not defined in the model`},
		"computed":    {[]string{"user:anne", "can_write", "repo:ofga"}, 1, "can_write on a repo can't be written: the model works it out"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := submit(writeForm(t, *g, tc.vals...))
			if m.tupleMutating || m.formKind != formWriteTuple {
				t.Fatalf("sent: mutating=%v kind=%v", m.tupleMutating, m.formKind)
			}
			if m.form.FocusedLabel() != []string{"User", "Relation", "Object"}[tc.at] || !strings.Contains(dialogText(m), tc.want) {
				t.Fatalf("focus %q, want field %d with %q:\n%s", m.form.FocusedLabel(), tc.at, tc.want, ansi.Strip(m.viewString()))
			}
		})
	}
	t.Run("type without relations", func(t *testing.T) {
		for user, want := range map[string]string{
			"user:anne":        "Nothing can be written on a user: the type has no relations.",
			"repo:ofga":        "Nothing can be written on a user: the type has no relations. The user and object may be swapped.",
			"repo:ofga#member": "Nothing can be written on a user: the type has no relations. The user and object may be swapped.",
		} {
			m, _ := submit(writeForm(t, *g, user, "owner", "user:anne"))
			got := dialogText(m)
			if m.tupleMutating || m.form.FocusedLabel() != "Object" || !strings.Contains(got, want) ||
				strings.Contains(got, "to test") || strings.Contains(got, "swapped") != strings.Contains(want, "swapped") {
				t.Errorf("user %s: focus %q, dialog %q, want %q", user, m.form.FocusedLabel(), got, want)
			}
		}
	})
	t.Run("no model", func(t *testing.T) {
		m := writeForm(t, fga.Graph{}, "user:anne", "owner", "repo:ofga")
		m.modelID, m.modelLoaded = "", true
		m, _ = submit(m)
		if m.tupleMutating || !strings.Contains(flat(m), "has no model") {
			t.Fatalf("mutating=%v\n%s", m.tupleMutating, ansi.Strip(m.viewString()))
		}
	})
}

func TestAddAnother(t *testing.T) {
	configtest.Isolate(t)
	m := submitTupleForm(t)
	m.section = secTuples
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen),
		key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}})
	m = nm.(Model)
	if got := toastText(m); !strings.Contains(got, "Tuple written") || !strings.Contains(got, "Write another") {
		t.Fatalf("toasts = %q", got)
	}
	nm, _ = m.Update(key("A"))
	m = nm.(Model)
	if m.formKind != formWriteTuple || !slices.Equal(m.form.Values()[:3], []string{"", "owner", "document:budget"}) || m.form.FocusedLabel() != "User" {
		t.Fatalf("kind=%v\n%s", m.formKind, ansi.Strip(m.viewString()))
	}
	// Another store's relations are not these.
	m.formKind = formNone
	_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	nm, _ = m.Update(key("A"))
	if got := nm.(Model); got.formKind == formWriteTuple || strings.Contains(toastText(got), "Write another") {
		t.Fatalf("still offered: kind=%v toasts %q", got.formKind, toastText(got))
	}
}

func TestInputErrorsAreInPlainWords(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":}`:                                 "Not valid JSON at character 6: a value is missing",
		`{"a":1`:                                 "Not valid JSON at character 6: it ends too soon",
		`{a:1}`:                                  "Not valid JSON at character 2: a name in quotes is expected",
		`{"a" 1}`:                                "Not valid JSON at character 6: a colon is missing",
		`{"a":1 2}`:                              "Not valid JSON at character 8: a comma or } is missing",
		`{"a":,}`:                                "Not valid JSON at character 6: a value is missing",
		`[1,]`:                                   "Not valid JSON at character 4: a value is missing",
		`{"a":[1,2}`:                             "Not valid JSON at character 10: a comma or ] is missing",
		`{"a":1]`:                                "Not valid JSON at character 7: a comma or } is missing",
		`[1}`:                                    "Not valid JSON at character 3: a comma or ] is missing",
		`{"a":1"b":2}`:                           "Not valid JSON at character 7: a comma or } is missing",
		`{"a": 10m}`:                             "Not valid JSON at character 9: text goes in double quotes",
		`{"a": anne}`:                            "Not valid JSON at character 7: text goes in double quotes",
		`{"a": fred}`:                            "Not valid JSON at character 8: text goes in double quotes",
		`{"a": 'x'}`:                             "Not valid JSON at character 7: text goes in double quotes",
		`{"a": .5}`:                              "Not valid JSON at character 7: a value is expected here",
		`{"a": 12:30}`:                           "Not valid JSON at character 9: text goes in double quotes",
		`{"current_time": 2026-01-01T00:00:00Z}`: "Not valid JSON at character 22: text goes in double quotes",
		`{"é":[1 2]}`:                            "Not valid JSON at character 9: a comma or ] is missing",
		`{} x`:                                   "Not valid JSON at character 4: there is text after the end",
	} {
		if err := vJSON(in); err == nil || err.Error() != want {
			t.Errorf("vJSON(%s) = %v, want %q", in, err, want)
		}
	}
	_, err := parseContextualTuples("user:anne member")
	if want := "Write it as: user relation object, e.g. user:anne member team:eng"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
	// With several, say which one.
	for in, want := range map[string]string{
		"user:anne member team:eng; user:bob member":    "Tuple 2 (user:bob member) is wrong. Write it as: user relation object, e.g. user:anne member team:eng",
		"user:anne member team:eng;bob member team:eng": "Tuple 2 (bob member team:eng) is wrong. ",
	} {
		if _, err := parseContextualTuples(in); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("parseContextualTuples(%q) = %v, want %q", in, err, want)
		}
	}
	if got, want := queryAdvice(errors.New(missingOneMsg)), "The condition temporal_access needs current_time: turn on Context and add it."; got != want {
		t.Errorf("advice = %q, want %q", got, want)
	}
}

// A failed write is told even when the connection, profile or model it was sent
// over has been left.
func TestALateFailureIsNeverSilent(t *testing.T) {
	configtest.Isolate(t)
	key := openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}
	refused := &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusForbidden}, Code: "forbidden", Message: "not yours"}
	reconnect := func(m *Model) { m.connGen++ }
	profile := func(m *Model) { m.connGen++; m.profile = "staging" }
	model := func(m *Model) { m.clearResourcePending(); m.modelID = "model-2" }
	for name, tc := range map[string]struct {
		leave func(m *Model)
		msg   func(o mutationOrigin, err error) tea.Msg
		err   error
		want  []string
		not   string
	}{
		"tuple, reconnected": {reconnect, lateTuple(key), refused,
			[]string{"Could not write tuple user:anne owner document:budget in store demo:", "not yours"}, "profile"},
		"tuple, other profile": {profile, lateTuple(key), refused,
			[]string{"in store demo of profile default:", "not yours"}, ""},
		// The server in use now is not the one that could not be reached.
		"tuple, other profile, away": {profile, lateTuple(key), netErr("read"),
			[]string{"of profile default:", "Can't reach the server.", maybeArrived}, "localhost"},
		"assertions, other profile": {profile, lateAssertions, refused,
			[]string{"Could not save the assertions in store demo of profile default:", "not yours"}, ""},
		"assertions, other model": {model, lateAssertions, refused,
			[]string{"Could not save the assertions in store demo:", "not yours"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.storeName, m.profile = "demo", "default"
			m.tupleMutationGen, m.assertionWriteGen = 1, 1
			origin := m.mutationOrigin(m.storeID, m.modelID, 1)
			tc.leave(&m)
			nm, cmd := m.Update(tc.msg(origin, tc.err))
			got := toastText(nm.(Model))
			if cmd == nil {
				t.Fatal("nothing was said")
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("toasts = %q, want %q", got, want)
				}
			}
			if tc.not != "" && strings.Contains(got, tc.not) {
				t.Errorf("toasts = %q, must not say %q", got, tc.not)
			}
			// A success over a connection that was left stays quiet.
			if _, cmd := m.Update(tc.msg(origin, nil)); cmd != nil {
				t.Error("a late success was reported")
			}
		})
	}
}

func lateTuple(k openfga.TupleKey) func(mutationOrigin, error) tea.Msg {
	return func(o mutationOrigin, err error) tea.Msg { return tupleWrittenMsg{origin: o, key: k, err: err} }
}

func lateAssertions(o mutationOrigin, err error) tea.Msg {
	return assertionsWrittenMsg{origin: o, err: err}
}

func TestALateFailureInTheOpenStoreReloads(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.tupleMutationGen = 1
	origin := m.mutationOrigin(m.storeID, m.modelID, 1)
	m.clearResourcePending()
	gen := m.tuplesGen
	nm, _ := m.Update(tupleWrittenMsg{origin: origin, key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}, err: netErr("read")})
	if got := nm.(Model); got.tuplesGen == gen {
		t.Fatalf("the list was not read again: %q", toastText(got))
	}
}

// A limited tuple must not be followed by an unlimited one unnoticed.
func TestWriteAnotherKeepsTheCondition(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.graph = conditionGraph(t)
	m.section = secTuples
	m.tupleDraft = []string{"user:anne"}
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen),
		key: openfga.TupleKey{User: "user:anne", Relation: "reader", Object: "repo:ofga",
			Condition: &openfga.RelationshipCondition{Name: "recent", Context: map[string]any{"current_time": "2026-01-01T00:00:00Z"}}}})
	nm, _ = nm.(Model).Update(key("A"))
	m = nm.(Model)
	want := []string{"", "reader", "repo:ofga", "recent", `{"current_time":"2026-01-01T00:00:00Z"}`}
	if m.formKind != formWriteTuple || !slices.Equal(m.form.Values(), want) || m.form.FocusedLabel() != "User" {
		t.Fatalf("values %q\n%s", m.form.Values(), ansi.Strip(m.viewString()))
	}
}

// A tuple written to a server that was left says nothing about the store with
// the same ID on the server in use. Over the same server it does.
func TestALateWriteOnlyDropsWhatItsServerAnswered(t *testing.T) {
	for name, tc := range map[string]struct {
		url  func(was string) string
		kept bool
	}{
		"another server":                  {func(string) string { return "http://production" }, true},
		"another profile of the same one": {func(was string) string { return was }, false},
	} {
		t.Run(name, func(t *testing.T) {
			m, origin := writingModel(t)
			_ = m.activateResolved(config.Resolved{Profile: "production", APIURL: tc.url(m.apiURL), StoreID: m.storeID}, m.client, "switched")
			m.queryGen++
			m.queryPendingGen = m.queryGen
			asked := m.queryGen
			m.overviews = map[string]*storeOverview{m.storeID: {}}

			wrote := feed(t, m, tupleWrittenMsg{origin: origin, key: ownerTuple("user:bob")})
			assert.Equal(t, tc.kept, wrote.queryPendingGen == asked, "the question in flight")
			assert.Equal(t, tc.kept, wrote.overviews[m.storeID] != nil, "the overview")

			m.overviews = map[string]*storeOverview{m.storeID: {}}
			applied := feed(t, m, modelAppliedMsg{origin: origin, modelID: "model-2"})
			assert.Equal(t, tc.kept, applied.overviews[m.storeID] != nil, "the overview after a model write")
		})
	}
}

// A check that was asserted the other way already wrote nothing.
func TestALateOppositeSaveSaysNothing(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.assertionWriteGen = 1
	origin := m.mutationOrigin(m.storeID, m.modelID, 1)
	_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	if _, cmd := m.Update(assertionSavedMsg{origin: origin, opposite: true}); cmd != nil {
		nm, _ := m.Update(assertionSavedMsg{origin: origin, opposite: true})
		t.Fatalf("toasts = %q", toastText(nm.(Model)))
	}
}
