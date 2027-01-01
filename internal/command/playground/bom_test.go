package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A pasted file may start with a byte order mark, which is no part of the model.
func TestAPastedByteOrderMarkIsDropped(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.editorOpen = secModel, true
	m.editor.SetValue("")
	m = feed(t, m, tea.PasteMsg{Content: "\ufeffmodel\n  schema 1.1\ntype user\n"})
	if got := m.editor.Value(); strings.Contains(got, "\ufeff") {
		t.Fatalf("the mark is in the model: %.20q", got)
	}
}
