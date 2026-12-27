package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/fga"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

func pasteForm(t *testing.T, g fga.Graph) Model {
	t.Helper()
	m := playground(t, 110, 32)
	m.graph, m.section = g, secTuples
	nm, _ := m.enterForm(formWriteTuple)
	return nm.(Model)
}

func checkFields(t *testing.T) Model {
	t.Helper()
	m := playground(t, 110, 32)
	m.section, m.focus = secQuery, shell.FocusPanel
	return m
}

func TestAPastedTupleFillsTheWriteForm(t *testing.T) {
	for name, pasted := range map[string]string{
		"spaces":       "user:anne viewer doc:1",
		"tabs":         "user:anne\tviewer\tdoc:1\n",
		"wide and end": "  user:anne   viewer  doc:1 \r\n",
	} {
		t.Run(name, func(t *testing.T) {
			m := feed(t, pasteForm(t, sampleGraph()), tea.PasteMsg{Content: pasted})
			assert.Equal(t, []string{"user:anne", "viewer", "doc:1"}, m.form.Values())
			assert.Equal(t, "Object", m.form.FocusedLabel())
			assert.True(t, m.form.Dirty(), "a press beside the dialog must not drop it")
		})
	}
}

func TestAPastedTupleGoesOnToAnEmptyField(t *testing.T) {
	m := feed(t, pasteForm(t, conditionGraph(t)), tea.PasteMsg{Content: "user:anne viewer doc:1"})
	assert.Equal(t, "Condition", m.form.FocusedLabel())
}

func TestAPastedTupleReplacesATakenType(t *testing.T) {
	m := pasteForm(t, sampleGraph())
	m = feed(t, m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	m = press(t, m, "right")
	assert.Equal(t, "user:", m.form.Values()[0])
	m = feed(t, m, tea.PasteMsg{Content: "user:anne viewer doc:1"})
	assert.Equal(t, []string{"user:anne", "viewer", "doc:1"}, m.form.Values())
}

func TestOtherTextPastesIntoUser(t *testing.T) {
	for _, pasted := range []string{"user:anne viewer", "user:anne viewer doc:1 extra", "anne viewer doc:1"} {
		m := feed(t, pasteForm(t, sampleGraph()), tea.PasteMsg{Content: pasted})
		assert.Equal(t, []string{pasted, "", ""}, m.form.Values())
		assert.Equal(t, "User", m.form.FocusedLabel())
	}
}

func TestATupleIsNotSplitBehindTypedTextOrInAnotherField(t *testing.T) {
	m := press(t, pasteForm(t, sampleGraph()), "u")
	m = feed(t, m, tea.PasteMsg{Content: "ser:anne viewer doc:1"})
	assert.Equal(t, []string{"user:anne viewer doc:1", "", ""}, m.form.Values())

	m = press(t, pasteForm(t, sampleGraph()), "tab")
	m = feed(t, m, tea.PasteMsg{Content: "user:anne viewer doc:1"})
	assert.Equal(t, []string{"", "user:anne viewer doc:1", ""}, m.form.Values())
}

func TestAPastedTupleFillsTheCheckFields(t *testing.T) {
	for name, editing := range map[string]bool{"typing": true, "not typing yet": false} {
		t.Run(name, func(t *testing.T) {
			m := checkFields(t)
			if editing {
				m.enterQueryEdit()
			}
			m = feed(t, m, tea.PasteMsg{Content: "user:anne viewer doc:1\n"})
			assert.Equal(t, []string{"user:anne", "viewer", "doc:1", "false"}, m.qform.Values())
			assert.Equal(t, "Object", m.qform.FocusedLabel())
		})
	}
}

func TestAPastedTupleTakesTheRequiredMessagesWithIt(t *testing.T) {
	for name, g := range map[string]fga.Graph{"to Object": sampleGraph(), "past Object": conditionGraph(t)} {
		t.Run(name, func(t *testing.T) {
			m := press(t, pasteForm(t, g), "ctrl+s")
			assert.Contains(t, ansi.Strip(m.View().Content), "Relation requir")
			m = feed(t, m, tea.PasteMsg{Content: "user:anne viewer doc:1"})
			assert.NotContains(t, ansi.Strip(m.View().Content), "requir")
		})
	}
}
