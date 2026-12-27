package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// SetSample attaches event to r as its sample and, when the event names its
// type, auto-fills the trigger from it.
func SetSample(r *mapping.Rule, label string, event map[string]any) {
	r.Sample = &mapping.Sample{Label: label, Event: event}
	if typ, ok := event["type"].(string); ok && typ != "" {
		applyEventType(r, typ)
	}
}

// applyEventType records the picked event on the rule, auto-filling name and
// when.
//
// Auto-fill must never destroy the user's work, so each field is only replaced
// when it is empty or still holds exactly what the previous pick wrote. That is
// what AutoName and AutoWhen record — without them a second pick could not tell
// "unchanged since I filled it" from "deliberately typed".
func applyEventType(r *mapping.Rule, typ string) {
	when := fmt.Sprintf("input.type == %q", typ)
	if r.Name == "" || r.Name == r.AutoName {
		r.Name = typ
	}
	if r.When == "" || r.When == r.AutoWhen {
		r.When = when
	}
	r.AutoName, r.AutoWhen = typ, when
}

// buildTriggerForm builds the name-and-when form.
func buildTriggerForm() *field.Form {
	return field.NewForm(
		field.New("Rule name", "organization.member.added"),
		field.NewArea("When (expression)", `input.type == "organization.member.added"`),
	)
}

// triggerForm edits a rule's name and when, and attaches its sample event.
type triggerForm struct {
	s         *Session
	at        Focus
	form      *field.Form
	pathField int

	// What is wrong with When, and what it was worked out from. A new sample
	// is always a new pointer, while its label may be the old one.
	wrong, wrongWhen string
	wrongSample      *mapping.Sample
}

func newTriggerForm(s *Session, at Focus) *triggerForm {
	c := &triggerForm{s: s, at: at, form: buildTriggerForm()}
	c.form.SetName("f")
	// Reset before SetValues, never after: Reset clears the values along with
	// the errors and the focus.
	c.form.Reset()
	if r := s.rule(at.Rule); r != nil {
		c.form.SetValues([]string{r.Name, r.When})
		// An existing rule is opened to change what it matches, and typing into
		// the name would rename it. A new one is named first.
		if !r.New {
			c.form.FocusIndex(1)
		}
	}
	return c
}

// whenFault is the sentence for what is wrong with the rule's When, "" when
// nothing is. The rule's sample is run too: an unknown name only fails then.
func (c *triggerForm) whenFault() string {
	r := c.s.rule(c.at.Rule)
	if r == nil {
		return ""
	}
	if r.When == c.wrongWhen && r.Sample == c.wrongSample {
		return c.wrong
	}
	c.wrong, c.wrongWhen, c.wrongSample = "", r.When, r.Sample
	var event map[string]any
	if r.Sample != nil {
		event = r.Sample.Event
	}
	// Alone, with a tuple that cannot fail, so the only expression is When.
	alone := &mapping.Document{Rules: []mapping.Rule{{Name: "r", When: r.When,
		Tuples: []mapping.Tuple{{User: "user:a", Relation: "r", Object: "o:b"}}}}}
	for _, d := range mapping.Evaluate(c.s.Ctx, alone, event).Diagnostics {
		if say, _, _, ok := expressionFault(d.Message); ok {
			c.wrong = say
			break
		}
	}
	return c.wrong
}

func (c *triggerForm) Update(msg tea.Msg) (component, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return c, c.key(msg)
	case tea.PasteMsg:
		cmd := c.form.Update(msg)
		c.commit()
		return c, cmd
	case closedMsg:
		switch p := msg.result.(type) {
		case pathPick:
			insertPath(c.form, c.pathField, false, p.Expr)
			c.commit()
		case Picked:
			if r := c.s.rule(c.at.Rule); r != nil {
				SetSample(r, p.Label, p.Event)
				// The auto-fill may have rewritten both fields. SetValues
				// without Reset, so the focus stays where the user left it.
				c.form.SetValues([]string{r.Name, r.When})
				c.s.post(docChangedMsg{})
			}
		}
		return c, nil
	}
	return c, c.form.Update(msg)
}

func (c *triggerForm) key(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		c.commit()
		c.s.post(doneMsg{})
		return nil
	case "ctrl+e":
		// Choosing an event is the one action on this screen that is not
		// typing, so it gets its own key rather than a field.
		c.commit()
		c.s.post(openMsg{c: newEventPick(c.s, c.at, false)})
		return nil
	case "ctrl+p":
		if openPathPicker(c.s, c.at) {
			c.pathField = c.form.FocusedIndex()
		}
		return nil
	}
	cmd := c.form.Update(k)
	return tea.Batch(cmd, c.formChanged())
}

func (c *triggerForm) formChanged() tea.Cmd {
	c.commit()
	// A form submits on enter at its last field, and a submitted form stops
	// accepting keys, so a submit is the exit esc already performs.
	if c.form.Completed() {
		c.s.post(doneMsg{})
	}
	return nil
}

// commit writes the form back into the rule, untrimmed as it always was.
func (c *triggerForm) commit() {
	r := c.s.rule(c.at.Rule)
	if r == nil {
		return
	}
	v := c.form.Values()
	v[1] = c.form.Source(1) // as written until edited: the area shows it sanitized
	if r.Name == v[0] && r.When == v[1] {
		return
	}
	r.Name, r.When = v[0], v[1]
	c.s.post(docChangedMsg{})
}

func (c *triggerForm) shownForm() *field.Form { return c.form }

func (c *triggerForm) View(width, height int) string {
	c.form.SetWidth(width)
	var under string
	if say := c.whenFault(); say != "" {
		// When is the last field, so this is right under it.
		under = lipgloss.NewStyle().Foreground(style.Red).Render(
			wrapText("  "+Glyph(icons.I().Cross, say), width))
		height -= lipgloss.Height(under)
		under = "\n" + under
	}
	c.form.SetHeight(height)
	return c.form.View() + under
}

func (c *triggerForm) Keys() []string {
	return newLineKeys(c.form, []string{"tab next", "ctrl+e pick event", "ctrl+p insert path", "esc done"})
}

func (c *triggerForm) heading() (string, string) {
	return "Trigger", "Name the rule, and say which events it matches"
}

func (c *triggerForm) typing() bool { return true }

func (c *triggerForm) focus() Focus { return c.at }
