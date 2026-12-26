package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// varList lists a rule's variables.
type varList struct {
	s    *Session
	at   Focus
	list *uilist.List

	added bool // the form over the list holds a new variable
}

func newVarList(s *Session, at Focus) *varList {
	c := &varList{s: s, at: at, list: uilist.New()}
	c.list.HideTitleBar()
	c.list.SetName("vars")
	c.sync()
	return c
}

func (c *varList) sync() {
	r := c.s.rule(c.at.Rule)
	if r == nil {
		c.list.SetItems(nil)
		return
	}
	items := make([]uilist.Item, 0, len(r.Variables))
	for i, v := range r.Variables {
		name, expr := style.SanitizeTerminal(v.Name), style.SanitizeTerminal(v.Expr)
		items = append(items, uilist.Item{
			Cells:     []string{name, expr},
			TitleText: name,
			DescText:  expr,
			Filter:    name + " " + expr,
			ID:        fmt.Sprintf("var-%d", i),
			Index:     i,
		})
	}
	fillTable(c.list, []uilist.Column{{Title: "Name"}, {Title: "Expression", Weight: 1, Tint: style.Muted}}, items, 40)
}

func (c *varList) Update(msg tea.Msg) (component, tea.Cmd) {
	switch msg := msg.(type) {
	case closedMsg:
		if r := c.s.rule(c.at.Rule); c.added && r != nil {
			dropUntouched(c.s, &r.Variables, mapping.Variable{})
		}
		c.added, c.s.fresh = false, nil
		c.sync()
		return c, nil
	case tea.KeyPressMsg:
		return c, c.key(msg)
	}
	return c, c.list.Update(msg)
}

func (c *varList) key(k tea.KeyPressMsg) tea.Cmd {
	if c.list.SettingFilter() {
		cmd := c.list.Update(k)
		c.list.ResyncFilter() // A2
		return cmd
	}
	r := c.s.rule(c.at.Rule)
	switch k.String() {
	case "a":
		if r != nil {
			r.Variables = append(r.Variables, mapping.Variable{})
			c.sync()
			c.s.post(docChangedMsg{})
			c.added = true
			startFresh(c.s, Focus{Rule: c.at.Rule}, "variables", "Type a name, then an expression that reads the event.", varsOf(c.s, c.at.Rule), len(r.Variables)-1)
			c.open(len(r.Variables) - 1)
		}
		return nil
	case "enter":
		if it, ok := c.list.Selected(); ok {
			c.open(it.Index)
		}
		return nil
	case "d":
		if it, ok := c.list.Selected(); ok && r != nil && it.Index < len(r.Variables) {
			c.s.post(openMsg{c: &confirmDelete{
				s: c.s, kind: "variable", at: c.at, index: it.Index,
				subject: r.Variables[it.Index].Name,
				drop:    func() func() { return dropAt(&r.Variables, it.Index) },
			}})
		}
		return nil
	case "esc":
		if clearAppliedFilter(c.list) {
			return nil
		}
		c.s.post(doneMsg{})
		return nil
	}
	return c.list.Update(k)
}

func (c *varList) open(i int) {
	if f := newVarForm(c.s, c.at, i); f != nil {
		c.s.post(openMsg{c: f})
	}
}

func (c *varList) shownList() *uilist.List { return c.list }

func (c *varList) View(width, height int) string {
	sizeTable(c.list, width, height)
	return listOrEmpty(c.list, width, height, c.s.ReadOnly, "No variables yet.",
		"A variable names an expression so that tuples can reuse it.", "a", "add one")
}

func (c *varList) Keys() []string {
	if len(c.list.Model.Items()) == 0 {
		return []string{"a add", "esc back", "? help"}
	}
	return listKeys(c.list, []string{"↵ edit", "a add", "d delete", "esc back", "? help"})
}

func (c *varList) heading() (string, string) {
	return "Variables", "name an expression once, then reuse it in tuples"
}

func (c *varList) help() (string, string) {
	return "Variables", "Name an expression once, then reuse it as variables.<name> in tuples, " +
		"their whens, the iterator source and later variables. Order matters: a variable sees " +
		"only the ones declared before it. The rule's own when runs first, so it cannot use them.\n\n" +
		"  org: input.data.object.organization.id\n" +
		"  plan: lower(input.data.object.app_metadata?.plan ?? \"free\")"
}

func (c *varList) count() string { return rowCount(c.list) }

func (c *varList) focus() Focus    { return c.at }
func (c *varList) filtering() bool { return c.list.SettingFilter() }

func (c *varList) filterView(w int) string { return c.list.FilterView(w) }

func (c *varList) filterApplied() bool { return c.list.FilterApplied() }

// buildVarForm builds the two-field variable form.
func buildVarForm() *field.Form {
	return field.NewForm(
		field.New("Name", "org").WithValidate(vIdent),
		field.NewArea("Expression", "input.data.object.organization.id"),
	)
}

// varForm edits variable idx of the rule at at, committing on every change.
type varForm struct {
	s         *Session
	at        Focus
	idx       int
	form      *field.Form
	pathField int
}

func newVarForm(s *Session, at Focus, i int) *varForm {
	r := s.rule(at.Rule)
	if r == nil || i < 0 || i >= len(r.Variables) {
		return nil
	}
	c := &varForm{s: s, at: at, idx: i, form: buildVarForm()}
	c.form.SetName("f")
	c.form.Reset() // clears values, so it must come first
	c.form.SetValues([]string{r.Variables[i].Name, r.Variables[i].Expr})
	return c
}

func (c *varForm) Update(msg tea.Msg) (component, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return c, c.key(msg)
	case tea.PasteMsg:
		cmd := c.form.Update(msg)
		c.commit()
		return c, cmd
	case closedMsg:
		if p, ok := msg.result.(pathPick); ok {
			// A variable's value is an expression, so the path goes in bare.
			insertPath(c.form, c.pathField, false, p.Expr)
			c.commit()
		}
		return c, nil
	}
	return c, c.form.Update(msg)
}

func (c *varForm) key(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		c.commit()
		c.s.post(doneMsg{})
		return nil
	case "ctrl+p":
		p, why := newPathPicker(c.s, c.at)
		if p == nil {
			c.s.post(toastMsg{text: why, err: true})
			return nil
		}
		c.pathField = c.form.FocusedIndex()
		c.s.post(openMsg{c: p})
		return nil
	}
	cmd := c.form.Update(k)
	return tea.Batch(cmd, c.formChanged())
}

func (c *varForm) formChanged() tea.Cmd {
	c.commit()
	if c.form.Completed() {
		c.s.post(doneMsg{})
	}
	return nil
}

func (c *varForm) commit() {
	r := c.s.rule(c.at.Rule)
	if r == nil || c.idx >= len(r.Variables) {
		return
	}
	v := c.form.Values()
	v[1] = c.form.Source(1) // as written until edited: the area shows it sanitized
	next := mapping.Variable{Name: strings.TrimSpace(v[0]), Expr: strings.TrimSpace(v[1])}
	// Compare trimmed: a block scalar ends in a newline the form trims, and
	// leaving the form must not rewrite what nobody edited.
	if cur := r.Variables[c.idx]; strings.TrimSpace(cur.Name) == next.Name && strings.TrimSpace(cur.Expr) == next.Expr {
		return
	}
	r.Variables[c.idx] = next
	c.s.post(docChangedMsg{})
}

func (c *varForm) shownForm() *field.Form { return c.form }

func (c *varForm) View(width, height int) string {
	c.form.SetWidth(width)
	c.form.SetHeight(height)
	return c.form.View()
}

func (c *varForm) Keys() []string {
	return newLineKeys(c.form, []string{"tab next", "ctrl+p insert path", "esc done"})
}

func (c *varForm) heading() (string, string) {
	return "Variable", "A name, and the expression it stands for"
}

func (c *varForm) typing() bool { return true }

func (c *varForm) focus() Focus { return c.at }
