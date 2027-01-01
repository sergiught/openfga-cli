package playground

import (
	"context"
	"slices"

	"image/color"
	"reflect"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func assertionsUI() sectionUI {
	return sectionUI{noun: "assertion", actions: assertionActions, body: func(m Model, _, _ int) string { return m.assertionsBody() }, panel: assertionsPanel, keys: assertionsKeys}
}

func assertionActions() []action {
	return slices.Concat([]action{
		detailTab,
		listRows("↑↓", "move"),
		{key: "enter", label: "run", name: "Run the assertion", words: "check", help: [2]string{"↵", "run in place"}, on: onSelected, when: hasAssertions, at: inPanel, main: true},
		{key: "w", label: "why", name: "Why the assertion was answered this way", words: "explain tree", help: [2]string{"w", "why it was answered this way; esc returns"}, on: onSelected, when: hasAssertions, at: inPanel},
		{key: "t", label: "run all", title: "Run all", name: "Run all assertions", words: "check test", help: [2]string{"t", "run all"}, at: inTitle, when: hasAssertions, anywhere: func(m Model) bool {
			return hasStore(m) && (hasAssertions(m) || !m.assertionsLoaded)
		}},
		{key: "a", label: "add", name: "Add assertion", words: "new create", help: [2]string{"a", "add"}, at: inTitle, main: true, when: func(m Model) bool { return hasStore(m) && m.assertionsLoaded }, anywhere: hasStore},
		{key: "e", label: "edit", name: "Edit the assertion", words: "change", help: [2]string{"e", "edit"}, on: onSelected, when: hasAssertions, at: inPanel},
		{key: "d", label: "delete", name: "Delete the assertion", words: "remove", help: [2]string{"d", "delete"}, on: onSelected, when: hasAssertions, at: inPanel, danger: true, asks: true},
		{key: "c", label: "copy previous", name: "Copy the previous version's assertions", words: "bring over", help: [2]string{"c", "copy the previous version's"}, at: inTitle, when: canCopyAssertions},
		assertionFilter(),
		{key: "r", label: "reload", quiet: true, name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: func(m Model) bool {
			return hasStore(m) && idle(secAssertions)(m)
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
		return m.noStoreBody(secAssertions, "assertions")
	}
	if m.waiting(secAssertions) && len(m.assertions) == 0 {
		w, _ := m.contentSize()
		return m.sectionLoadingLine("loading…", w)
	}
	if body, ok := m.loadFailed(secAssertions, "assertions"); ok && len(m.assertions) == 0 {
		return body
	}
	if len(m.assertions) == 0 && !m.assertionsLoaded {
		// A reply for a model since left is dropped, so nothing is known.
		return m.emptyState(icons.I().Assert, "Assertions not read", "[r] read them")
	}
	if len(m.assertions) == 0 && m.knownNoModel() {
		return m.noModelBody(icons.I().Assert, "No assertions yet")
	}
	if len(m.assertions) == 0 {
		example := askedTuple("user:anne", "viewer", "document:1") + style.Faint.Render("  should be allowed")
		hint := "An assertion is a check with an expected answer.\n" + example
		if canCopyAssertions(m) {
			them := "them"
			if len(m.prevSet) == 1 {
				them = "it"
			}
			hint = "The previous one has " + itoa(len(m.prevSet)) + ".\n[c] Copy " + them + " here"
		} else if m.prevNoneFit && len(m.prevSet) > 0 && m.prevKey == m.storeID+"/"+m.assertModelID {
			none := "but it does not fit this model."
			if len(m.prevSet) > 1 {
				none = "none of which fits this model."
			}
			hint = "The previous one has " + itoa(len(m.prevSet)) + ", " + none
		}
		return m.emptyState(icons.I().Assert, "None on this model version", hint)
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

type verdict int

const (
	verdictNotRun verdict = iota
	verdictRunning
	verdictPassed
	verdictFailed
	verdictError
)

func (m Model) verdict(i int) verdict {
	var r assertResult
	if i < len(m.assertResults) {
		r = m.assertResults[i]
	}
	switch {
	case m.assertRunGen != 0 && m.assertRunGen == m.assertGen && (m.assertRunIdx < 0 || m.assertRunIdx == i):
		return verdictRunning
	case r.errored:
		return verdictError
	case !r.ran:
		return verdictNotRun
	case r.pass:
		return verdictPassed
	}
	return verdictFailed
}

// whyNotRun is the first line of what kept assertion i from being run, or "".
func (m Model) whyNotRun(i int) string {
	if m.verdict(i) != verdictError || m.assertResults[i].err == nil {
		return ""
	}
	why, _, _ := strings.Cut(errStr(m.assertResults[i].err), "\n")
	return why
}

// look is the sign and word of a verdict, each its own without colour too.
func (v verdict) look() (sign, word string, c color.Color) {
	off := icons.Current() == icons.ModeOff
	pick := func(glyph, plain string) string {
		if off {
			return plain
		}
		return glyph
	}
	switch v {
	case verdictRunning:
		return pick("…", "~"), "running", style.Muted
	case verdictPassed:
		return icons.I().Check, "passed", style.Green
	case verdictFailed:
		return icons.I().Cross, "failed", style.Red
	case verdictError:
		return "!", "error", style.Amber
	}
	return pick("·", "-"), "not run", style.Faintc
}

// setAssertions replaces the set on screen. A run of another set must not land on
// its rows, so that run and its "running" are dropped. The command says so,
// unless there is no list any more.
func (m *Model) setAssertions(set []openfga.Assertion) tea.Cmd {
	var said tea.Cmd
	if !reflect.DeepEqual(m.assertions, set) {
		m.assertStop()
		m.assertGen++
		m.assertExplain = false
		if m.assertRunGen != 0 && set != nil {
			said = m.toasts.Push(toast.Warn, "the assertions changed: run dropped")
		}
		m.assertRunGen = 0
	}
	m.assertions = set
	return said
}

// beginAssertRun starts a run of row i, or of every row with -1, which
// supersedes any run still on its way.
func (m *Model) beginAssertRun(i int) {
	m.assertStop()
	m.assertReq, m.assertCancel = context.WithCancel(m.reqCtx)
	m.assertGen++
	m.assertRunGen, m.assertRunIdx = m.assertGen, i
	m.populateAssertions()
}

// endAssertRun drops the "running" of the run that answered.
func (m *Model) endAssertRun(gen int) {
	if !staleGen(gen, m.assertRunGen) {
		m.assertRunGen = 0
		m.populateAssertions()
	}
}

func (m *Model) populateAssertions() {
	lw := m.assertionsList.Model.Width()
	users, relations, objects := 0, 0, 0
	for _, a := range m.assertions {
		users = max(users, lipgloss.Width(safeText(a.TupleKey.User)))
		relations = max(relations, lipgloss.Width(safeText(a.TupleKey.Relation)))
		objects = max(objects, lipgloss.Width(safeText(a.TupleKey.Object)))
	}
	cols, short := tupleColumns(users, relations, objects, lw,
		uilist.Column{Title: "Verdict", Min: lipgloss.Width("· not run")},
		uilist.Column{Title: "Expected", Min: len("Expected"), Drop: 1, Tint: style.Muted})

	items := make([]uilist.Item, len(m.assertions))
	for i, a := range m.assertions {
		user, relation, object := safeText(a.TupleKey.User), safeText(a.TupleKey.Relation), safeText(a.TupleKey.Object)
		expected := "denied"
		if a.Expectation {
			expected = "allowed"
		}
		sign, word, tint := m.verdict(i).look()
		tuple := user + " " + relation + " " + object
		rest := relation + " " + icons.Arrow() + " " + object
		verdictCell := sign + " " + word
		if short {
			verdictCell = sign
		}
		// Found by what the tally calls it, too.
		also := ""
		if m.verdict(i) == verdictError {
			also = " could not run"
		}
		it := uilist.Item{
			TitleText: user, Filter: tuple + " " + word + " " + expected + also, ID: tuple, Index: i,
			Cells: []string{viz.Fg(tint, verdictCell), user, relation, object, expected},
		}
		// The row under the user: the expectation goes first when it is short,
		// then the verdict is down to its sign.
		verdictText, expect := sign+" "+word, " · expect "+expected
		if m.compact {
			rest = tuple
		}
		room := lw - narrowRowPad - 1 - lipgloss.Width(rest)
		if lipgloss.Width(verdictText+expect) > room {
			expect = ""
			if lipgloss.Width(verdictText) > room {
				verdictText = sign
			}
		}
		// Why it could not run, ahead of the expectation.
		if why := m.whyNotRun(i); why != "" {
			rest, expect = rest+" · "+why, ""
		}
		it.DescText = viz.Fg(tint, verdictText) + " " + rest + style.Faint.Render(expect)
		if m.compact {
			it.TitleText, it.DescText = verdictText+" "+rest+expect, ""
		}
		items[i] = it
	}
	shapeList(m.assertionsList, cols, lw, m.compact, items)
	if m.pendingAssertionSelect != "" {
		m.assertionsList.SelectID(m.pendingAssertionSelect)
		m.pendingAssertionSelect = ""
	}
}

// selectFirstFailure puts the cursor on the first row on screen that failed or
// could not run.
func (m *Model) selectFirstFailure() {
	for i, row := range m.assertionsList.Model.VisibleItems() {
		if it, ok := row.(uilist.Item); ok {
			if v := m.verdict(it.Index); v == verdictFailed || v == verdictError {
				m.assertionsList.Model.Select(i)
				return
			}
		}
	}
}

// assertTally is the Tests pass meter over the assertions that ran, followed by
// how many errored and how many did not run, on one row of at most w columns.
func (m Model) assertTally(w int) string {
	pass, ran, errored := 0, 0, 0
	for _, r := range m.assertResults {
		if r.errored {
			errored++
		}
		if !r.ran {
			continue
		}
		ran++
		if r.pass {
			pass++
		}
	}
	var parts []string
	if errored > 0 {
		parts = append(parts, viz.Fg(style.Amber, itoa(errored)+" could not run"))
	}
	if n := len(m.assertions) - ran - errored; n > 0 {
		parts = append(parts, style.Faint.Render(itoa(n)+" not run"))
	}
	dot := style.Faint.Render(" · ")
	rest := strings.Join(parts, dot)
	// With no verdict there is nothing to meter.
	if ran > 0 {
		if rest != "" {
			rest = dot + rest
		}
		rest = passMeter(pass, ran, ran, w-lipgloss.Width(rest)) + rest
	}
	return ansi.Truncate(rest, max(w, 0), "…")
}

func assertionsKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
	case "c":
		if !canCopyAssertions(m) {
			return m, nil, false
		}
		if m.assertionsWriting {
			return handled(m, m.wbStatus(toast.Info, "An assertion is still being saved. Wait for it to finish."))
		}
		m.beginLoad()
		m.assertionsWriting = true
		m.assertionWriteGen++
		m.assertOrderNext, m.assertDraft = nil, nil
		m.mutationStatus = "copying assertions…"
		m.status = m.mutationStatus
		return handled(m, copyAssertionsCmd(m.ctx, m.client,
			m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), m.prevSet))
	case "a":
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		if !m.assertionsLoaded {
			// A write replaces the whole set, including what was never read.
			why := "The assertions could not be read. r tries again."
			if m.loading {
				why = "The assertions are still loading."
			}
			cmd := m.wbStatus(toast.Info, why)
			return handled(m, cmd)
		}
		m.assertEditing, m.assertAsNew = nil, false
		return handled(m.enterForm(formWriteAssertion))
	case "e":
		if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
			a := m.assertions[it.Index]
			m.assertEditing, m.assertAsNew, m.lossSaid = &a, false, ""
			nm, cmd := m.enterForm(formWriteAssertion)
			mm := nm.(Model)
			if mm.form == nil { // a write is in flight; enterForm said so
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
			exp := "It expects allowed."
			if !a.Expectation {
				exp = "It expects denied."
			}
			// Two may differ only in what they are checked with.
			if ctx := fga.FormatContextJSON(a.Context); ctx != "" {
				exp += "\nContext: " + ctx
			}
			for _, ct := range a.ContextualTuples {
				exp += "\nContextual tuple: " + fga.FormatTuple(ct)
				if ct.Condition != nil {
					if ctx := fga.FormatContextJSON(ct.Condition.Context); ctx != "" {
						exp += " " + ctx
					}
				}
			}
			label := a.TupleKey.User + " " + a.TupleKey.Relation + " " + a.TupleKey.Object
			question := &confirmAction{
				ofStore: m.storeID,
				title:   "Delete this assertion from " + m.openStoreName() + m.onProfile(),
				action:  "Delete assertion",
				subject: label,
				styled:  askedTuple(a.TupleKey.User, a.TupleKey.Relation, a.TupleKey.Object),
				detail:  exp,
			}
			question.run = func(m *Model) tea.Cmd {
				// The last write can still be on its way: the question stays for another "y".
				if m.assertionsWriting {
					m.confirm = question
					return m.toasts.Push(toast.Info, "An assertion is still being saved. Wait for it to finish.")
				}
				idx := indexAssertion(m.assertions, a)
				if idx < 0 {
					m.status = "This assertion changed since you asked; nothing deleted."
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
				return changeAssertionCmd(m.ctx, m.client,
					m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), a, nil)
			}
			m.confirm = question
		}
		return handled(m, nil)
	case "enter":
		// Run in place: the row and detail show the verdict; Tuple Queries
		// and its result are untouched.
		if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
			m.beginLoad()
			m.beginAssertRun(it.Index)
			m.assertExplain = false
			m.status = "running assertion…"
			return handled(m, runOneAssertionCmd(m.assertReq, m.client, m.storeID, m.assertModelID, it.Index, m.assertions[it.Index], m.assertGen))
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
			// A number of its own, so that a refused save of an earlier
			// answer does not come back for this one. It also supersedes a
			// query still in flight: that result must not close this tree or
			// overwrite the one seeded here.
			m.queryGen++
			m.setResult(queryResultMsg{gen: m.queryGen, modelID: m.assertModelID, badge: true, vals: [3]string{u, rel, obj}, mode: "check", qctx: qc})
			m.hasResult = false
			m.answersDropped = false // the note is about another question
			// Two concurrent commands (the check and its tree) each need
			// their own begin so the spinner outlasts whichever lands first.
			m.beginLoad()
			m.beginLoad()
			m.beginAssertRun(it.Index)
			m.cancelPath()
			m.dropQuery()
			m.status = "resolving assertion…"
			why := m.startWhy(m.assertModelID, u, rel, obj, qc)
			return handled(m, tea.Batch(
				runOneAssertionCmd(m.assertReq, m.client, m.storeID, m.assertModelID, it.Index, a, m.assertGen),
				why,
			))
		}
		return handled(m, nil)
	case "t":
		if len(m.assertions) == 0 {
			cmd := m.wbStatus(toast.Info, "No assertions to run. a adds one.")
			return handled(m, cmd)
		}
		m.beginLoad()
		m.beginAssertRun(-1)
		m.status = "running assertions…"
		return handled(m, runAssertionsCmd(m.assertReq, m.client, m.storeID, m.assertModelID, m.assertions, m.assertGen))
	case "r":
		if m.sectionLoading(secAssertions) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.prevKey = "" // the offer is read again too
			m.beginLoad()
			m.assertLoadGen++
			cmd := m.loadAssertions(m.modelID)
			return handled(m, cmd)
		}
	}
	return m, nil, false
}
