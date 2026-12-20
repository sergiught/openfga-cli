package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// TestNoHelpHintWhereQuestionMarkIsTyped covers the states whose handleKey
// types or swallows "?": the footer must not offer "? help" or "? more" there,
// and "?" must not open the help.
func TestNoHelpHintWhereQuestionMarkIsTyped(t *testing.T) {
	tests := []struct {
		name string
		sec  section
		keys []string
		set  func(*Model)
	}{
		{"tuple form", secTuples, []string{"a"}, nil},
		{"error dialog", secTuples, nil, func(m *Model) { m.formErr = "the server said no" }},
		{"dsl editor", secModel, []string{"e"}, nil},
		{"query editing", secQuery, []string{"enter"}, nil},
		{"model picker", secModel, []string{"m"}, nil},
		{"history picker", secQuery, []string{"H"}, func(m *Model) {
			m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, ok: true}}
		}},
		{"new test prompt", secTestResults, nil, func(m *Model) { m.wb.newPromptOpen = true }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.section, m.focus = tc.sec, shell.FocusPanel
			if tc.set != nil {
				tc.set(&m)
			}
			var tm tea.Model = m
			for _, k := range tc.keys {
				tm, _ = tm.Update(key(k))
			}
			m = tm.(Model)
			if !m.questionIsTyped() {
				t.Fatalf("state not reached: %+v", m.formKind)
			}
			row := statusRow(m)
			for _, bad := range []string{"? help", "? more"} {
				if strings.Contains(row, bad) {
					t.Errorf("status row offers %q: %s", bad, row)
				}
			}
			tm, _ = m.Update(key("?"))
			if tm.(Model).helpOpen {
				t.Error("? opened the help")
			}
		})
	}
}
