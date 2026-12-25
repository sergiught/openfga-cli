package playground

import (
	"slices"

	"reflect"
	"strconv"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func assertionsUI() sectionUI {
	return sectionUI{noun: "assertion", actions: assertionActions, body: func(m Model, _, _ int) string { return m.assertionsBody() }, panel: assertionsPanel, keys: assertionsKeys}
}

func assertionActions() []action {
	return slices.Concat([]action{
		detailTab,
		moveRows("↑↓", "move"),
		{key: "enter", label: "run", name: "Run the assertion", words: "check", help: [2]string{"↵", "run in place"}, on: onSelected, when: hasAssertions, at: inPanel, main: true},
		{key: "w", label: "why", name: "Why: show the assertion's resolution", words: "explain tree", help: [2]string{"w", "why: show the resolution; esc returns"}, on: onSelected, when: hasAssertions, at: inPanel},
		{key: "t", label: "run all", title: "Run all", name: "Run all assertions", words: "check test", help: [2]string{"t", "run all"}, at: inTitle, when: hasAssertions, anywhere: hasStore},
		{key: "a", label: "add", name: "Add assertion", words: "new create", help: [2]string{"a", "add"}, at: inTitle, main: true, when: func(m Model) bool { return hasStore(m) && m.assertionsLoaded }, anywhere: hasStore},
		{key: "e", label: "edit", name: "Edit the assertion", words: "change", help: [2]string{"e", "edit"}, on: onSelected, when: hasAssertions, at: inPanel},
		{key: "d", label: "delete", name: "Delete the assertion", words: "remove", help: [2]string{"d", "delete"}, on: onSelected, when: hasAssertions, at: inPanel, danger: true},
		assertionFilter(),
		{key: "r", label: "reload", name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: func(m Model) bool {
			return hasStore(m) && idle(secAssertions)(m) && (!m.assertionsLoaded || hasAssertions(m))
		}},
	}, compactToggle(hasAssertions))
}

func assertionFilter() action {
	a := filterRows("filter")
	a.when = hasAssertions
	return a
}

func hasAssertions(m Model) bool { return len(m.assertions) > 0 }

func (m Model) assertionsBody() string {
	if m.storeID == "" {
		return m.noStoreBody()
	}
	if m.loading && len(m.assertions) == 0 {
		w, _ := m.contentSize()
		return m.loadingLine("loading…", w)
	}
	if body, ok := m.loadFailed(secAssertions, "assertions"); ok && len(m.assertions) == 0 {
		return body
	}
	if len(m.assertions) == 0 && !m.assertionsLoaded {
		// A reply for a model since left is dropped, so nothing is known.
		return m.emptyState(icons.I().Assert, "Assertions not read", "[r] read them")
	}
	if len(m.assertions) == 0 {
		return m.emptyState(icons.I().Assert, "No assertions yet",
			"An assertion is a check with an expected answer.\n[a] add an assertion")
	}
	list := m.assertionsList.View()
	// The pass/fail tally sits on top of the list, and only once a run has
	// produced one (the list is sized one line shorter to make room — see resize).
	if m.assertHasResults() {
		w, _ := m.contentSize()
		list = m.assertTally(w) + "\n" + list
	}
	return list
}

func assertionsPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.assertionPreview()
	return textPanel(title, card, w)
}

// assertTally is the Tests pass meter over the assertions that ran, followed by
// how many did not, on one row of at most w columns.
func (m Model) assertTally(w int) string {
	pass, ran := 0, 0
	for _, r := range m.assertResults {
		if !r.ran {
			continue
		}
		ran++
		if r.pass {
			pass++
		}
	}
	var rest string
	if n := len(m.assertions) - ran; n > 0 {
		rest = style.Faint.Render(" · " + itoa(n) + " not run")
	}
	return ansi.Truncate(passMeter(pass, ran, ran, w-lipgloss.Width(rest))+rest, max(w, 0), "…")
}

func assertionsKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
	case "a":
		if m.storeID == "" {
			m.status = "select a store first"
			return handled(m, nil)
		}
		if !m.assertionsLoaded {
			// A write replaces the whole set, including what was never read.
			m.status = "the assertions could not be read; r tries again"
			if m.loading {
				m.status = "the assertions are still loading"
			}
			return handled(m, nil)
		}
		m.assertEditing = nil
		return handled(m.enterForm(formWriteAssertion))
	case "e":
		if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
			a := m.assertions[it.Index]
			m.assertEditing = &a
			nm, cmd := m.enterForm(formWriteAssertion)
			mm := nm.(Model)
			if mm.form == nil { // a write is in flight; enterForm set the status
				return handled(mm, cmd)
			}
			hasContext := len(a.Context) > 0 || len(a.ContextualTuples) > 0
			mm.form.SetValues([]string{a.TupleKey.User, a.TupleKey.Relation, a.TupleKey.Object, strconv.FormatBool(a.Expectation), strconv.FormatBool(hasContext), formatContextJSON(a.Context), formatContextualTuples(a.ContextualTuples)})
			syncAssertionContext(mm.form)
			return handled(mm, cmd)
		}
		return handled(m, nil)
	case "d":
		if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
			a := m.assertions[it.Index]
			exp := "expect allowed"
			if !a.Expectation {
				exp = "expect denied"
			}
			label := a.TupleKey.User + " " + a.TupleKey.Relation + " " + a.TupleKey.Object
			m.confirm = &confirmAction{
				action:  "Delete assertion",
				subject: label,
				styled:  tupleParts(a.TupleKey.User, a.TupleKey.Relation, a.TupleKey.Object),
				detail:  exp,
				run: func(m *Model) tea.Cmd {
					if m.assertionsWriting {
						m.status = "assertion write already in progress"
						return nil
					}
					idx := -1
					for i := range m.assertions {
						if reflect.DeepEqual(m.assertions[i], a) {
							idx = i
							break
						}
					}
					if idx < 0 {
						m.status = "assertion changed; nothing deleted"
						return m.toasts.Push(toast.Error, m.status)
					}
					list := append([]openfga.Assertion{}, m.assertions...)
					list = append(list[:idx], list[idx+1:]...)
					m.beginLoad()
					m.assertionsWriting = true
					m.assertionWriteGen++
					m.assertOrderNext = list
					m.assertDraft = nil
					m.mutationStatus = "deleting assertion…"
					m.status = m.mutationStatus
					return writeAssertionsCmd(m.ctx, m.client,
						m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), list)
				},
			}
		}
		return handled(m, nil)
	case "enter":
		// Run in place: the row and detail show the verdict; Tuple Queries
		// and its result are untouched.
		if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
			m.beginLoad()
			m.assertGen++
			m.assertExplain = false
			m.status = "running assertion…"
			return handled(m, runOneAssertionCmd(m.reqCtx, m.client, m.storeID, m.assertModelID, it.Index, m.assertions[it.Index], m.assertGen))
		}
		return handled(m, nil)
	case "w":
		// Why: run the assertion and open its resolution tree in Tuple
		// Queries; closing the tree returns here, on the same row.
		if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
			a := m.assertions[it.Index]
			u, rel, obj := a.TupleKey.User, a.TupleKey.Relation, a.TupleKey.Object
			// Seed only the query coordinates for the resolution header and
			// leave hasResult false until the real Check lands (assertOneMsg).
			m.section = secQuery
			// Seed the check mode: park whatever mode the user left on so
			// its result and fields are kept, not overwritten.
			if m.qmode != 0 {
				m.setQueryMode(0)
			}
			m.resFromAssert = true
			m.assertExplain = true
			qc := queryCtx{context: a.Context, contextual: a.ContextualTuples}
			m.result = queryResultMsg{modelID: m.assertModelID, badge: true, vals: [3]string{u, rel, obj}, mode: "check", qctx: qc}
			m.hasResult = false
			m.answersDropped = false // the note is about another question
			// Two concurrent commands (the check and its tree) each need
			// their own begin so the spinner outlasts whichever lands first.
			m.beginLoad()
			m.beginLoad()
			m.assertGen++
			// A query still in flight is superseded: its result must not close
			// this tree or overwrite the result seeded above.
			m.queryGen++
			m.cancelPath()
			m.queryPendingGen = 0
			m.status = "resolving assertion…"
			why := m.startWhy(m.assertModelID, u, rel, obj, qc)
			return handled(m, tea.Batch(
				runOneAssertionCmd(m.reqCtx, m.client, m.storeID, m.assertModelID, it.Index, a, m.assertGen),
				why,
			))
		}
		return handled(m, nil)
	case "t":
		if len(m.assertions) == 0 {
			m.status = "no assertions to run"
			return handled(m, nil)
		}
		m.beginLoad()
		m.assertGen++
		m.status = "running assertions…"
		return handled(m, runAssertionsCmd(m.reqCtx, m.client, m.storeID, m.assertModelID, m.assertions, m.assertGen))
	case "r":
		if m.sectionLoading(secAssertions) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.beginLoad()
			m.assertLoadGen++
			cmd := m.loadAssertions(m.modelID)
			return handled(m, cmd)
		}
	}
	return m, nil, false
}
