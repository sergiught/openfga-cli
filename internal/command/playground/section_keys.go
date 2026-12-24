package playground

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// handleSectionKey handles a keypress when the right-hand panel has focus,
// dispatching per section (stores, model, tuples, changes, query, assertions,
// profiles). Split out of update.go to keep that file focused on the message
// dispatch loop.
func (m Model) handleSectionKey(key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// "v" toggles the compact, full-width list view for the sections that
	// support it. It's a no-op everywhere else.
	if key == "v" {
		switch m.section {
		case secTuples, secChanges, secAssertions:
			m.compact = !m.compact
			m.populateTuples()
			m.populateChanges()
			m.populateAssertions()
			m.resize()
			if m.compact {
				m.status = "compact view"
			} else {
				m.status = "detail view"
			}
			return m, nil
		}
	}
	// Narrow windows hide the detail pane: tab shows it full-width (enter too
	// where it is otherwise unbound), tab again or esc returns to the list.
	// API Logs keeps tab for its detail sections once the detail is open.
	if m.splitNarrow() && m.hasDetail() {
		open := key == "tab" || (key == "enter" && (m.section == secTuples || m.section == secChanges || m.section == secAPILogs))
		switch {
		case open && !m.detailFull:
			m.detailFull = true
			m.refreshAPILogVP()
			return m, nil
		case key == "tab" && m.detailFull && m.section != secAPILogs:
			m.detailFull = false
			return m, nil
		case key == "/" && m.detailFull:
			// Bring the list back so the filter prompt is visible, then let
			// the section start the filter.
			m.detailFull = false
			m.resize()
		}
	}
	switch m.section {
	case secProfiles:
		switch key {
		case "enter":
			if it, ok := m.profilesList.Selected(); ok {
				// Hoisted: switchProfile reaches activateResolved, which renews
				// reqCtx. Losing that mutation would leave the model holding a
				// cancelled context — every later read would fail instantly and
				// staleCancel would drop it silently. See TUI-F8.
				cmd := m.switchProfile(it.ID)
				return m, cmd
			}
		case "a":
			return m.enterForm(formAddProfile)
		case "e":
			if it, ok := m.profilesList.Selected(); ok {
				if it.ID == m.ephemeralProfile {
					m.status = "the " + it.ID + " profile is ephemeral and can't be edited"
					return m, nil
				}
				p, _ := m.cli.Config.Get(it.ID)
				auth := p.ResolvedAuth()
				m.profileEditName = it.ID
				m.profileAuthMethod = auth.Method
				if m.profileAuthMethod == "" {
					m.profileAuthMethod = config.AuthNone
				}
				nm, cmd := m.enterForm(formEditProfile)
				mm := nm.(Model)
				mm.form.SetValues(profileFormValues(false, p.APIURL, p.StoreID, p.ModelID, auth))
				return mm, cmd
			}
			return m, nil
		case "d":
			if it, ok := m.profilesList.Selected(); ok {
				id := it.ID
				if id == m.ephemeralProfile {
					m.status = "the " + id + " profile is ephemeral and can't be removed"
					return m, m.toasts.Push(toast.Error, m.status)
				}
				if id == m.profile {
					m.status = "cannot remove the active profile " + id + "; switch first"
					return m, m.toasts.Push(toast.Error, m.status)
				}
				m.confirm = &confirmAction{
					action:  "Remove profile",
					subject: id,
					detail:  "This deletes its saved credentials.",
					run: func(m *Model) tea.Cmd {
						prev, _ := m.cli.Config.Get(id)
						if err := m.cli.Config.Remove(id); err != nil {
							return m.toastErr("profile", err)
						}
						saved, err := m.saveConfigWithSecretCleanup(id, true, prev.Auth.ConfiguredSecretFields()...)
						if err != nil {
							if saved {
								m.populateProfiles()
								m.status = "profile removed, but saved credentials could not be deleted: " + err.Error()
								return m.toasts.Push(toast.Error, m.status)
							}
							// Roll back the in-memory removal so the profile list stays
							// consistent with what's actually on disk, and don't claim
							// success.
							m.cli.Config.Set(id, prev)
							return m.configSaveErrCmd(err)
						}
						m.populateProfiles()
						m.status = "removed profile " + id
						return m.toasts.Push(toast.Success, m.status)
					},
				}
			}
			return m, nil
		}
		cmd := m.profilesList.Update(msg)
		return m, cmd

	case secStores:
		switch key {
		case "y":
			return m.copySelected()
		case "enter":
			if it, ok := m.storesList.Selected(); ok && it.Index < len(m.stores) {
				// Hoisted: selectStore mutates m through a pointer (renewing
				// reqCtx among other state), and Go leaves the plain read of m
				// unordered against that call — see TUI-F8.
				cmd := m.selectStore(m.stores[it.Index])
				// Land in the store's model diagram, focused, since that is
				// where exploring a freshly picked store starts.
				nm, navCmd := m.gotoSection(secModel)
				mm := nm.(Model)
				mm.focus = shell.FocusPanel
				return mm, tea.Batch(cmd, navCmd)
			}
		case "a", "n":
			return m.enterForm(formCreateStore)
		case "d":
			if it, ok := m.storesList.Selected(); ok && it.Index < len(m.stores) {
				s := m.stores[it.Index]
				m.confirm = &confirmAction{
					action:  "Delete store",
					subject: s.Name,
					detail:  "This permanently deletes the store and all its models, tuples and assertions.",
					require: s.ID,
					run: func(m *Model) tea.Cmd {
						if m.storeDeleting {
							m.status = "store deletion already in progress"
							return nil
						}
						m.beginLoad()
						m.storeDeleting = true
						m.storeDeleteGen++
						m.mutationStatus = "deleting store " + s.Name + "…"
						m.status = m.mutationStatus
						return deleteStoreCmd(m.ctx, m.client,
							m.mutationOrigin("", "", m.storeDeleteGen), s.ID)
					},
				}
			}
			return m, nil
		case "r":
			if m.sectionLoading(secStores) {
				return m, nil
			}
			m.beginLoad()
			// A manual reload racing the refresh a create/delete already
			// triggers (or another manual reload) must not let the older of
			// the two overwrite the newer list.
			m.storesGen++
			m.markLoading(secStores)
			m.dropOverviews()
			return m, loadStoresCmd(m.ctx, m.client, m.storesGen)
		}
		cmd := m.storesList.Update(msg)
		return m, cmd

	case secModel:
		if cmd, ok := m.handleOptKey(key); ok {
			return m, cmd
		}
		if m.opt.view != optNone {
			// The bench and review views cover the graph: the keys that would
			// reload, edit, switch, copy, scroll or pan it must not act on
			// what is hidden. (space is review's accept key, handled above; in bench
			// it reaches here.)
			switch key {
			case "e", "m", "r", "y", "left", "right", "h", "l", "b", "f", "space",
				"shift+left", "shift+right", "shift+up", "shift+down":
				return m, nil
			}
		}
		switch key {
		case "y":
			return m.copySelected()
		case "B":
			cmd := m.openBench()
			return m, cmd
		case "e":
			if m.storeID == "" {
				m.status = "select a store first"
				return m, nil
			}
			if !m.modelLoaded {
				// The template would read as the store's model, one ctrl+s from
				// replacing it.
				m.status = "the model could not be read; r tries again"
				if m.loading {
					m.status = "the model is still loading"
				}
				return m, nil
			}
			m.editorOpen = true
			m.editorErr = ""
			if m.modelDSL != "" {
				m.editor.SetValue(m.modelDSL)
			} else {
				m.editor.SetValue(modelTemplate)
			}
			m.refreshEditorDiagnostics()
			m.editorTop = 0
			return m, nil
		case "m":
			if m.storeID == "" {
				m.status = "select a store first"
				return m, nil
			}
			m.modelPicking = true
			m.beginLoad()
			// A rapid close/reopen of the picker must not let an older list
			// response (from a previous open) overwrite the model list a newer
			// open already applied.
			m.modelsGen++
			return m, loadModelsCmd(m.reqCtx, m.client, m.storeID, m.modelsGen)
		case "r":
			if m.sectionLoading(secModel) {
				return m, nil
			}
			if m.storeID != "" {
				m.beginLoad()
				m.modelGen++
				m.markLoading(secModel)
				return m, loadModelCmd(m.reqCtx, m.client, m.storeID, m.modelGen)
			}
		case "v":
			if len(m.graph.Types) == 0 {
				return m, nil
			}
			m.stopOptimizer()
			m.graphView = 1 - m.graphView
			m.initGraphState()
			body := m.renderGraph()
			m.graphVP.SetContent(body)
			m.openGraph(body)
			if m.graphView == 1 {
				m.status = "cost view — v for diagram"
			} else {
				m.status = "model diagram — v for cost view"
			}
			return m, nil
		case "tab", "shift+tab":
			if m.graphView != 0 || m.opt.view != optNone || len(m.graphBounds) == 0 {
				return m, nil
			}
			delta := 1
			if key == "shift+tab" {
				delta = -1
			}
			b := m.selectGraphCard(delta)
			if title := b.Y; title >= m.graphVP.YOffset() && title < m.graphVP.YOffset()+m.graphVP.Height() {
				// Stop any scroll still heading for the card just left.
				m.snapGraphTo(m.graphVP.YOffset())
				return m, nil
			}
			return m.scrollGraphTo(float64(b.Y))
		case "enter":
			if m.graphView != 0 || m.opt.view != optNone || m.graphSel == "" {
				return m, nil
			}
			m.toggleGraphCard()
			return m, nil
		case "a":
			if m.graphView != 0 || m.opt.view != optNone || m.graphSel == "" {
				return m, nil
			}
			m.toggleGraphFocusEdges()
			return m, nil
		case "E":
			if m.graphView != 0 || m.opt.view != optNone || len(m.graph.Types) == 0 {
				return m, nil
			}
			m.toggleGraphAll()
			return m, nil
		case "up", "k", "shift+up":
			return m.scrollGraph(-graphLineStep)
		case "down", "j", "shift+down":
			return m.scrollGraph(graphLineStep)
		case "shift+left", "left", "h":
			return m.panGraph(-graphColStep)
		case "shift+right", "right", "l":
			return m.panGraph(graphColStep)
		case "pgup", "b":
			return m.scrollGraph(-m.graphVP.Height())
		case "pgdown", "f", "space":
			return m.scrollGraph(m.graphVP.Height())
		case "home", "g":
			return m.scrollGraphTo(0)
		case "end", "G":
			return m.scrollGraphTo(float64(m.graphMaxOffset()))
		}
		return m, nil

	case secTuples:
		switch key {
		case "y":
			return m.copySelected()
		case "a":
			if m.storeID == "" {
				m.status = "select a store first"
				return m, nil
			}
			return m.enterForm(formWriteTuple)
		case "f":
			// This shadows the list's own next-page binding (bubbles binds f
			// alongside right/l/pgdown, which still page), the same way d is
			// already shadowed by delete.
			if m.storeID == "" {
				m.status = "select a store first"
				return m, nil
			}
			return m.enterForm(formTupleFilter)
		case "c":
			if m.storeID == "" {
				m.status = "select a store first"
				return m, nil
			}
			if k, ok := m.selectedTuple(); ok {
				return m.checkTuple(k)
			}
			return m, nil
		case "d":
			if k, ok := m.selectedTuple(); ok {
				styled := tupleParts(k.User, k.Relation, k.Object)
				// Whatever the plain form adds after the tuple, such as its condition.
				if rest := strings.TrimPrefix(fga.FormatTuple(k), k.User+" "+k.Relation+" "+k.Object); rest != "" {
					styled += style.Faint.Render(safeText(rest))
				}
				m.confirm = &confirmAction{
					action:  "Delete tuple",
					subject: fga.FormatTuple(k),
					styled:  styled,
					run: func(m *Model) tea.Cmd {
						if m.tupleMutating {
							m.status = "tuple mutation already in progress"
							return nil
						}
						m.beginLoad()
						m.tupleMutating = true
						m.tupleMutationGen++
						m.mutationStatus = "deleting tuple " + fga.FormatTuple(k) + "…"
						m.status = m.mutationStatus
						return writeTupleCmd(m.ctx, m.client,
							m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), k, true)
					},
				}
			}
			return m, nil
		case "r":
			if m.sectionLoading(secTuples) {
				return m, nil
			}
			if m.storeID != "" {
				m.beginLoad()
				m.tuplesGen++
				m.markLoading(secTuples)
				m.dropObjectTuples()
				return m, m.tuplesReloadCmd()
			}
		}
		cmd := m.tuplesList.Update(msg)
		return m, cmd

	case secChanges:
		switch key {
		case "r":
			if m.sectionLoading(secChanges) {
				return m, nil
			}
			if m.storeID != "" {
				m.beginLoad()
				m.changesGen++
				cmd := m.loadChanges()
				return m, cmd
			}
		}
		cmd := m.changesList.Update(msg)
		return m, cmd

	case secQuery:
		// While the resolution tree is open it captures navigation.
		if m.showRes {
			switch key {
			case "w":
				m.closeRes()
			case "p":
				m.setResPathOnly(!m.resPathOnly)
			case "left", "h":
				m.resVP.ScrollLeft(4)
			case "right", "l":
				m.resVP.ScrollRight(4)
			default:
				var cmd tea.Cmd
				m.resVP, cmd = m.resVP.Update(msg)
				return m, cmd
			}
			return m, nil
		}
		switch key {
		case "i", "enter":
			// Hoisted: enterQueryEdit mutates m through a pointer (editing, and
			// status on the no-store path), and Go leaves a plain read of m
			// unordered against that call — see TUI-F8. Same below.
			cmd := m.enterQueryEdit()
			return m, cmd
		case "ctrl+s":
			// Run from normal mode: enter the form and submit it through the
			// form's own path, so empty or invalid fields show the same error.
			edit := m.enterQueryEdit()
			if !m.editing {
				return m, nil
			}
			nm, cmd := m.handleQueryForm(msg)
			if mm, ok := nm.(Model); ok {
				mm.refreshQuerySuggestions()
				nm = mm
			}
			return nm, tea.Batch(edit, cmd)
		case "m", "]", "tab":
			// Browse modes without entering the form.
			m.cycleQueryMode(1)
		case "[", "shift+tab":
			m.cycleQueryMode(-1)
		case "w":
			// Show why: the Check resolution tree for the last check.
			if m.queryWhyReady() {
				m.beginLoad()
				// Asking again about an assertion keeps it on screen.
				m.resFromAssert = m.explaining()
				why := m.startWhy(m.modelID, m.result.vals[0], m.result.vals[1], m.result.vals[2], m.result.qctx)
				return m, why
			}
			m.status = m.whyRefusal("w")
			return m, m.toasts.Push(toast.Info, m.status)
		case "a":
			return m.saveAsAssertion()
		case "y":
			return m.copySelected()
		case "H":
			if len(m.history) == 0 {
				m.status = "no recent queries yet"
				return m, m.toasts.Push(toast.Info, m.status)
			}
			m.populateHistory()
			m.historyPicking = true
			return m, nil
		}
		return m, nil

	case secAssertions:
		switch key {
		case "a":
			if m.storeID == "" {
				m.status = "select a store first"
				return m, nil
			}
			if !m.assertionsLoaded {
				// A write replaces the whole set, including what was never read.
				m.status = "the assertions could not be read; r tries again"
				if m.loading {
					m.status = "the assertions are still loading"
				}
				return m, nil
			}
			m.assertEditing = nil
			return m.enterForm(formWriteAssertion)
		case "e":
			if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
				a := m.assertions[it.Index]
				m.assertEditing = &a
				nm, cmd := m.enterForm(formWriteAssertion)
				mm := nm.(Model)
				if mm.form == nil { // a write is in flight; enterForm set the status
					return mm, cmd
				}
				hasContext := len(a.Context) > 0 || len(a.ContextualTuples) > 0
				mm.form.SetValues([]string{a.TupleKey.User, a.TupleKey.Relation, a.TupleKey.Object, strconv.FormatBool(a.Expectation), strconv.FormatBool(hasContext), formatContextJSON(a.Context), formatContextualTuples(a.ContextualTuples)})
				syncAssertionContext(mm.form)
				return mm, cmd
			}
			return m, nil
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
			return m, nil
		case "enter":
			// Run in place: the row and detail show the verdict; Tuple Queries
			// and its result are untouched.
			if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
				m.beginLoad()
				m.assertGen++
				m.assertExplain = false
				m.status = "running assertion…"
				return m, runOneAssertionCmd(m.reqCtx, m.client, m.storeID, m.assertModelID, it.Index, m.assertions[it.Index], m.assertGen)
			}
			return m, nil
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
				return m, tea.Batch(
					runOneAssertionCmd(m.reqCtx, m.client, m.storeID, m.assertModelID, it.Index, a, m.assertGen),
					why,
				)
			}
			return m, nil
		case "t":
			if len(m.assertions) == 0 {
				m.status = "no assertions to run"
				return m, nil
			}
			m.beginLoad()
			m.assertGen++
			m.status = "running assertions…"
			return m, runAssertionsCmd(m.reqCtx, m.client, m.storeID, m.assertModelID, m.assertions, m.assertGen)
		case "r":
			if m.sectionLoading(secAssertions) {
				return m, nil
			}
			if m.storeID != "" {
				m.beginLoad()
				m.assertLoadGen++
				cmd := m.loadAssertions(m.modelID)
				return m, cmd
			}
		}
		cmd := m.assertionsList.Update(msg)
		return m, cmd

	case secAPILogs:
		if m.recorder == nil {
			return m, nil
		}
		entries := m.recorder.Snapshot()
		switch key {
		case "up", "k":
			if m.apiLogSel > 0 {
				m.apiLogSel--
				m.apiLogHScroll = 0
				m.refreshAPILogVP()
				m.apiLogVP.GotoTop()
			}
			return m, nil
		case "down", "j":
			if m.apiLogSel < len(entries)-1 {
				m.apiLogSel++
				m.apiLogHScroll = 0
				m.refreshAPILogVP()
				m.apiLogVP.GotoTop()
			}
			return m, nil
		case "J":
			// Scroll the detail section down (j/k and the arrows drive the list,
			// so the body gets its own keys).
			m.apiLogVP.ScrollDown(apiLogScrollStep)
			return m, nil
		case "K":
			m.apiLogVP.ScrollUp(apiLogScrollStep)
			return m, nil
		case "tab":
			// Cycle the detail sub-section (Req/Resp headers/body); the section
			// keeps across entry changes so you can compare the same part.
			m.apiLogTab = (m.apiLogTab + 1) % len(apiLogTabs)
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			return m, nil
		case "shift+tab":
			m.apiLogTab = (m.apiLogTab + len(apiLogTabs) - 1) % len(apiLogTabs)
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			return m, nil
		case "left":
			// Scroll the selected row's URL left so the start comes back.
			m.apiLogHScroll -= apiLogHStep
			if m.apiLogHScroll < 0 {
				m.apiLogHScroll = 0
			}
			return m, nil
		case "right":
			// Scroll the selected row's URL right to read a long path in full.
			if pathLen := m.selectedAPILogPathLen(entries); m.apiLogHScroll+apiLogHStep <= pathLen {
				m.apiLogHScroll += apiLogHStep
			}
			return m, nil
		case "pgdown", "pgup", "home", "g", "end", "G":
			// The request list pages and jumps like every other list; f/b/space
			// still page the detail below it.
			_, h := m.contentSize()
			if sel := listJump(key, m.apiLogSel, len(entries), h); sel != m.apiLogSel {
				m.apiLogSel = sel
				m.apiLogHScroll = 0
				m.refreshAPILogVP()
				m.apiLogVP.GotoTop()
			}
			return m, nil
		case "f", "space":
			m.apiLogVP.PageDown()
			return m, nil
		case "b":
			m.apiLogVP.PageUp()
			return m, nil
		case "ctrl+d":
			m.apiLogVP.HalfPageDown()
			return m, nil
		case "ctrl+u":
			m.apiLogVP.HalfPageUp()
			return m, nil
		case "v":
			m.apiLogPretty = !m.apiLogPretty
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			if m.apiLogPretty {
				m.status = "pretty bodies"
			} else {
				m.status = "raw bodies"
			}
			return m, nil
		case "x":
			m.recorder.Clear()
			m.apiLogSel = 0
			m.apiLogHScroll = 0
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			m.status = "cleared API logs"
			return m, nil
		}
		return m, nil

	case secTestResults:
		return m.handleTestResultsKey(key)
	}
	return m, nil
}

// handleTestResultsKey handles a keypress in the Tests section: file/test
// navigation and the run/edit/new/delete/coverage/explain actions. Split out of
// handleSectionKey (and merged from what were two sequential switches) so the
// whole Tests behavior lives in one place, with one switch. Dead-end feedback
// rides on toasts, since the Tests footer renders no status text (see wbStatus).
func (m Model) handleTestResultsKey(key string) (tea.Model, tea.Cmd) {
	if m.wb.running {
		switch key {
		case "a", "n", "e", "t", "T", "c", "v", "up", "k", "down", "j", "enter", "space", "d":
			return m, m.wbStatus(toast.Info, "tests running…")
		}
	}
	switch key {
	case "a", "n":
		return m.openWorkbenchNewPrompt()
	case "e":
		return m.openWorkbenchEditor()
	case "t":
		return m.runSuite("")
	case "T":
		tf, _, ok := m.wbSelectedFile()
		if !ok {
			return m, nil
		}
		return m.runSuite(wbFileStem(m.wb.workspace, tf) + "/*")
	case "c":
		if m.wb.coverage == nil {
			m.wb.showCoverage = false
			// Distinguish "ran, but coverage couldn't be built" (e.g. a
			// multi-model workspace) from "not run yet" so the hint is
			// actionable rather than a misleading "run first".
			if m.wb.coverageErr != "" {
				return m, m.wbStatus(toast.Info, "coverage unavailable: "+m.wb.coverageErr)
			}
			return m, m.wbStatus(toast.Info, "run tests first (t) to see coverage")
		}
		m.wb.showCoverage = !m.wb.showCoverage
		if m.wb.showCoverage {
			m.wb.verbose = false
			m.wb.covScroll = 0
			return m, m.wbToggle("coverage — c to hide")
		}
		return m, m.wbToggle("coverage hidden")
	case "v":
		return m, m.toggleVerbose()
	case "pgdown", "pgup", "home", "g", "end", "G":
		if m.wb.showCoverage && m.wb.coverage != nil {
			return m, nil
		}
		_, h := m.contentSize()
		m.wb.treeSel = listJump(key, m.wb.treeSel, len(m.wbVisibleNodes()), h)
		m.wb.detailScroll = 0
		m.clampWbTreeSel()
	case "up", "k":
		// The coverage report isn't a cursor list — while it's shown, up/k
		// scroll it (mirroring the wheel; see handleWheel) instead of moving
		// the tree's selection, which would be invisible behind the coverage
		// pane and desync the tree from what the arrow keys just did.
		if m.wb.showCoverage && m.wb.coverage != nil {
			w, h := m.contentSize()
			m.wb.covScroll = clampScroll(m.wb.covScroll, true, renderWorkbenchCoverage(m.wb.coverage, w), h)
			return m, nil
		}
		m.wb.treeSel--
		m.wb.detailScroll = 0
		m.clampWbTreeSel()
	case "down", "j":
		if m.wb.showCoverage && m.wb.coverage != nil {
			w, h := m.contentSize()
			m.wb.covScroll = clampScroll(m.wb.covScroll, false, renderWorkbenchCoverage(m.wb.coverage, w), h)
			return m, nil
		}
		m.wb.treeSel++
		m.wb.detailScroll = 0
		m.clampWbTreeSel()
	case "enter", "space":
		// On a file node, toggle whether its tests are shown; on a test
		// node, drill in by toggling its explanation (same as "v").
		if node, ok := m.wbSelectedNode(); ok {
			switch node.kind {
			case wbNodeFile:
				m.wbToggleCollapse(m.wb.files[node.fileIdx].Path)
				m.clampWbTreeSel()
			case wbNodeTest:
				return m, m.toggleVerbose()
			}
		}
	case "d":
		tf, _, ok := m.wbSelectedFile()
		if m.wb.workspace == nil || !ok {
			return m, m.wbStatus(toast.Info, "no test file to delete")
		}
		m.confirm = &confirmAction{
			action:  "Delete test file",
			subject: filepath.Base(tf.Path),
			detail:  tf.Path,
			run: func(m *Model) tea.Cmd {
				// Path-safety: never remove a file outside the workspace root, even
				// if tf.Path were somehow tampered with (it always comes from the
				// loaded workspace, so this is defense-in-depth, mirroring the same
				// guard on the editor's write path).
				if m.wb.workspace == nil || !withinRoot(m.wb.workspace.Root, tf.Path) {
					return m.wbStatus(toast.Error, "refused: path outside workspace")
				}
				if err := os.Remove(tf.Path); err != nil { //nolint:gosec // G703: withinRoot above confines tf.Path to the workspace
					return m.wbStatus(toast.Error, "delete failed: "+err.Error())
				}
				// Reload the workspace so the parsed test files reflect the
				// deletion. A reload failure (e.g. a bare test-file workspace whose
				// only file was just deleted, leaving no manifest to re-resolve)
				// must not crash — fall back to an empty file list.
				if ws, err := modeltest.LoadWorkspace(m.wb.workspace.Root); err == nil {
					m.wb.workspace = ws
					m.wb.files = ws.TestFiles
					m.rememberSandboxWorkspace()
				} else {
					m.wb.files = nil
				}
				m.clampWbTreeSel()
				// Confirm the deletion with a visible toast — the Tests footer shows
				// no status text, so a status-only line would leave no feedback.
				done := m.wbStatus(toast.Success, "deleted "+filepath.Base(tf.Path)+m.sandboxTestEditNote())
				if len(m.wb.files) == 0 {
					return done
				}
				// Re-run the suite so results/coverage no longer reflect the
				// deleted file.
				return tea.Batch(done, m.rerunSuite())
			},
		}
		return m, nil
	}
	return m, nil
}

// listJump is where a cursor on row sel of n rows lands for a paging or jump
// key in a pane h rows tall; keys that are not one of those leave it alone.
func listJump(key string, sel, n, h int) int {
	page := max(h-2, 1)
	switch key {
	case "pgdown":
		sel += page
	case "pgup":
		sel -= page
	case "home", "g":
		sel = 0
	case "end", "G":
		sel = n - 1
	}
	return max(min(sel, n-1), 0)
}

// saveAsAssertion saves the check on screen as an assertion of the model it ran
// with, expecting the answer it was just given.
func (m Model) saveAsAssertion() (tea.Model, tea.Cmd) {
	var refusal string
	switch {
	case m.qmode != 0:
		refusal = "only a check can be saved as an assertion"
	case m.queryPendingGen != 0:
		refusal = "the query is still running"
	case !m.queryWhyReady():
		refusal = "run a check first"
	case m.assertionsWriting:
		refusal = "assertion write already in progress"
	}
	if refusal != "" {
		m.status = refusal
		return m, m.toasts.Push(toast.Info, m.status)
	}
	r := m.result
	a := openfga.Assertion{
		TupleKey:         openfga.CheckRequestTupleKey{User: r.vals[0], Relation: r.vals[1], Object: r.vals[2]},
		Expectation:      r.ok,
		ContextualTuples: r.qctx.contextual,
		Context:          r.qctx.context,
	}
	m.beginLoad()
	m.assertionsWriting = true
	m.assertionWriteGen++
	m.mutationStatus = "saving assertion…"
	m.status = m.mutationStatus
	return m, saveAssertionCmd(m.ctx, m.client, m.mutationOrigin(m.storeID, r.modelID, m.assertionWriteGen), a)
}

// selectedTuple is the highlighted row of the Tuples list, if there is one.
func (m Model) selectedTuple() (openfga.TupleKey, bool) {
	if m.tuplesList == nil {
		return openfga.TupleKey{}, false
	}
	if it, ok := m.tuplesList.Selected(); ok && it.Index < len(m.tuples) {
		return m.tuples[it.Index].Key, true
	}
	return openfga.TupleKey{}, false
}
