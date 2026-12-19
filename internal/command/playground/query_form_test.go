package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// hasCursor reports whether the rendered form draws a reverse-video caret cell.
func hasCursor(view string) bool { return strings.Contains(view, "\x1b[7") }

func queryModel(t *testing.T) tea.Model {
	t.Helper()
	configtest.Isolate(t)
	m, _ := newTestModel().Update(key("6"))
	return m
}

func githubGraph() fga.Graph {
	return fga.ParseModel(&openfga.AuthorizationModel{
		ID:            "gh",
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{
				Type:      "repo",
				Relations: map[string]openfga.Userset{"reader": openfga.This()},
				Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
					"reader": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
				}},
			},
		},
	})
}

func TestQueryFormNoCursorWhenNotEditing(t *testing.T) {
	tm := queryModel(t)
	m := tm.(Model)
	if m.section != secQuery || m.editing {
		t.Fatalf("setup: section=%v editing=%v", m.section, m.editing)
	}
	if hasCursor(m.qform.View()) {
		t.Fatalf("a form that is not being edited must draw no cursor: %q", m.qform.View())
	}
	tm, _ = tm.Update(key("i"))
	m = tm.(Model)
	if !m.editing || !hasCursor(m.qform.View()) {
		t.Fatalf("editing must show the cursor (editing=%v): %q", m.editing, m.qform.View())
	}
	tm, _ = tm.Update(key("esc"))
	m = tm.(Model)
	if m.editing || hasCursor(m.qform.View()) {
		t.Fatalf("esc must hide the cursor again (editing=%v)", m.editing)
	}
}

func TestModelLoadRebuildsQueryPlaceholders(t *testing.T) {
	tm := queryModel(t)
	tm, _ = tm.Update(key("i"))
	for _, r := range "user:x" {
		tm, _ = tm.Update(key(string(r)))
	}
	tm, _ = tm.Update(modelLoadedMsg{modelID: "gh", graph: githubGraph()})
	m := tm.(Model)
	view := m.qform.View()
	if !strings.Contains(view, "repo:") || strings.Contains(view, "document:roadmap") {
		t.Fatalf("placeholders must come from the loaded model: %q", view)
	}
	if got := m.qform.Values()[0]; got != "user:x" {
		t.Fatalf("typed value lost across the rebuild: %q", got)
	}
	if !m.editing || m.qform.FocusedIndex() != 0 || !hasCursor(view) {
		t.Fatalf("editing focus lost: editing=%v focus=%d", m.editing, m.qform.FocusedIndex())
	}
}

func TestQueryTabMovesFields(t *testing.T) {
	tm := queryModel(t)
	tm, _ = tm.Update(key("i"))
	for _, r := range "user:anne" {
		tm, _ = tm.Update(key(string(r)))
	}
	tm, _ = tm.Update(key("tab"))
	m := tm.(Model)
	if m.qmode != 0 || m.qform.FocusedIndex() != 1 || m.qform.Values()[0] != "user:anne" {
		t.Fatalf("tab: qmode=%d focus=%d vals=%q", m.qmode, m.qform.FocusedIndex(), m.qform.Values())
	}
	tm, _ = tm.Update(key("shift+tab"))
	m = tm.(Model)
	if m.qmode != 0 || m.qform.FocusedIndex() != 0 {
		t.Fatalf("shift+tab: qmode=%d focus=%d", m.qmode, m.qform.FocusedIndex())
	}
}

func TestQueryBracketsTypeWhileEditing(t *testing.T) {
	tm := queryModel(t)
	tm, _ = tm.Update(key("i"))
	tm, _ = tm.Update(key("["))
	tm, _ = tm.Update(key("]"))
	m := tm.(Model)
	if m.qmode != 0 || m.qform.Values()[0] != "[]" {
		t.Fatalf("brackets must type while editing: qmode=%d vals=%q", m.qmode, m.qform.Values())
	}
}

func TestQueryBracketsCycleModeKeepingValues(t *testing.T) {
	tm := queryModel(t)
	tm, _ = tm.Update(key("i"))
	for _, r := range "user:anne" {
		tm, _ = tm.Update(key(string(r)))
	}
	tm, _ = tm.Update(key("esc"))
	tm, _ = tm.Update(key("]"))
	m := tm.(Model)
	if queryModes[m.qmode] != "list-objects" {
		t.Fatalf("] mode = %q", queryModes[m.qmode])
	}
	// list-objects fields: Type, Relation, User
	if got := m.qform.Values()[2]; got != "user:anne" {
		t.Fatalf("User value must follow its label: %q", m.qform.Values())
	}
	if m.qform.Values()[0] != "" || hasCursor(m.qform.View()) {
		t.Fatalf("unmatched fields start empty and no cursor: %q", m.qform.Values())
	}
	tm, _ = tm.Update(key("["))
	m = tm.(Model)
	if queryModes[m.qmode] != "check" || m.qform.Values()[0] != "user:anne" {
		t.Fatalf("[ must return to check keeping the user: mode=%q vals=%q", queryModes[m.qmode], m.qform.Values())
	}
}

func TestQueryTabNotEditingStartsEdit(t *testing.T) {
	tm := queryModel(t)
	tm, _ = tm.Update(key("tab"))
	m := tm.(Model)
	if !m.editing || m.qmode != 0 {
		t.Fatalf("tab: editing=%v qmode=%d", m.editing, m.qmode)
	}
}

func TestQueryModeChipClickKeepsValues(t *testing.T) {
	tm := queryModel(t)
	tm, _ = tm.Update(key("i"))
	for _, r := range "user:anne" {
		tm, _ = tm.Update(key(string(r)))
	}
	tm, _ = tm.Update(key("esc"))
	m := tm.(Model)
	bx, by := m.sh.MainBodyOrigin()
	x := bx + len(queryModes[0]) + 2 + 1 // second chip
	tm, _ = tm.Update(tea.MouseClickMsg{X: x, Y: by, Button: tea.MouseLeft})
	m = tm.(Model)
	if queryModes[m.qmode] != "list-objects" || m.qform.Values()[2] != "user:anne" {
		t.Fatalf("chip click: mode=%q vals=%q", queryModes[m.qmode], m.qform.Values())
	}
}

func TestQueryModeChangeKeepsContextFields(t *testing.T) {
	tm := queryModel(t)
	m := tm.(Model)
	m.qShowContext = true
	m.rebuildQueryForm()
	vals := m.qform.Values() // check: 3 inputs, toggle, context, contextual
	vals[3], vals[4], vals[5] = "true", `{"a":1}`, "user:a member team:b"
	m.qform.SetValues(vals)
	m.cycleQueryMode(3) // list-relations: 2 inputs, so the context tail shifts
	got := m.qform.Values()
	if queryModes[m.qmode] != "list-relations" || len(got) != 5 || got[2] != "true" || got[3] != `{"a":1}` || got[4] != "user:a member team:b" {
		t.Fatalf("context fields lost: mode=%q vals=%q", queryModes[m.qmode], got)
	}
}
