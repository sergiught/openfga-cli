package playground

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// copyText is what y copies in the current section and how the toast names it.
// text is "" when there is nothing.
func (m Model) copyText() (text, what string) {
	switch m.section {
	case secStores:
		if it, ok := m.storesList.Selected(); ok && it.Index < len(m.stores) {
			id := m.stores[it.Index].ID
			return id, "the store ID"
		}
	case secModel:
		id := m.modelID
		if m.modelPicking {
			id = ""
			if it, ok := m.modelsList.Selected(); ok && it.Index < len(m.models) {
				id = m.models[it.Index].ID
			}
		}
		if id != "" {
			return id, "the model ID"
		}
	case secTuples:
		if it, ok := m.tuplesList.Selected(); ok && it.Index < len(m.tuples) {
			k := m.tuples[it.Index].Key
			return k.User + " " + k.Relation + " " + k.Object, "the tuple"
		}
	case secChanges:
		if k, ok := m.selectedChange(); ok {
			return k.User + " " + k.Relation + " " + k.Object, "the tuple"
		}
	case secAPILogs:
		if e, ok := m.selectedAPILogEntry(); ok {
			if cmd, err := apilog.Curl(e); err == nil {
				what := "the request as curl"
				if names := apilog.Masked(e); len(names) > 0 {
					value := "value"
					if len(names) > 1 {
						value = "values"
					}
					what += ": put your own " + value + " for " + strings.Join(names, ", ") + " where it reads ******."
				}
				return cmd, what
			}
		}
	case secQuery:
		if !m.answerShown() {
			break
		}
		r := m.result
		if r.badge {
			user, relation, object := queryParts(r.mode, r.vals)
			return user + " " + relation + " " + object, "the question"
		}
		if m.walking() {
			name := r.lines[r.pick-1]
			return name, safeText(name)
		}
		if n := len(r.lines); n > 0 {
			noun := strings.TrimSuffix(strings.TrimPrefix(r.mode, "list-"), "s")
			what = plural(n, noun)
			if n >= 1000 {
				what = fmt.Sprintf("%d,%03d %ss", n/1000, n%1000, noun)
			}
			if n == 1 && strings.HasSuffix(r.lines[0], ":*") {
				what = r.lines[0] // public access, not one user
			}
			return strings.Join(r.lines, "\n"), what
		}
	}
	return "", ""
}

// copySelected sends what y copies to the terminal's clipboard. The terminal
// does not say whether it took it.
func (m Model) copySelected() (tea.Model, tea.Cmd) {
	text, what := m.copyText()
	if text == "" {
		m.status = "nothing to copy yet"
		if e, ok := m.selectedAPILogEntry(); ok && m.section == secAPILogs {
			if _, err := apilog.Curl(e); err != nil {
				m.status = "Can't copy: " + err.Error()
			}
		}
		return m, m.toasts.Push(toast.Info, m.status)
	}
	m.status = "copied " + safeText(what)
	return m, tea.Batch(tea.SetClipboard(text), m.toasts.Push(toast.Success, m.status))
}

// queryCopies is whether y, pressed now, reaches Tuple Queries' answer: no
// field, sidebar, tree, picker or dialog has the keyboard.
func (m Model) queryCopies() bool {
	return m.focus == shell.FocusPanel && !m.modeOwnsKeyboard() && !m.overlayOpen() && m.formKind == formNone
}
