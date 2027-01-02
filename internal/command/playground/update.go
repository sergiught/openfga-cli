package playground

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/oklog/ulid/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/optimize/benchfmt"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

// ambientIdle is how long the user may go without a key, mouse or resize
// before the ambient loops (the connected-dot breathe)
// stop and the screen settles to a static frame.
const ambientIdle = 6 * time.Second

// breathePeriod is one pulse of the connected dot.
const breathePeriod = 2 * time.Second

// cardsRise is the model graph's staggered card reveal.
const cardsRise = 300 * time.Millisecond

// logoDraw is the sidebar mark's one-shot entrance, played once at launch.
const logoDraw = 900 * time.Millisecond

// Durations of the dialog fade-in, toast slide-in and list selection trail.
const (
	dialogFade = 150 * time.Millisecond
	toastSlide = 150 * time.Millisecond
	trailFade  = 140 * time.Millisecond
	// sectionFade ghosts the main body briefly after a section switch.
	sectionFade = 120 * time.Millisecond
)

// Update is the central dispatcher. It forwards every message to the toast
// model first (so its expiry timer advances regardless of which branch below
// handles the message), then dispatches as before.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, frame := msg.(motion.FrameMsg); frame {
		return m.update(msg)
	}
	before := m.motionSnapshot()
	wasDialog := m.dialogID()
	wasEnabled := motion.Enabled()
	var resume tea.Cmd
	switch msg.(type) {
	case tea.MouseMotionMsg: // a passing pointer is not input
	case tea.KeyPressMsg, tea.MouseMsg, tea.WindowSizeMsg:
		resume = m.noteInput()
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
		m.landing = false
	}
	nm, cmd := m.update(msg)
	m2, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	// The server answered, with the model or with there being none.
	if _, answer := msg.(modelLoadedMsg); answer && m2.landing && m2.modelLoaded {
		m2.landing = false
		to, entered := m2.gotoSection(secModel)
		m2, cmd = to.(Model), tea.Batch(cmd, entered)
	}
	if m2.quitWarned && !m2.writeOnItsWay() {
		m2.quitWarned = false
		m2.toasts.Drop(quitToast)
	}
	cmd = tea.Batch(m2.toastHeld(cmd), m2.firstRunNotice(msg))
	// A sidebar over the content closes once something is chosen.
	if m2.focus != shell.FocusSidebar {
		m2.closeSidebarOver()
	}
	if m2.dialogID() != wasDialog {
		m2.dlg = dialogState{opened: m2.clock.Now()}
	}
	// A dialog that comes up ends what the pointer was doing under it.
	if !before.dialogOpen && m2.dialogOpen() {
		m2.hover, m2.drag = "", nil
	}
	if m2.section != before.section {
		m2.drag = nil
	}
	// The Definition tab has no rows to choose from. It also opens when a save
	// reads what another program wrote.
	if m2.cli.Config.DefinitionShown() {
		m2.rel.inside = false
	}
	m2.followPanelItem()
	tc := m2.playTransitions(before)
	lay := m2.showGraph()
	return m2, tea.Batch(cmd, tc, lay, resume, m2.syncAmbient(before.dialogOpen, wasEnabled))
}

// noteInput records user input and, if the ambient loops were paused, restarts
// the breathe loop. The
// returned command must reach the runtime.
func (m *Model) noteInput() tea.Cmd {
	m.lastInput = m.clock.Now()
	if !m.ambientPaused {
		return nil
	}
	// Clear the pause even under a dialog: syncAmbient starts the loop when the
	// dialog closes, but only while the pause flag is down.
	m.ambientPaused = false
	if m.dialogOpen() {
		return nil
	}
	return m.clock.StartLoop("breathe", breathePeriod)
}

// syncAmbient keeps the breathe loop in step with the motion setting and with
// what is on screen: it is stopped while motion is off or a dialog covers the
// screen, so the clock goes fully idle there, and it is started when motion
// comes on (a switch from mono to a colour theme) or the covering dialog
// closes. Starting only on those transitions, and never while the loop already
// runs, means repeated theme previews cannot start a second tick chain. It
// returns the loop's tick command when it starts the loop.
func (m *Model) syncAmbient(wasCovered, wasEnabled bool) tea.Cmd {
	covered := m.dialogOpen()
	if !motion.Enabled() || covered {
		m.clock.StopLoop("breathe")
		return nil
	}
	if (wasCovered || !wasEnabled) && !m.ambientPaused && !m.clock.Looping("breathe") {
		return m.clock.StartLoop("breathe", breathePeriod)
	}
	return nil
}

// pauseAmbient stops the ambient loops once ambientIdle has passed without
// input, so the clock schedules no more ticks and the frame is static.
func (m *Model) pauseAmbient() {
	if m.ambientPaused || m.clock.Now().Sub(m.lastInput) < ambientIdle {
		return
	}
	m.ambientPaused = true
	m.clock.StopLoop("breathe")
}

// motionSnapshot is the handful of values whose change starts an animation.
type motionSnapshot struct {
	section    section
	dialogOpen bool
	toasts     int
	modelDSL   string
	graphView  int
}

func (m Model) motionSnapshot() motionSnapshot {
	return motionSnapshot{m.section, m.dialogOpen(), len(m.toasts.Levels()), m.modelDSL, m.graphView}
}

// playTransitions starts the animations for whatever changed since before.
// Keys never wait on them: the state has already changed, this only decorates.
// Every returned command must reach the runtime (the clock runs one tick chain).
func (m *Model) playTransitions(before motionSnapshot) tea.Cmd {
	var cmds []tea.Cmd
	now := m.motionSnapshot()
	if now.section != before.section {
		cmds = append(cmds, m.clock.SetTarget("nav", float64(now.section)))
		cmds = append(cmds, m.clock.Play("section", sectionFade))
		cmds = append(cmds, m.offersFollowSection(before.section))
	}
	if now.section == secModel && (before.section != secModel || before.modelDSL != now.modelDSL) {
		cmds = append(cmds, m.clock.Play("cards", cardsRise))
	}
	if now.dialogOpen && !before.dialogOpen {
		cmds = append(cmds, m.clock.Play("dialog", dialogFade))
	}
	if now.toasts > before.toasts {
		cmds = append(cmds, m.clock.Play("toast", toastSlide))
	}
	if l := m.sectionList(); l != nil {
		if from, ok := l.TakeMove(); ok && motion.Enabled() {
			l.SetMotion(0, from)
			cmds = append(cmds, m.clock.Play("trail", trailFade))
		}
	}
	cmds = append(cmds, m.syncOverview(), m.syncObjectTuples(), m.syncChangeAges())
	return tea.Batch(cmds...)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	wasMoving := m.clock.Moving("graph")
	wasAnimating := m.graphAnimating()
	wasRising := m.clock.Playing("cards") && m.section == secModel && m.graphView == 0 && len(m.graph.Types) > 0
	if _, frame := msg.(motion.FrameMsg); frame {
		m.pauseAmbient()
	}
	if handled, cmd := m.clock.Update(msg); handled {
		if m.wb.unshown > 0 {
			m.snapReveal()
		}
		// Re-render the diagram for this frame of the card rise;
		// SetContent keeps the scroll offsets; the settling frame renders once
		// more so the diagram lands on its static look.
		if wasAnimating || wasRising || m.graphAnimating() {
			m.graphVP.SetContent(m.renderGraph())
		}
		// The clock's own frame: advance the animations. Only a moving graph
		// spring writes the viewport (the settling frame still lands on the
		// target); settled or ambient frames must not undo offsets that other
		// code clamped or set without touching the spring.
		if wasMoving {
			m.graphVP.SetYOffset(int(math.Round(m.clock.Value("graph"))))
		}
		// A card selected mid-rise was placed against the rising frame's
		// geometry; once the rise settles, bring it fully into view again.
		if wasRising && !m.clock.Playing("cards") && m.graphSel != "" {
			m.revealSelectedGraphCard()
		}
		return m, cmd
	}
	toastCmd := m.toasts.Update(msg)
	wasLoading := m.loading
	healSec, healed := m.healAnswer(msg)
	outage := m.outage
	// The person did not ask for it, so only the section on screen speaks up.
	m.healQuiet = healed && healSec != m.section
	nm, cmd := m.dispatch(msg)
	m2 := nm.(Model)
	m2.healQuiet = false
	if healed {
		// What fails while healing waits for a failure of its own, or it would
		// be read again after every later success. A server that is gone again,
		// or still warming up, is a new outage.
		m2.outage, m2.healDue = outage || serverAway(m2.loadErr[healSec]), false
	} else if m2.healDue {
		m2.healDue, m2.outage = false, false
		cmd = tea.Batch(cmd, m2.heal())
	}
	// The spinner only animates while loading. Restart its tick loop once when a
	// load begins; the loop stops itself when loading ends (see spinner.TickMsg),
	// so the UI isn't redrawn forever by a hidden spinner.
	if m2.loading && !wasLoading && !m2.spinnerRunning {
		m2.spinnerRunning = true
		cmd = tea.Batch(cmd, m2.spinner.Tick)
	}
	return m2, tea.Batch(toastCmd, cmd)
}

func (m Model) dispatch(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseMotionMsg:
		return m.handleMotion(msg)
	case tea.MouseReleaseMsg:
		return m.handleRelease()
	case tea.MouseWheelMsg:
		return m.handleWheel(msg)
	case tea.MouseClickMsg:
		nm, cmd := m.handleClick(msg)
		// A click can move focus between query fields without a key press.
		if mm, ok := nm.(Model); ok && mm.section == secQuery && mm.editing {
			mm.refreshQuerySuggestions()
			return mm, cmd
		}
		return nm, cmd
	case tea.WindowSizeMsg:
		// bubbletea sends the initial size report at startup, before Init()
		// runs — that message also flips m.ready (which gates all
		// rendering), so snapping the entrance here unconditionally would
		// kill it before the first renderable frame. Only a genuine
		// mid-flight resize (m.ready already true) snaps it.
		if m.ready {
			m.clock.Jump("entrance", 0)
		}
		m.width, m.height = msg.Width, msg.Height
		m.graphHeld = false
		// The card pressed may be another one in the new layout.
		if m.drag != nil && m.drag.card != "" {
			m.drag = nil
		}
		m.toasts.SetWidth(msg.Width)
		m.closeSidebarOver() // gives the focus back before the mode changes
		m.sh.SetSidebarMode(m.savedSidebar())
		m.resize()
		m.ready = true
		m.leaveHiddenButton()
		return m, nil

	case tea.FocusMsg:
		// Repaint on regaining focus so the UI self-heals after the screen was
		// cleared from outside the program while we were in the background —
		// see the Ctrl+L handler in handleKey for the full explanation. Cheap:
		// focus changes are rare and this only marks the cell buffer dirty.
		return m, tea.ClearScreen

	case spinner.TickMsg:
		if !m.loading {
			// Nothing to animate — let the tick loop end so the UI can idle.
			m.spinnerRunning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case overviewDueMsg:
		return m, m.startOverviewLoad(msg)

	case overviewLoadedMsg:
		return m, m.receiveOverview(msg)

	case objectTuplesDueMsg:
		return m, m.startObjectTuplesLoad(msg)

	case objectTuplesLoadedMsg:
		m.receiveObjectTuples(msg)
		return m, nil

	case changeAgesDueMsg:
		// An earlier timer may have taken this one's place.
		if msg.at.Equal(m.changeAgesAt) {
			m.changeAgesTicking = false // playTransitions rebuilds and re-arms
		}
		return m, nil

	case undoExpiredMsg:
		if msg.until.Equal(m.undoUntil) {
			m.toasts.Drop(undoToast)
		}
		return m, nil

	case bootNoticeMsg:
		if msg.stays {
			cmd := m.pushHint(msg.text)
			return m, cmd
		}
		return m, m.toasts.Push(toast.Info, msg.text)

	case storesLoadedMsg:
		// A stores list from a connection that's since been replaced (a profile
		// switch or an edit to the active profile's connection, both of which
		// go through activateResolved) must be dropped — unlike every other load,
		// this one has no store id of its own to check, so it needs its own
		// generation or it could repopulate the list from the wrong server, or
		// even auto-select a store id that doesn't exist there.
		stale := staleGen(msg.gen, m.storesGen) || staleCancel(msg.err)
		m.endLoad()
		m.loadLanded(secStores, msg.gen)
		if stale {
			return m, nil
		}
		m.loadErr[secStores] = msg.err
		deletedOpen := m.deletedOpen
		m.deletedOpen = false
		if msg.err != nil {
			if isPermissionErr(msg.err) {
				// The server rejected listing stores for lack of permission
				// (401/403). The panel says so, and the toast is no red error:
				// the profile may well work with the store it names.
				//
				// A profile may use one store and have no right to list them, so with a
				// store chosen that refusal says nothing about the connection.
				if !isForbiddenErr(msg.err) || m.storeID == "" {
					m.heard(msg.err)
				}
				m.stores, m.storesLoaded = nil, false
				m.populateStores()
				m.status = "no permission to manage stores on this server"
				if isCredentialsErr(msg.err) {
					m.status = "the server did not accept your credentials"
				}
				if m.explained(msg.err) {
					m.toasts.Drop(loadToast)
					return m, nil
				}
				return m, m.toasts.PushKeyed(loadToast, toast.Warn, m.status)
			}
			return m, m.toastLoad("stores", msg.err)
		}
		m.heard(nil)
		m.stores, m.storesLoaded = msg.stores, true
		for _, s := range m.stores {
			if s.ID == m.storeID {
				m.storeName = s.Name
			}
		}
		m.applySandboxWorkspace()
		// A reload that healing or r from elsewhere asked for leaves the cursor
		// where it was.
		row, chosen := m.storesList.Selected()
		m.populateStores()
		if chosen && (m.healing[secStores] == msg.gen || m.retryStoresGen == msg.gen) {
			m.storesList.SelectID(row.ID)
		}
		// A store not listed is not gone for sure: a server may list only what a
		// token is allowed to see.
		if m.storeID != "" && !slices.ContainsFunc(m.stores, func(s openfga.Store) bool { return s.ID == m.storeID }) {
			return m, checkStoreCmd(m.ctx, m.client, m.storesGen, m.storeID)
		}
		// First run with nothing selected yet: adopt the first store (and persist
		// it) so the playground opens on a live store and the config records it.
		if m.storeID == "" && len(m.stores) > 0 && !m.storeInUse() && !m.storeGone {
			// Hoisted for the same reason as the Stores-section enter handler:
			// selectStore's mutations (including the reqCtx renewal) must be
			// sequenced before m is read as the return value.
			first := m.firstStore()
			cmd := m.selectStore(first)
			m.storesList.SelectID(first.ID)
			if deletedOpen {
				// A write goes to the open store from here on, so name it.
				m.toasts.Drop(storeDeletedToast)
				cmd = tea.Batch(cmd, m.wbStatus(toast.Success, "Store deleted, now on "+safeText(first.Name)))
			}
			return m, cmd
		}
		return m, nil

	case storeCheckedMsg:
		if staleGen(msg.gen, m.storesGen) || msg.storeID != m.storeID {
			return m, nil
		}
		// Only "no such store" closes it; any other answer leaves all in place.
		switch {
		case storeNotFound(msg.err):
			cmd := m.loseStore()
			return m, cmd
		case msg.err == nil:
			m.storeName = msg.name
		}
		return m, nil

	case modelLoadedMsg:
		// A stale response (superseded store switch, or a superseded model
		// request against the same store — e.g. two quick picks in the model
		// switcher) must still free its load slot; only the state it carries is
		// dropped.
		stale := staleStore(msg.storeID, m.storeID) || staleGen(msg.gen, m.modelGen) || staleCancel(msg.err)
		m.endLoad()
		m.loadLanded(secModel, msg.gen)
		if stale {
			return m, nil
		}
		m.toasts.Drop("model-load")
		if msg.err != nil {
			// A pinned model id the store doesn't have (e.g. the store was switched
			// via `ofga profiles set store` without clearing model_id, or a config
			// was hand-edited) must not strand the Model view claiming the store has
			// no model. Drop the stale pin and load the store's latest model once;
			// if that also fails the pin is already cleared, so this can't loop.
			if !m.modelLoaded && m.modelID != "" && strings.Contains(msg.err.Error(), "authorization_model_not_found") {
				m.modelID = ""
				m.beginLoad()
				m.modelGen++
				m.markLoading(secModel)
				return m, loadModelCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelGen)
			}
			if isNoModels(msg.err) {
				// A store without a model is a normal state, not a failure.
				m.heard(nil)
				m.loadErr[secModel] = nil
				m.graph, m.modelDSL, m.modelLoaded, m.graphStale = fga.Graph{}, "", true, false
				m.dropRelation()
				m.graphVP.SetContent(m.pinGraphHeader(style.Faint.Render("no model")))
				return m, nil
			}
			m.loadErr[secModel] = msg.err
			cmd := m.toastLoad("model", msg.err)
			// A load that asked for another version says which, and that the
			// screen did not move. r reads again what is on screen, so the toast
			// gives the server's words and offers no retry.
			if m.modelLoaded && msg.modelID != "" && msg.modelID != m.modelID {
				cmd = m.toastReason(loadToast, "open the "+versionName(msg.modelID)+"; the one before is still open", msg.err, m.failReason(msg.err))
			}
			// A version that is on screen stays there: the one that could
			// not be read has not replaced it. A store just found deleted is
			// closed, and has no model to miss.
			if !m.connLost && !m.modelLoaded && m.storeID != "" {
				m.graph, m.modelDSL, m.graphStale = fga.Graph{}, "", false
				m.dropRelation()
				m.graphVP.SetContent(m.pinGraphHeader(style.Faint.Render("no model: " + errStr(msg.err))))
			}
			return m, cmd
		}
		m.heard(nil)
		m.loadErr[secModel] = nil
		var reload tea.Cmd
		// A model picked before the first one landed is a switch too: the
		// assertions in flight may be for another.
		if msg.modelID != m.modelID && (m.modelID != "" || !msg.latest) {
			m.clearResourcePending()
			m.dropResultToasts()
			// The list just dropped is the one on screen, and entering the
			// section is what would otherwise load it.
			if m.section == secAssertions || m.editorOpen || msg.modelID == m.assertReread {
				m.beginLoad()
				m.assertLoadGen++
				reload = m.loadAssertions(msg.modelID)
			}
		}
		if msg.modelID != m.modelID || msg.dsl != m.modelDSL {
			if m.unwritten() > 0 {
				reload = tea.Batch(reload, m.wbStatus(toast.Warn, "The model changed, so the accepted rewrites were dropped."))
			}
			m.stopOptimizer()
		}
		if msg.modelID != m.modelID {
			m.dropPath()
			m.cancelWhy()
		}
		// A reload that moved on says so: the ID in the header is easy to miss.
		if msg.gen == m.modelReloadGen && msg.latest && m.modelID != "" && msg.modelID != m.modelID {
			note := "Opened a newer model version."
			if u, err := ulid.ParseStrict(msg.modelID); err == nil {
				note = "Opened a newer model version, written " + localStamp(u.Timestamp()) + "."
			}
			reload = tea.Batch(reload, m.toasts.Push(toast.Info, note))
		}
		m.modelID = msg.modelID
		// ReadLatest flags it directly; a picked model is latest only if it is
		// the newest in the (already loaded) models list.
		m.modelIsLatest = msg.latest || (!msg.older && len(m.models) > 0 && msg.modelID == m.models[0].ID)
		m.modelIsOlder = msg.older
		m.modelFollows = m.modelIsLatest
		m.graph = msg.graph
		m.modelDSL = msg.dsl
		m.modelLoaded = true
		m.staleGraph()
		// The query form's placeholders come from the model.
		m.rebuildQueryFormKeeping()
		// A failed persist must never be reported as a clean success — see
		// persistStore's doc comment for why this can't just be overwritten a
		// moment later.
		if err := m.persistModel(); err != nil {
			return m, tea.Batch(reload, m.choiceNotSaved(err))
		}
		return m, reload

	case graphLaidMsg:
		m.graphLaid(msg)
		return m, nil

	case graphWaitMsg:
		m.noteLayout(msg)
		return m, nil

	case optBenchMsg:
		m.handleOptBench(msg)
		return m, nil

	case editorDiagMsg:
		// Only the latest revision parses, once: a tick for a buffer that has
		// since changed again is superseded by the tick that change scheduled,
		// and every key pressed while a revision waits schedules another tick
		// for it, which must not start a second parse.
		if !m.editorOpen || msg.rev != m.editor.Revision() || msg.rev == m.editorDiagRev {
			return m, nil
		}
		m.editorDiagRev = msg.rev
		v := m.editor.Value()
		if v == m.lastEditorDSL {
			return m, nil
		}
		// Parse off the event loop: on a large model it takes long enough
		// that a key pressed meanwhile would visibly wait for it.
		return m, func() tea.Msg {
			return editorDiagsMsg{rev: msg.rev, dsl: v, diags: fga.ModelDiagnostics(v)}
		}

	case editorDiagsMsg:
		// Results for a buffer that has changed since are dropped; that
		// change scheduled its own parse.
		if m.editorOpen && msg.rev == m.editor.Revision() {
			m.lastEditorDSL, m.editorDiags = msg.dsl, msg.diags
			// An error line appearing or going changes the rows left for
			// the buffer.
			m.reflowEditorScroll()
		}
		return m, nil
	case modelAppliedMsg:
		m.endLoad()
		if msg.err == nil && msg.origin.server == m.apiURL {
			m.dropOverview(msg.origin.storeID)
		}
		left := m.staleMutation(msg.origin, m.modelApplyGen)
		m.writeEnded(&m.modelApplying, left)
		if left {
			// A copy that was asked for is answered for wherever it was.
			if msg.copy != nil {
				said, failed := appliedWords(msg)
				level := toast.Success
				if failed {
					level = toast.Error
				}
				return m, m.toasts.Push(level, said+m.inStore(msg.origin))
			}
			// A failure is said wherever the person is now: nothing else will.
			// A success over a connection that was left needs no words.
			switch {
			case msg.err != nil:
				said := "could not apply the model" + m.inStore(msg.origin) + ": " + m.lateReason(msg.origin, msg.err)
				if msg.sent != "" && msg.optimized == 0 {
					said = strings.TrimRight(said, ".") + ". " + m.keepLate(msg)
				}
				return m, m.toasts.Push(toast.Error, said)
			case m.ownLate(msg.origin):
				return m, m.toasts.Push(toast.Success, "wrote a new version of the model"+m.inStore(msg.origin))
			}
			return m, nil
		}
		m.mutationStatus = ""
		// A question about the write alone has nothing left to ask.
		if m.confirm != nil && m.confirm.writing {
			m.confirm = nil
		}
		// A question about the edits may stand over the write that just ended.
		if q := m.confirm; q != nil && q.edits && msg.err != nil {
			q.detail = editsNotApplied
			// The optimizer's write sent none of the edits.
			if msg.optimized == 0 && strings.Contains(m.writeError(msg.err, ""), writeUnsure) {
				q.detail = writeUnsure
			}
		}
		said := ""
		if msg.err != nil {
			said = strings.ReplaceAll(m.writeError(msg.err, m.writeReason(msg.err)), ".\n\n", ". ")
		}
		if msg.err != nil && msg.optimized > 0 {
			// An optimizer write: report in its dialog, leaving the DSL editor alone.
			m.heard(msg.err)
			// Writing again could make a second version.
			m.opt.writeErr = said
			m.offerAssertions()
			if m.opt.dialog {
				return m, nil
			}
			return m, m.toasts.Push(toast.Error, "Could not write the optimized model: "+m.opt.writeErr)
		}
		if msg.err != nil {
			m.heard(msg.err)
			m.editorErr, m.editorErrRev = said, m.editor.Revision()
			// While the editor is open the footer already shows this error; a
			// toast would duplicate it. Toast only when the error would otherwise
			// be invisible (editor closed).
			if m.editorOpen {
				return m, nil
			}
			return m, m.toasts.Push(toast.Error, m.keepUnapplied())
		}
		m.heard(nil)
		// Known now, whether or not the reload below gets through.
		m.modelIsLatest, m.modelIsOlder = false, true
		m.modelFollows = true // to the version just written
		if msg.optimized == 0 && m.editor.Revision() == m.editorApplyRev {
			m.editorOpen = false // else something was typed since, and was not sent
			if m.confirm != nil && m.confirm.edits {
				m.confirm = nil // there are none left to lose
			}
		}
		said, failed := appliedWords(msg)
		level := toast.Success
		if failed {
			level = toast.Error
		}
		// The new version's set is read when it opens, so that the next write
		// knows what it would leave behind.
		if msg.behind > 0 {
			m.assertReread = msg.modelID
		}
		if msg.optimized > 0 {
			m.stopOptimizer()
			// What became of the assertions is the more pressing news.
			if msg.behind == 0 {
				said = fmt.Sprintf("wrote model %s · %s", short(msg.modelID), benchfmt.Plural(msg.optimized, "rewrite"))
			}
		}
		m.status = said
		// A fresh reload of the just-applied model follows; begin its slot and
		// bump modelGen so a slow in-flight model load from before the apply
		// can't clobber it.
		m.beginLoad()
		m.modelGen++
		m.markLoading(secModel)
		if msg.optimized == 0 || msg.behind > 0 {
			// The ID is what a client pins.
			if strings.HasSuffix(said, ".") {
				said += " New version " + short(msg.modelID)
			} else {
				said += " · " + short(msg.modelID)
			}
		}
		return m, tea.Batch(m.toasts.Push(level, said), loadModelCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelGen))

	case newestModelMsg:
		return m.takeNewest(msg)

	case modelsListedMsg:
		// A rapid close/reopen of the model switcher can have two list loads in
		// flight against the same store; only storeID was checked here before,
		// so the older of the two could win a race and show a stale list.
		stale := staleStore(msg.storeID, m.storeID) || staleGen(msg.gen, m.modelsGen) || staleCancel(msg.err)
		m.endLoad()
		if stale {
			return m, nil // a load from a store we've since switched away from, or superseded by a newer list open
		}
		if msg.err != nil {
			m.modelsFailed = true
			return m, m.toastLoad("models", msg.err)
		}
		m.heard(nil)
		m.models, m.modelsCapped, m.modelBefore, m.modelsFailed = msg.models, msg.capped, msg.before, false
		m.versionDiffs = map[string]versionDiff{}
		// A model written since the list was asked for is not in it.
		if i := slices.IndexFunc(m.models, func(a openfga.AuthorizationModel) bool { return a.ID == m.modelID }); i >= 0 {
			m.modelIsLatest = i == 0
		} else if m.modelsCapped && len(m.models) > 0 && m.modelID < m.models[len(m.models)-1].ID {
			// Older than all of a cut list. IDs sort by the time written, so
			// one written since the list was asked for is not caught.
			m.modelIsLatest = false
		}
		m.populateModels()
		return m, nil

	case tuplesLoadedMsg:
		stale := staleStore(msg.storeID, m.storeID) || staleGen(msg.gen, m.tuplesGen) || staleCancel(msg.err)
		m.endLoad()
		m.loadLanded(secTuples, msg.gen)
		if stale {
			return m, nil // a load from a store we've since switched away from, or superseded by a newer reload
		}
		m.loadErr[secTuples] = msg.err
		if msg.err != nil {
			// The applied filter stays put: it describes the rows still on screen,
			// which this failed load did not replace, so adopting a rejected filter
			// would leave the header claiming they were filtered. Back out of it for
			// later reloads, or a filter the server refuses once would go on failing
			// every r and every write reload with no sign of why. The draft keeps the
			// user's text, so f offers it back for a fix.
			m.tupleFilters.reject(!isConnErr(msg.err) && !cutShort(msg.err), errStr(msg.err))
			return m, m.toastLoad("tuples", msg.err)
		}
		m.heard(nil)
		// The header breadcrumb and the count noun are the only other signs, and
		// the header truncates on a narrow pane — so say it out loud, both ways.
		var note string
		switch {
		case m.tupleFilters.applied.Active() && !msg.filter.Active():
			note = "cleared the filter"
		case msg.filter.Active() && msg.filter != m.tupleFilters.applied:
			note = "filtering on " + tupleFilterFields(msg.filter)
		}
		m.tuples, m.tuplesLoaded = msg.tuples, true
		m.tuplesCapped = msg.capped
		m.tupleFilters.confirm(msg.filter)
		before := m.status
		m.populateTuples()
		// A single load can both adopt a new filter and consume a pending write
		// selection. If populateTuples had something to say about the write, it
		// outranks the filter note — the user can see the filter in the header.
		if note != "" && m.status == before {
			m.status = note
			return m, m.toasts.Push(toast.Info, m.status)
		}
		if m.status != before {
			return m, m.toasts.Push(toast.Warn, m.status)
		}
		return m, nil

	case changesLoadedMsg:
		stale := staleStore(msg.storeID, m.storeID) || staleGen(msg.gen, m.changesGen) || staleCancel(msg.err)
		m.endLoad()
		// Ahead of the stale check: a cancelled search is over too.
		if msg.gen == m.changesGen {
			m.changesLoading = 0
		}
		if stale {
			return m, nil // a load from a store we've since switched away from, or superseded by a newer reload
		}
		m.loadErr[secChanges] = msg.err
		if msg.err != nil {
			// Rows kept over a write are old: the next visit reads them.
			m.changesStale = true
			return m, m.toastLoad("changes", msg.err)
		}
		m.heard(nil)
		at := m.changeAt(msg.feed.changes)
		m.changes, m.changesLoaded = msg.feed.changes, true
		m.changesKind = msg.feed.kind
		m.populateChanges()
		m.selectChange(at)
		return m, nil

	case assertionsLoadedMsg:
		// The load may have started before any model was loaded (modelID == ""
		// at dispatch), resolved "latest" internally, and landed after the user
		// switched to a specific different model — that resolved identity is no
		// longer current, so it's compared against the active model when one is
		// known (an unknown m.modelID means nothing to compare against yet, so
		// the resolved latest is accepted).
		stale := staleStore(msg.storeID, m.storeID) || staleGen(msg.gen, m.assertLoadGen) ||
			staleModelKnown(msg.modelID, m.modelID) || staleCancel(msg.err)
		m.endLoad()
		m.loadLanded(secAssertions, msg.gen)
		if stale {
			return m, nil // a load from a store/model we've since switched away from, or superseded by a newer reload
		}
		// The reload that follows a write keeps what keepVerdicts kept.
		var old []openfga.Assertion
		var results []assertResult
		if msg.gen == m.verdictsGen && msg.modelID == m.assertModelID {
			old, results = m.assertions, m.assertResults
		}
		m.assertModelID = msg.modelID
		if msg.err != nil {
			if isNoModels(msg.err) {
				m.heard(nil)
				m.loadErr[secAssertions] = nil
				m.setAssertions(nil)
				m.assertionsLoaded = true
				return m, nil
			}
			m.loadErr[secAssertions] = msg.err
			cmd := m.toastLoad("assertions", msg.err)
			if !m.connLost {
				m.setAssertions(nil)
				m.assertionsLoaded = false
			}
			return m, cmd
		}
		m.heard(nil)
		m.loadErr[secAssertions] = nil
		m.assertionsLoaded = true
		dropped := m.setAssertions(inWrittenOrder(msg.assertions, m.assertOrder))
		m.offerAssertions()
		m.assertOrder = m.assertions
		m.assertResults = keepVerdicts(old, results, m.assertions)
		m.assertSummary = ""
		m.populateAssertions()
		m.resize()
		return m, tea.Batch(dropped, m.askPreviousAssertions())

	case previousAssertionsMsg:
		if msg.key == m.prevKey {
			m.prevSet, m.prevNoneFit = msg.set, msg.noneFit
		}
		return m, nil

	case assertTestMsg:
		// assertModelID is the primary comparator (the model the assertions
		// list itself was loaded against), but it only updates when that list
		// reloads — if the user switches the *active* model (m.modelID) after
		// starting this run but before Assertions reloads, assertModelID would
		// still match and wrongly accept a now-stale result. staleModelKnown
		// catches that by also checking against m.modelID when it's known.
		stale := staleStore(msg.storeID, m.storeID) || staleModel(msg.modelID, m.assertModelID) ||
			staleModelKnown(msg.modelID, m.modelID) || staleGen(msg.gen, m.assertGen) || staleCancel(msg.err)
		m.endLoad()
		m.endAssertRun(msg.gen)
		if stale {
			return m, nil // superseded by a newer assertion run against the same store
		}
		if msg.err != nil {
			// The run stopped: its answers stand, and the earlier verdicts of
			// the rest are out of date.
			m.assertResults, m.assertSummary = make([]assertResult, len(m.assertions)), ""
			copy(m.assertResults, msg.results)
			m.populateAssertions()
			m.resize()
			return m, m.toastErr("test the assertions", msg.err)
		}
		var failed error
		broken := 0
		for _, r := range msg.results {
			if r.errored {
				broken++
				failed = r.err
			}
		}
		m.heard(failed)
		m.assertResults = msg.results
		m.assertSummary = strconv.Itoa(msg.passed) + "/" + strconv.Itoa(msg.total) + " passed"
		if broken > 0 {
			m.assertSummary = fmt.Sprintf("%d of %d passed, %d could not run", msg.passed, msg.total, broken)
		}
		m.populateAssertions()
		m.resize()
		m.selectFirstFailure()
		m.status = m.assertSummary
		level := toast.Success
		if msg.passed < msg.total {
			// Some assertions failed — surface it as an error toast, not a green
			// success, mirroring the CLI's non-zero exit on assertion failure.
			level = toast.Error
		}
		return m, m.toasts.PushKeyed("assertions-result", level, m.status)

	case assertOneMsg:
		// Same rationale as assertTestMsg: check both assertModelID and the
		// active model, since the latter can change before the former catches
		// up on the next Assertions reload.
		stale := staleStore(msg.storeID, m.storeID) || staleModel(msg.modelID, m.assertModelID) ||
			staleModelKnown(msg.modelID, m.modelID) || staleGen(msg.gen, m.assertGen) || staleCancel(msg.err)
		m.endLoad()
		m.endAssertRun(msg.gen)
		if stale {
			return m, nil // superseded by a newer assertion run against the same store
		}
		if msg.err != nil {
			// Its earlier verdict is out of date; the others still stand.
			if len(m.assertResults) != len(m.assertions) {
				m.assertResults = make([]assertResult, len(m.assertions))
			}
			if msg.idx < len(m.assertResults) {
				m.assertResults[msg.idx] = assertResult{errored: true, err: msg.err}
				m.populateAssertions()
				m.resize()
			}
			return m, m.toastErr("test the assertion", msg.err)
		}
		m.heard(nil)
		if len(m.assertResults) != len(m.assertions) {
			m.assertResults = make([]assertResult, len(m.assertions))
		}
		if msg.idx < len(m.assertResults) {
			m.assertResults[msg.idx] = msg.result
		}
		// Only a `w` run (assertExplain) feeds the Query panel's result, so the
		// tree header reflects the real Check; an inline enter run must leave the
		// Tuple Queries result alone.
		if m.assertExplain {
			m.assertExplain = false
			m.answersDropped = false
			if m.qmode != 0 {
				// The user left check mode before the verdict landed: it
				// belongs to check mode's slot, not the mode on screen.
				k := &m.modeKept[0]
				k.res.ok, k.res.ms, k.res.badge, k.has = msg.result.got, msg.result.ms, true, true
			} else {
				m.result.ok, m.result.ms = msg.result.got, msg.result.ms
				m.result.badge = true
				m.hasResult = true
			}
		}
		m.populateAssertions()
		m.resize()
		m.status = assertResultWord(msg.result)
		return m, nil

	case assertionsWrittenMsg:
		m.endLoad()
		left := m.staleMutation(msg.origin, m.assertionWriteGen)
		m.writeEnded(&m.assertionsWriting, left)
		if left {
			cmd := m.lateAssertionWrite(msg.origin, msg.err)
			return m, cmd
		}
		m.mutationStatus = ""
		draft := m.assertDraft
		m.assertDraft = nil
		if msg.err == nil {
			m.toasts.Drop("assertions-result") // the result described the set before this edit
		}
		var gone tea.Cmd
		if errors.Is(msg.err, errEditGone) || errors.Is(msg.err, errDeleteGone) {
			// The server answered; show the set it holds now.
			m.beginLoad()
			m.assertLoadGen++
			m.verdictsGen = m.assertLoadGen
			gone = m.loadAssertions(msg.modelID)
		}
		if msg.err != nil {
			// Surface the API error as a centered modal (dismissed with
			// enter/esc), not in the footer.
			if gone == nil {
				m.heard(msg.err)
				m.offerAssertions()
			}
			m.status = ""
			said := m.writeReason(msg.err)
			if msg.copying {
				said = copyFailedWords(msg.err)
			}
			if m.canReopenForm(secAssertions, draft) {
				dw, _ := m.sh.WideDialogSize()
				m.form = buildWriteAssertionForm(dw, m.graph)
				m.formKind = formWriteAssertion
				m.assertEditing, m.assertAsNew = m.assertDraftOf, m.assertDraftAsNew
				if errors.Is(msg.err, errEditGone) {
					// The entry it was editing is gone: the next save adds it.
					m.assertAsNew = true
					said += " " + saveAsNew
				}
				m.fitForm()
				m.form.SetValues(draft)
				m.form.MarkDirty()
				syncAssertionContext(m.form)
				m.form.Resume()
				m.setFormErr(m.writeError(msg.err, said))
				return m, tea.Batch(m.form.Init(), gone)
			}
			if m.filterTyping() {
				if msg.copying && !storeNotFound(msg.err) { // the dialog's words, in a toast
					return m, tea.Batch(m.toasts.Push(toast.Error, said), gone)
				}
				return m, tea.Batch(m.toastWriteErr("save the assertions", msg.err), gone) // a dialog would take the filter's keys
			}
			if !msg.copying { // whose words say it already
				said = m.writeError(msg.err, said)
			}
			m.setFormErr(said)
			return m, gone
		}
		m.heard(nil)
		// The verdicts of the entries this write leaves alone still hold.
		old, results := m.assertions, m.assertResults
		if msg.modelID != m.assertModelID {
			results = nil
		}
		// What was written is the list from here on: another edit made before the
		// reload lands builds on it, and would otherwise undo this one.
		if msg.added != nil {
			m.assertOrderNext = addedInOrder(msg.added, m.assertOrder)
			m.assertModelID, m.assertionsLoaded = msg.modelID, true
			m.loadErr[secAssertions] = nil
		}
		if msg.changed {
			// What the server holds now, others' entries included.
			m.assertOrderNext = inWrittenOrder(msg.set, m.assertOrderNext)
		}
		dropped := m.setAssertions(m.assertOrderNext)
		m.assertOrder = m.assertOrderNext
		m.assertResults, m.assertSummary = keepVerdicts(old, results, m.assertions), ""
		m.offerAssertions()
		m.populateAssertions()
		m.status = "Assertion saved"
		if msg.deleted {
			m.status = "Assertion deleted"
		}
		level := toast.Success
		if msg.copying {
			m.status = copiedWords(msg.copied, msg.dropped, msg.kept)
			if msg.copied == 0 || msg.dropped > 0 || msg.kept > 0 {
				level = toast.Warn
			}
		}
		// Reload to confirm the write.
		m.beginLoad()
		m.assertLoadGen++
		m.verdictsGen = m.assertLoadGen
		reload := m.loadAssertions(msg.modelID)
		return m, tea.Batch(m.toasts.Push(level, m.status), dropped, reload)

	case assertionSavedMsg:
		m.endLoad()
		origin := msg.origin
		var sent *saveDraft
		if m.saveSent != nil && m.saveSent.gen == origin.gen {
			sent = m.saveSent
			origin.modelID = sent.openModel
			if msg.err == nil {
				m.saveSent = nil
			}
		}
		left := m.staleMutation(origin, m.assertionWriteGen)
		m.writeEnded(&m.assertionsWriting, left)
		if left {
			if msg.same || (msg.opposite && msg.err == nil) {
				return m, nil // nothing was written
			}
			cmd := m.lateAssertionWrite(msg.origin, msg.err)
			return m, cmd
		}
		m.mutationStatus = ""
		if msg.err != nil {
			if sent != nil {
				m.heard(msg.err)
				if cmd, ok := m.reopenSaveAssertion(*sent, msg.err); ok {
					return m, cmd
				}
			}
			return m, m.toastWriteErr("save the assertion", msg.err)
		}
		m.heard(nil)
		if msg.same {
			m.status = "already saved as an assertion"
			return m, m.toasts.Push(toast.Info, m.status)
		}
		expects := func(allowed bool) string {
			if allowed {
				return "allowed"
			}
			return "denied"
		}
		level := toast.Success
		m.status = "saved as an assertion: expects " + expects(msg.asked.Expectation)
		if msg.opposite {
			level = toast.Error
			m.status = "an assertion for this check expects " + expects(!msg.asked.Expectation) + "; change it in Assertions"
		}
		cmd := m.toasts.Push(level, m.status)
		// An answer without a model was saved to the latest, which may not be
		// the one whose assertions are on screen.
		if m.modelID != "" && msg.modelID != m.modelID {
			return m, cmd
		}
		k := msg.asked.TupleKey
		m.pendingAssertionSelect = safeText(k.User) + " " + safeText(k.Relation) + " " + safeText(k.Object)
		if !msg.opposite {
			m.toasts.Drop("assertions-result") // the result described the set before this one
			// What was written is the list from here on, as after any write.
			cmd = tea.Batch(cmd, m.setAssertions(addedInOrder(msg.assertions, m.assertOrder)))
			m.assertOrder, m.assertModelID, m.assertionsLoaded = m.assertions, msg.modelID, true
			m.assertResults, m.assertSummary = nil, ""
			m.populateAssertions()
		}
		// Reload, so that Assertions has the row.
		m.beginLoad()
		m.assertLoadGen++
		reload := m.loadAssertions(msg.modelID)
		return m, tea.Batch(cmd, reload)

	case resolutionMsg:
		// resolutionMsg is dispatched with either m.modelID (Tuple
		// Queries) or m.assertModelID (Assertions), so its own
		// modelID field is the primary comparator via staleGen's per-store/gen
		// scoping; staleModelKnown additionally rejects it if the *active*
		// model has since changed to something else, catching a race where the
		// user switches models before this resolution lands.
		stale := staleStore(msg.storeID, m.storeID) || staleGen(msg.gen, m.resGen) ||
			staleModelKnown(msg.modelID, m.modelID) || staleCancel(msg.err)
		m.endLoad()
		if stale {
			return m, nil // superseded by a newer resolution request against the same store
		}
		if msg.err != nil {
			if m.resTyped && m.section == secQuery && m.focus == shell.FocusPanel {
				m.enterQueryEdit()
			}
			return m, m.toastErr("resolve the check", msg.err)
		}
		m.heard(nil)
		// Asked from a field and still there, with the question unchanged.
		if m.resTyped && m.typingInQuery() && m.answerShown() {
			m.editing = false
			m.qform.Blur()
		}
		if m.qmode != 0 || m.section != secQuery || m.editing {
			// The user left check mode, the section or went back to typing
			// before the tree landed: keep it for check mode rather than
			// opening it over what is on screen. It opens when they return
			// to the panel (showParkedTree).
			m.modeKept[0].tree, m.modeKept[0].cut = msg.root, msg.cut
			return m, nil
		}
		m.openRes(msg.root, msg.cut)
		return m, nil

	case storeCreatedMsg:
		m.endLoad()
		left := m.staleMutation(msg.origin, m.storeCreateGen)
		m.writeEnded(&m.storeCreating, left)
		if left {
			return m, m.lateStoreWrite("create", msg.origin, msg.err)
		}
		m.mutationStatus = ""
		draft := m.storeDraft
		m.storeDraft = nil
		if msg.err != nil {
			if m.canReopenForm(m.storeDraftSection, draft) {
				m.heard(msg.err)
				m.status = ""
				m.form = buildCreateStoreForm(m.formWidth(formCreateStore))
				m.formKind = formCreateStore
				m.fitForm()
				m.form.SetValues(draft)
				m.form.MarkDirty()
				m.form.Resume()
				m.setFormErr(m.writeError(msg.err, errStr(msg.err)))
				return m, m.form.Init()
			}
			return m, m.toastWriteErr("create the store", msg.err)
		}
		m.heard(nil)
		m.status = "created store " + msg.store.Name
		// selectStore begins its own 4 loads; the stores-list refresh below is a
		// fifth, independent load and needs its own begin. Bump storesGen too:
		// it's an independent dispatch from any other in-flight stores refresh
		// (e.g. a manual reload started just before this create completed), so
		// the older of the two must not be allowed to win.
		m.beginLoad()
		m.storesGen++
		m.markLoading(secStores)
		inUse := m.storeInUse()
		if inUse {
			m.status += "; open it in Stores"
		}
		said := m.toasts.Push(toast.Success, m.status)
		if inUse {
			return m, tea.Batch(said, loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen))
		}
		// Sequenced explicitly: selectStore mutates m through a pointer (renewing
		// reqCtx among other things), and Go orders only the function calls in an
		// expression, not the plain read of m among them. Statements make the
		// dependency unambiguous — m must be read after every mutation.
		selectCmd := m.selectStore(msg.store)
		cmds := tea.Batch(said, selectCmd, loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen))
		return m, cmds

	case storeDeletedMsg:
		m.endLoad()
		// The ephemeral profile's remembered store must forget a store that is
		// gone — even when this message is otherwise stale because the user
		// switched profile while the delete was in flight — or switching back
		// would point every store-scoped request at the deleted store.
		if msg.err == nil && m.ephemeralProfile != "" && msg.origin.profile == m.ephemeralProfile && msg.id == m.ephemeralStoreID {
			m.ephemeralStoreID, m.ephemeralModelID = "", ""
			m.refreshProfileRows()
		}
		left := m.staleMutation(msg.origin, m.storeDeleteGen)
		m.writeEnded(&m.storeDeleting, left)
		if left {
			return m, m.lateStoreWrite("delete", msg.origin, msg.err)
		}
		m.mutationStatus = ""
		if msg.err != nil {
			return m, m.toastWriteErr("delete the store", msg.err)
		}
		m.heard(nil)
		m.status = "store deleted"
		cmds := []tea.Cmd{m.toasts.PushAction(storeDeletedToast, toast.Success, m.status, "")}
		// If the active store was deleted, clear it (a reload then auto-selects
		// the first remaining store, or leaves the playground store-less).
		if msg.id == m.storeID {
			m.deletedOpen = true
			// What was asked about, or listed to pick from, went with it. A typed ID
			// that is not this store's asks about another one, still there.
			if q := m.confirm; q != nil && (q.require == "" || q.require == msg.id) {
				m.confirm = nil
			}
			cmds = append(cmds, m.closeStore())
			// The store itself is genuinely gone (the delete API call already
			// succeeded) regardless of whether clearing its id from the saved
			// profile succeeds, so this failure is additive — a separate error
			// toast alongside the "store deleted" success already queued above,
			// not a replacement of it (configSaveErrCmd would overwrite m.status,
			// which must keep reporting the delete's own genuine success).
			if err := m.persistStore(); err != nil {
				cmds = append(cmds, m.toasts.Push(toast.Error, "Could not save the config: "+err.Error()))
			}
			m.refreshProfileRows()
		}
		m.beginLoad()
		// Bump storesGen: this refresh must not lose a race to (or win one
		// against) another in-flight stores dispatch out of order.
		m.storesGen++
		m.markLoading(secStores)
		cmds = append(cmds, loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen))
		return m, tea.Batch(cmds...)

	case tupleWrittenMsg:
		m.endLoad()
		// Another server's store may have the same ID.
		if msg.err == nil && msg.origin.server == m.apiURL {
			m.dropOverview(msg.origin.storeID)
			// The tuples changed even when the reply is otherwise out of date, as
			// after a model switch.
			if msg.origin.storeID == m.storeID {
				m.dropAnswers()
			}
		}
		left := m.staleMutation(msg.origin, m.tupleMutationGen)
		m.writeEnded(&m.tupleMutating, left)
		if left {
			cmd := m.lateTupleWrite(msg)
			return m, cmd
		}
		m.mutationStatus = ""
		draft := m.tupleDraft
		m.tupleDraft = nil
		undo := !msg.deleted && draft == nil
		if msg.err != nil {
			m.pendingTupleSelect = ""
			if undo && !worthRetrying(msg.err) {
				m.forgetDelete()
			}
			// The list is not what the store holds: say how, and read it again.
			if said := refusedAsStale(msg, undo); said != "" {
				m.heard(msg.err)
				m.status = ""
				m.dropOverview(msg.origin.storeID)
				m.dropAnswers()
				cmd := tea.Batch(m.toasts.Push(toast.Error, said), m.reloadAfterWrite(0))
				return m, cmd
			}
			if draft != nil && !msg.deleted && m.canReopenForm(m.tupleDraftSection, draft) {
				dw, _ := m.sh.WideDialogSize()
				m.form = buildWriteTupleForm(dw, m.graph)
				m.formKind = formWriteTuple
				m.heard(msg.err)
				m.fitForm()
				m.form.SetValues(draft)
				m.form.MarkDirty()
				m.form.Resume()
				m.setFormErr(m.writeError(msg.err, tupleWriteErrStr(msg.err, draft)))
				m.status = ""
				return m, m.form.Init()
			}
			label := "write the tuple"
			if msg.deleted {
				label = "delete the tuple"
			}
			return m, m.toastWriteErr(label, msg.err)
		}
		m.heard(nil)
		m.status = "tuple written"
		switch {
		case msg.deleted:
			m.status = "tuple deleted"
		case undo:
			m.status = "tuple restored"
		}
		said := m.toasts.Push(toast.Success, m.status)
		switch {
		case msg.deleted:
			said = m.offerUndo(msg.key, m.status)
		case undo:
			m.forgetDelete()
		case draft != nil:
			said = m.offerAnother(msg.key, m.status)
		}
		cmd := tea.Batch(
			said,
			m.reloadAfterWrite(1),
		)
		if draft != nil && !msg.deleted {
			cmd = tea.Batch(cmd, m.askAgain())
		}
		return m, cmd

	case queryResultMsg:
		stale := staleStore(msg.storeID, m.storeID) || staleModel(msg.modelID, m.modelID) ||
			staleGen(msg.gen, m.queryGen) || staleCancel(msg.err)
		m.endLoad()
		if stale {
			return m, nil // superseded by a newer query submission or rerun
		}
		m.queryPendingGen = 0
		m.answersDropped = false
		if msg.err != nil && msg.mode != "" {
			m.noteUnanswered(msg.mode)
		}
		// An error from before sending, such as a refused token, has none.
		msg.logged = msg.gen != 0 && m.recorder != nil && m.recorder.Tagged(msg.gen)
		// Before the result is stored, so it is stored as being searched.
		pathCmd := m.startPath(&msg)
		parked := false
		if cur := queryModes[m.qmode]; msg.mode != "" && msg.mode != cur {
			// The user moved to another mode while this ran: keep the result for
			// its own mode and leave what the current mode shows alone.
			m.modeKept[queryModeIndex(msg.mode)] = keptResult{res: msg, has: true}
			parked = true
			if msg.mode == "check" {
				m.cancelWhy() // it asks about the answer just replaced
			}
		} else {
			m.hasResult = true
			m.setResult(msg)
			// A fresh result invalidates any open resolution tree.
			m.showRes = false
			m.resFromAssert = false
			m.resTree, m.resCut = nil, false
			if m.qmode == 0 {
				m.cancelWhy() // it asks about the answer just replaced
				m.modeKept[0].tree, m.modeKept[0].cut = nil, false
			}
		}
		if msg.err != nil {
			// An error inside a reply that came back fine says nothing against
			// the server.
			if len(msg.unchecked) > 0 {
				m.heard(nil)
			} else {
				m.heard(msg.err)
			}
			// The panel body shows the full error persistently (until the next
			// query); no transient toast, so every query error looks the same.
			m.status = "query failed"
			if parked {
				m.status = strings.ReplaceAll(msg.mode, "-", " ") + " failed"
			}
			if (parked || m.section != secQuery) && !isConnErr(msg.err) { // no panel is showing the error
				where := "Queries"
				if parked && m.section == secQuery {
					where = "The " + msg.mode + " tab"
				}
				said := strings.ReplaceAll(msg.mode, "-", " ") + " failed. " + where + " shows why."
				return m, m.toasts.PushKeyed("query-result", toast.Error, said)
			}
			return m, nil
		}
		m.heard(nil)
		m.status = "query complete"
		if parked {
			m.status = strings.ReplaceAll(msg.mode, "-", " ") + " complete"
		}
		cmds := []tea.Cmd{pathCmd}
		if parked || m.section != secQuery { // else the answer is on screen
			toastText := m.status
			if msg.badge && !parked {
				toastText += ": DENIED"
				if msg.ok {
					toastText = m.status + ": ALLOWED"
				}
			}
			cmds = append(cmds, m.toasts.PushKeyed("query-result", toast.Success, toastText))
		}
		// Record every query — check, list-objects and list-users — so all of
		// them are rerunnable from the h picker and the Recent rows.
		m.pushHistory(histEntry{mode: msg.mode, vals: msg.vals, ok: msg.ok, found: foundIn(msg), ms: msg.ms, qctx: msg.qctx})
		// A check asked from a list is asked for its why.
		if m.walk != nil && msg.gen == m.walk.gen && m.section == secQuery && !m.editing {
			m.beginLoad()
			cmds = append(cmds, m.startWhy(m.modelID, msg.vals[0], msg.vals[1], msg.vals[2], msg.qctx))
		}
		return m, tea.Batch(cmds...)

	case pathFoundMsg:
		return m, m.receivePath(msg)

	case testsRanMsg:
		m.endLoad()
		if msg.gen != m.wb.runGen {
			return m, nil // its workspace was swapped out mid-run
		}
		m.wb.running = false
		if msg.err != nil {
			m.forgetSelect()
			m.wb.selectFailed = false // a later run keeps the selection
			m.status = "Could not run the tests: " + errStr(msg.err)
			// The previous run's coverage is now stale; force the view off and
			// reset its scroll so a failure doesn't keep rendering an old report.
			m.wb.showCoverage = false
			m.wb.covScroll = 0
			m.clock.Play(testRevealID, 0) // ends a reveal still running
			// Results of files that can no longer be read say nothing.
			m.keepTestSelected(func() { m.wb.results = nil })
			m.wb.coverage, m.wb.coverageErr, m.wb.savedPath = nil, "", ""
			m.snapReveal()
			return m, m.toasts.PushKeyed("tests-result", toast.Error, m.status)
		}
		m.toasts.Drop("tests-result") // a finished run supersedes the last failure
		var again string              // read off the old results, before they go
		if msg.gen == m.wb.againGen {
			again = m.ranAgain(msg.results)
		}
		m.keepTestSelected(func() {
			if msg.ws != nil {
				m.wb.workspace, m.wb.files = msg.ws, msg.ws.TestFiles
			}
			m.wb.results = msg.results.Tests
		})
		m.rememberSandboxWorkspace()
		m.wb.coverage = msg.results.Coverage
		m.wb.coverageErr = msg.results.CoverageError
		m.wb.ranModel = msg.model
		m.wb.covOf = filteredFile(m.wb.workspace, m.wb.files, msg.filter)
		m.wb.showCoverage = m.wb.showCoverage && m.wb.coverage != nil
		m.status = strconv.Itoa(msg.results.Summary.Passed) + "/" + strconv.Itoa(msg.results.Summary.Total) + " passed"
		cmd := m.clock.Play(testRevealID, min(time.Duration(len(m.wb.results))*testReveal, testRevealMax))
		m.snapReveal()
		m.selectNewTest()
		if m.wb.selectFailed {
			m.wb.selectFailed = false
			m.selectFirstFailed()
		}
		if msg.gen == m.wb.coverageGen {
			m.wb.showCoverage, m.wb.verbose, m.wb.covScroll = m.wb.coverage != nil, false, 0
			if m.wb.coverage == nil {
				cmd = tea.Batch(cmd, m.wbStatus(toast.Warn, "coverage unavailable: "+cmp.Or(m.wb.coverageErr, "no test could run")))
			}
		}
		if again != "" {
			cmd = tea.Batch(cmd, m.toasts.PushKeyed("ran", toast.Info, again))
		}
		return m, tea.Batch(cmd, m.savedFileNote())

	case openEditorMsg:
		if msg.gen != m.wb.editorGen {
			return m, nil
		}
		m.wb.editorOpening = false
		return m, msg.run

	case testFileEditedMsg:
		return m.handleTestFileEdited(msg)

	case tea.KeyPressMsg:
		m.hover, m.formNote = "", false
		return m.handleKey(msg)

	case rateTickMsg:
		if m.rateLeft() > 0 {
			return m, rateTick()
		}
		m.rateTicking = false
		return m, nil

	case apiLogMsg:
		tick := m.noteRateLimit()
		m.syncAPILog()
		return m, tick

	default:
		// Field cursors blink via their own (non-key) messages. An active form
		// must see every message, not just key presses, or the focused input's
		// cursor never blinks.
		if fetched, ok := msg.(palettePaste); ok {
			if m.pal == nil {
				return m, nil
			}
			return m.pastePalette(fetched.msg)
		}
		if paste, ok := msg.(tea.PasteMsg); ok && m.pal != nil {
			return m.pastePalette(paste)
		}
		// What the sidebar lies over takes no paste.
		if _, ok := msg.(tea.PasteMsg); ok && m.sh.SidebarShown() == shell.SidebarOver && !m.dialogOpen() {
			return m, nil
		}
		// Help and the error dialog hold keys back, so pastes too.
		if _, ok := msg.(tea.PasteMsg); ok && (m.helpOpen || m.formErr != "") {
			return m, nil
		}
		// A question takes a paste only where it takes typed text.
		if paste, ok := msg.(tea.PasteMsg); ok && m.confirm != nil {
			if m.confirm.require != "" {
				m.confirm.input += strings.TrimSpace(paste.Content)
				m.confirm.scrolled, m.confirm.typed = false, true
			}
			return m, nil
		}
		if _, ok := msg.(tea.PasteMsg); ok && (m.shownReview() != nil || writingReviewed(m)) {
			return m, nil
		}
		if paste, ok := msg.(tea.PasteMsg); ok && m.editorOpen {
			// A copied file may bring its byte order mark along.
			m.editor.InsertText(strings.TrimPrefix(paste.Content, "\ufeff"))
			return m, m.afterEditorChange()
		}
		if m.formKind != formNone {
			return m.advanceTakeoverForm(msg)
		}
		if m.section == secQuery && m.editing {
			return m.advanceQueryForm(msg)
		}
		// A paste goes back into the field as a typed letter does.
		if paste, ok := msg.(tea.PasteMsg); ok && m.section == secQuery && m.focus == shell.FocusPanel && !m.showRes && !m.historyPicking {
			if strings.TrimSpace(paste.Content) != "" {
				m.startNextQuestion()
			}
			if edit := m.enterQueryEdit(); m.editing {
				nm, cmd := m.advanceQueryForm(msg)
				return nm, tea.Batch(edit, cmd)
			}
		}
		if paste, ok := msg.(tea.PasteMsg); ok && m.section == secAPILogs && m.apiLogFiltering {
			m.setAPILogFilter(m.apiLogFilter + list.OneLine(paste.Content))
			return m, nil
		}
		// What the list asked for itself comes back here: the blink of its
		// filter's cursor and what ctrl+v read from the clipboard.
		if lst := m.activeList(); lst != nil {
			return m, lst.Update(msg)
		}
	}
	return m, nil
}

// isNoModels reports the go-openfga "store has no authorization model" error
// (a plain errors.New, so only the message can be matched).
func isNoModels(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no authorization models found")
}

// canReopenForm reports whether a failed write may bring its form back: only
// while the user is still in the section they submitted it from, with nothing
// else open over it.
func (m Model) canReopenForm(from section, draft []string) bool {
	if m.section != from || m.formKind != formNone || m.formErr != "" || m.filterTyping() {
		return false
	}
	if m.helpOpen || m.pal != nil || m.confirm != nil || m.review != nil || m.opt.dialog || m.wb.newPromptOpen {
		return false
	}
	return len(draft) > 0
}

// toastErr surfaces a failed API call as a transient toast (and flags a
// possible connection loss). A normal API error stays out of the footer status
// line, but a connection failure is persisted there — a toast expires after a
// few seconds while the outage doesn't, and the user may not have been looking.
// It also collapses the storm of per-section toasts that a single unreachable
// server produces (stores + model + tuples + changes + assertions all fail at
// once) into one, so the stack isn't flooded with the same outage.
func (m *Model) toastErr(label string, err error) tea.Cmd {
	return m.toastReason("", label, err, m.failReason(err))
}

// toastWriteErr is toastErr for a write, which may have arrived all the same.
func (m *Model) toastWriteErr(label string, err error) tea.Cmd {
	said := strings.ReplaceAll(m.writeError(err, m.failReason(err)), ".\n\n", ". ")
	return m.toastReason("", label, err, said)
}

// loadToast keys the toasts of failed loads, so that a server which fails them
// all says it once.
const loadToast = "load"

// toastLoad is toastErr for a load of what. It is named: beside the words of a
// write that worked, a bare failure reads as that write's.
func (m *Model) toastLoad(what string, err error) tea.Cmd {
	// Only a read of the open store says that it is the one that is gone.
	if m.storeID != "" && storeNotFound(err) {
		m.storesGen++
		m.beginLoad()
		m.markLoading(secStores)
		lost := m.loseStore()
		return tea.Batch(lost, loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen))
	}
	return m.toastReason(loadToast, "load the "+what, err, m.loadReason(err))
}

func (m *Model) toastReason(key, label string, err error, detail string) tea.Cmd {
	if m.quietFailure(err) {
		return nil
	}
	wasConnLost := m.connLost
	m.heard(err)
	m.status = ""
	if label != "" {
		detail = "Could not " + label + ": " + detail
	}
	if m.connLost {
		why := errStr(err)
		if _, token := tokenServer(err); token {
			why = m.failReason(err) // Go's own text quotes the token URL and its query
		}
		m.status = "connection failed: " + why
	}
	// The screen may only now have come to say what an earlier toast said.
	if key == loadToast && m.explained(err) {
		m.toasts.Drop(loadToast)
		return nil
	}
	// The header says the rest about a load. What the person did is said.
	if m.connLost && wasConnLost && key == loadToast {
		// Already in a connection-lost state (a concurrent failed load) —
		// the status line already carries it; don't stack another toast.
		return nil
	}
	return m.toasts.PushKeyed(key, toast.Error, detail)
}

// sectionList returns the current section's primary list, or nil.
func (m Model) sectionList() *list.List {
	switch m.section {
	case secProfiles:
		return m.profilesList
	case secStores:
		return m.storesList
	case secTuples:
		return m.tuplesList
	case secChanges:
		return m.changesList
	case secAssertions:
		return m.assertionsList
	}
	return nil
}

// keyMsg builds the key press a token names, so that a press on a hint goes
// the way the key does.
func keyMsg(s string) tea.KeyPressMsg {
	var mod tea.KeyMod
	for prefix, m := range map[string]tea.KeyMod{"ctrl+": tea.ModCtrl, "alt+": tea.ModAlt, "shift+": tea.ModShift} {
		if rest, ok := strings.CutPrefix(s, prefix); ok && rest != "" {
			mod, s = mod|m, rest
		}
	}
	named := map[string]rune{
		"tab": tea.KeyTab, "enter": tea.KeyEnter, "esc": tea.KeyEsc, "up": tea.KeyUp, "down": tea.KeyDown,
		"space": tea.KeySpace, "backspace": tea.KeyBackspace, "left": tea.KeyLeft, "right": tea.KeyRight,
	}
	if code, ok := named[s]; ok {
		k := tea.KeyPressMsg{Code: code, Mod: mod}
		if code == tea.KeySpace && mod == 0 {
			k.Text = " "
		}
		return k
	}
	k := tea.KeyPressMsg{Code: []rune(s)[0], Mod: mod}
	if mod == 0 {
		k.Text = s
	}
	return k
}

func (m Model) handleKey(msg tea.KeyPressMsg) (_ tea.Model, cmd tea.Cmd) {
	// Ctrl+C is the universal quit. Honor it before any overlay, form, editor,
	// or list-filter branch below can swallow the key (in raw mode Ctrl+C
	// arrives as a key press, not a signal), so the user is never trapped.
	// It asks first only where quit does, about edits and a model write on its
	// way, since ctrl+c is also how vim leaves insert mode; pressed again over a
	// question, it quits. A write on its way is said first, question or not.
	if msg.String() == "ctrl+c" {
		if m.confirm == nil || m.writeOnItsWay() && !m.quitWarned {
			return m.quit()
		}
		return m, tea.Quit
	}

	// Ctrl+L forces a full repaint, and like Ctrl+C it is honored before any
	// overlay below can swallow it — the screen is by definition unreadable
	// when the user reaches for this, so it must work from whatever state the
	// UI happens to be in.
	//
	// This is the recovery path for a screen wiped from outside the program:
	// macOS ⌘K ("Clear to Start" in Terminal.app, "Clear Buffer" in iTerm2) is
	// a terminal menu shortcut, so it never reaches us — it just erases the
	// alt screen. Bubble Tea's cell buffer still describes the old contents and
	// only ever writes diffs against it, so the UI stays blank apart from the
	// odd cell an animation happens to touch. tea.ClearScreen is what marks
	// that buffer dirty again.
	if msg.String() == "ctrl+l" {
		return m, tea.ClearScreen
	}

	// Raw mode hands ctrl+z to the program, so it has to suspend itself.
	if msg.String() == "ctrl+z" {
		return m, tea.Suspend
	}

	// Ctrl+G cycles the glyph rung, and is hoisted for the same reason as
	// Ctrl+L: the user reaches for it precisely when the screen is unreadable
	// — every tab rendering as "?" because the auto-detected rung guessed a
	// Nerd Font the terminal has no font for. The help overlay advertises this
	// key, so it has to fire from inside the overlay too; an unreadable screen
	// outranks an in-progress list filter or an open form.
	//
	// Hoisted call: cycleIcons mutates m through a pointer (status and config),
	// and Go leaves a plain read of m unordered against that call — see TUI-F8.
	if msg.String() == "ctrl+g" {
		cmd := m.cycleIcons()
		return m, cmd
	}

	if m.pal != nil {
		return m.handlePaletteKey(msg)
	}

	msg, focusCmd, used := m.buttonKey(msg)
	if used {
		return m, focusCmd
	}
	if focusCmd != nil { // a button's key went on: the field still wants its cursor
		defer func() { cmd = tea.Batch(focusCmd, cmd) }()
	}

	// The help overlay captures input until dismissed.
	if m.helpOpen {
		switch msg.String() {
		case "?", "esc", "q", "enter":
			m.helpOpen = false
		case "up", "k":
			m.scrollHelp(-1)
		case "down", "j":
			m.scrollHelp(1)
		case "pgup", "b":
			m.scrollHelp(-m.helpPage())
		case "pgdown", "f", "space":
			m.scrollHelp(m.helpPage())
		case "home", "g":
			m.helpScroll = 0
		case "end", "G":
			m.scrollHelp(1 << 20)
		}
		return m, nil
	}

	// A blocking error dialog swallows input; esc or enter dismisses it.
	if m.formErr != "" {
		switch msg.String() {
		case "esc", "enter":
			m.formErr = ""
			m.errScroll = 0
		default:
			m.scrollMessageDialog(msg.String())
		}
		return m, nil
	}

	// The delete-confirmation modal captures input until answered. Every
	// destructive action (store, tuple, assertion, profile) routes through here.
	if m.confirm != nil {
		if m.confirm.require != "" {
			switch msg.String() {
			case "esc":
				m.confirm = nil
			case "enter":
				if m.confirm.input == m.confirm.require {
					run := m.confirm.run
					m.confirm = nil
					cmd := run(&m)
					return m, cmd
				}
				return m, m.toasts.Push(toast.Error, "the ID does not match")
			case "backspace":
				runes := []rune(m.confirm.input)
				if len(runes) > 0 {
					m.confirm.input = string(runes[:len(runes)-1])
					m.confirm.scrolled, m.confirm.typed = false, true
				}
			case "up", "down", "pgup", "pgdown", "home", "end":
				m.scrollMessageDialog(msg.String())
			default:
				if text := msg.Key().Text; text != "" {
					m.confirm.input += text
					m.confirm.scrolled, m.confirm.typed = false, true
				}
			}
			return m, nil
		}
		switch msg.String() {
		case "up", "down", "pgup", "pgdown", "home", "end":
			m.scrollMessageDialog(msg.String())
		case "y":
			run := m.confirm.run
			m.confirm = nil
			cmd := run(&m)
			return m, cmd
		case "esc", "n", "enter":
			// Enter cancels (matching the CLI's [y/N] default) so a reflexive
			// Enter can't permanently delete a store and all its data.
			m.confirm = nil
		}
		return m, nil
	}
	if m.shownReview() != nil {
		return m.handleReviewApplyKey(msg.String())
	}
	// The write dialog captures input until written or closed.
	if m.opt.dialog {
		cmd := m.handleDialogKey(msg.String())
		return m, cmd
	}
	if m.sidebarCoversTyping() {
		return m.handleCoveredKey(msg.String())
	}

	// Editor open: every key goes to the vim engine, except ctrl+s, which
	// applies from any mode. Its Apply/Close actions map onto the same apply
	// and discard-confirm paths.
	if m.editorOpen {
		if msg.String() == "ctrl+s" {
			return m.applyEditor()
		}
		// A second press of the review's Apply must not land in the text.
		if writingReviewed(m) {
			return m, nil
		}
		m.editor.SetViewportHeight(m.editorViewportRows())
		m.editor.SetTop(m.editorTop)
		switch m.editor.HandleKey(vimedit.Key{Name: msg.String(), Text: msg.Text}) {
		case vimedit.Apply:
			return m.applyEditor()
		case vimedit.Close:
			return m.closeEditor(false)
		case vimedit.ForceClose:
			return m.closeEditor(true)
		case vimedit.Help:
			m.helpOpen, m.helpScroll = true, 0
			return m, nil
		}
		return m, m.afterEditorChange()
	}

	// Workbench "new test file" filename prompt captures all keys until
	// submitted (enter) or cancelled (esc).
	if m.wb.newPromptOpen {
		switch msg.String() {
		case "esc":
			m.wb.newPromptOpen = false
			m.wb.newPromptInput, m.wb.newPromptErr = "", ""
			return m, nil
		case "enter":
			return m.submitWorkbenchNewPrompt()
		case "backspace":
			m.wb.newPromptErr = ""
			runes := []rune(m.wb.newPromptInput)
			if len(runes) > 0 {
				m.wb.newPromptInput = string(runes[:len(runes)-1])
			}
		default:
			if text := msg.Key().Text; text != "" {
				m.wb.newPromptErr = ""
				m.wb.newPromptInput += text
			}
		}
		return m, nil
	}

	// Active form takeovers capture all keys.
	if m.formKind != formNone {
		return m.handleTakeoverForm(msg)
	}
	// The palette also opens from a filter or a query field being typed in.
	picking := m.section == secModel && m.modelPicking || m.section == secQuery && m.historyPicking
	if msg.String() == "ctrl+k" && !picking {
		m.openPalette()
		return m, nil
	}
	// The context switch is among the fields and draws no caret, so a letter
	// there is a command.
	if m.section == secQuery && m.editing && !m.caretDrawn() && typedLetter(msg) && msg.String() != "space" {
		m.leaveFields()
	}
	if m.section == secQuery && m.editing {
		if msg.String() == "ctrl+o" && m.answerHasRequest() {
			return openAnswerRequest(m)
		}
		if key := msg.String(); m.actsUntouched(key) {
			switch key {
			case "?":
				m.helpOpen, m.helpScroll = true, 0
				return m, nil
			case "[":
				m.cycleQueryMode(-1)
			case "]":
				m.cycleQueryMode(1)
			default:
				m, left := m.leaveTyping()
				nm, cmd := m.openSection(section(key[0] - '1'))
				return nm, tea.Batch(left, cmd)
			}
			cmd := m.enterQueryEdit()
			return m, cmd
		}
		nm, cmd := m.handleQueryForm(msg)
		if mm, ok := nm.(Model); ok {
			mm.refreshQuerySuggestions()
			return mm, cmd
		}
		return nm, cmd
	}
	// The model-switcher overlay captures its own keys (including Esc, which
	// closes the overlay rather than the panel) so it must be handled before
	// the focus routing below.
	if m.section == secModel && m.modelPicking {
		return m.handleModelPicker(msg)
	}
	if m.section == secQuery && m.historyPicking {
		return m.handleHistoryPicker(msg)
	}

	if m.section == secAPILogs && m.apiLogFiltering {
		return m.apiLogFilterKey(msg), nil
	}
	// While a list is filtering, route everything to it.
	if lst := m.activeList(); lst != nil && lst.SettingFilter() {
		// bubbles drops a find with no hit on enter. In a cut list it stays,
		// so that "f" can ask the server for what was not loaded.
		if msg.String() == "enter" && m.section == secTuples && m.cutFindMissed() {
			lst.KeepFilter()
			return m, nil
		}
		cmd := lst.Update(msg)
		return m, cmd
	}

	key := msg.String()
	// A focused button takes the keys that move and press it. A letter is a
	// command there, and leaves it.
	if m.section == secQuery && m.focus == shell.FocusPanel && m.qbtn != "" && !m.showRes {
		if nm, cmd, ok := m.buttonsKey(msg); ok {
			return nm, cmd
		}
		if typedLetter(msg) && key != "?" {
			m.qbtn = ""
		}
	}
	// Keys that work in either focus mode. (Ctrl+C is handled at the top of
	// handleKey so it can never be swallowed by an overlay.)
	switch key {
	case "ctrl+b":
		return m.toggleSidebar()
	case "?":
		m.helpOpen = true
		m.helpScroll = 0
		return m, nil
	}

	if key == "esc" && m.sh.SidebarShown() == shell.SidebarOver {
		m.closeSidebarOver()
		return m, nil
	}
	if key == "esc" && m.escStops() {
		cmd := m.stopWaiting()
		return m, cmd
	}
	if key == "r" && m.retriesOnR() {
		// Its answer brings the rest back too.
		if h, ok := m.failedQuestion(); ok {
			return m.rerunHistory(h)
		}
		cmd := m.retry()
		return m, cmd
	}
	if m.focus == shell.FocusSidebar {
		return m.handleSidebarKey(key)
	}
	// Panel focus: Esc returns to the sidebar (tab selection); every other key
	// is section-specific logic. The query resolution view is a sub-mode, so Esc
	// closes it first (layered).
	if key == "esc" {
		// Before the panel: on a narrow window ctrl+o itself opened it.
		if m.requestShown() {
			return m.backToAnswer()
		}
		if m.relationOpen() {
			m.panelFocus = false
			cmd := m.closeRelation()
			return m, cmd
		}
		// A focused panel gives the keys back first, and the panel over the
		// list of a narrow window closes.
		if m.panelFocused() {
			m.panelFocus = false
			return m, nil
		}
		if m.detailShown() {
			m.detailFull = false
			return m, nil
		}
		if m.section == secAPILogs && m.apiLogFilter != "" {
			m.setAPILogFilter("")
			return m, nil
		}
		if m.section == secModel && benchRunning(m) {
			m.stopBench()
			return m, nil
		}
		if m.section == secModel && m.opt.view != optNone {
			return m.leaving(func(m Model) (tea.Model, tea.Cmd) {
				m.stopOptimizer()
				return m, nil
			})
		}
		if m.section == secQuery && m.showRes {
			m.closeRes()
			return m, nil
		}
		if m.walking() {
			m.result.pick = 0
			return m, nil
		}
		if m.section == secQuery && m.walk != nil && m.focus == shell.FocusPanel {
			return m.backToList(), nil
		}
		if m.section == secQuery && m.checkedFrom != secProfiles && m.focus == shell.FocusPanel {
			return m.gotoSection(m.checkedFrom)
		}
		if m.section == secTestResults && m.wb.showCoverage && !m.wb.running {
			m.wb.showCoverage = false
			return m, nil
		}
		// An applied "/" filter is layered above the panel: the first esc
		// clears it, the next leaves.
		if lst := m.activeList(); lst != nil && lst.FilterApplied() {
			clearFind(lst)
			return m, nil
		}
		m.focus = shell.FocusSidebar
		return m, nil
	}
	// q backs out exactly like esc: a panel is not a place to quit from. (Text
	// inputs — list filters, forms, the query editor — claimed the key above.)
	if key == "q" {
		return m.handleKey(keyMsg("esc"))
	}
	// Digit section-jumps are global: the tabs advertise "[1]"–"[9]", so a
	// digit must mean the same thing from every panel.
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return m.openSection(section(key[0] - '1'))
	}
	return m.handleSectionKey(key, msg)
}

// clearFind takes a "/" filter off and keeps the row found with it selected.
func clearFind(l *list.List) {
	at, found := l.Model.GlobalIndex(), len(l.Model.VisibleItems()) > 0
	l.ResetFilter()
	if found {
		l.Model.Select(at)
	}
}

// sidebarCoversTyping is whether the sidebar lies over the editor, a query
// field or a list filter.
func (m Model) sidebarCoversTyping() bool {
	return m.sh != nil && m.sh.SidebarShown() == shell.SidebarOver && (m.editorOpen || m.editing || m.filterTyping())
}

// handleCoveredKey takes the keys while the sidebar lies over something being
// typed, so that none changes what cannot be seen: only those that move in the
// sidebar act.
func (m Model) handleCoveredKey(key string) (tea.Model, tea.Cmd) {
	n := section(len(sectionNames))
	switch key {
	case "down":
		return m.moveCovered((m.section + 1) % n)
	case "up":
		return m.moveCovered((m.section + n - 1) % n)
	case "enter", "right":
		m.focus = shell.FocusPanel
		m.closeSidebarOver()
	case "esc", "ctrl+b":
		m.closeSidebarOver()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		return m.pressSection(section(key[0] - '1'))
	}
	return m, nil
}

// moveCovered moves the sidebar's selection from over something being typed,
// which is left first. Unsaved model edits are asked about.
func (m Model) moveCovered(to section) (tea.Model, tea.Cmd) {
	if m.editorOpen && m.modelEdited() {
		return m.pressSection(to)
	}
	m.editorOpen, m.editorErr = false, ""
	m, left := m.leaveTyping()
	nm, cmd := m.gotoSection(to)
	return nm, tea.Batch(left, cmd)
}

// handleSidebarKey handles keys while the sidebar (tab selection) owns focus:
// ↑↓ / jk move between tabs, digits 1-9 jump straight into that panel, enter /
// → / l descend into the panel, q quits.
func (m Model) handleSidebarKey(key string) (tea.Model, tea.Cmd) {
	n := section(len(sectionNames))
	switch key {
	case "q":
		return m.quit()
	case "down", "j":
		return m.gotoSection((m.section + 1) % n)
	case "up", "k":
		return m.gotoSection((m.section + n - 1) % n)
	case "tab", "shift+tab", "left", "h":
		// tab only cycles inside a panel; it never changes section.
		return m, nil
	case "ctrl+s":
		if m.section == secQuery && m.answerShown() {
			return runQuery(m)
		}
		return m, nil
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		to := section(key[0] - '1')
		if to != secModel && m.unwritten() > 0 { // ask before the focus moves
			return m.leaving(func(m Model) (tea.Model, tea.Cmd) { return m.handleSidebarKey(key) })
		}
		m.focus = shell.FocusPanel
		return m.openSection(to)
	case "enter", "right", "l":
		m.focus = shell.FocusPanel
		// The button shows enter, so enter presses it from here too.
		if key == "enter" && m.section == secTestResults && folderTestsOffered(m) {
			return m.openFolderTests()
		}
		return m.descendSection()
	case "n", "a", "e", "d", "f", "F", "A":
		// Empty-state call-to-action keys ("press a to create one") are panel
		// actions. Enter the panel and replay the key so a new user's very first
		// keystroke works, instead of being a silent no-op on the sidebar.
		//
		// Only keys that create or open something replay: d, and e outside the
		// Model panel, would act on a row the user never selected. f is a
		// call-to-action only in Tuples ("press f to edit or clear it" when a
		// filter matches nothing); elsewhere it is panel-local paging, which must
		// not yank focus out of the sidebar.
		if !m.sidebarReplays(key) {
			return m, nil
		}
		return m.enterPanelAndReplay(key)
	}
	// Any other key of this section's actions (r reload, v hide panel, / filter,
	// ...) acts on the panel: descend and replay it. Keys with a sidebar
	// meaning were claimed above and keep it.
	if r := []rune(key); len(r) == 1 && m.advertisesKey(key) {
		return m.enterPanelAndReplay(key)
	}
	return m, nil
}

// sidebarReplays reports whether key may be replayed into the panel from the
// sidebar (key press or footer click) without acting on an unselected row.
func (m Model) sidebarReplays(key string) bool {
	switch key {
	case "d":
		return false
	case "e":
		return m.section == secModel
	case "f":
		return m.section == secTuples
	case "F":
		return m.section == secTuples && filtered(m)
	case "A":
		return m.section == secTuples && canWriteAnother(m)
	case "a", "y", "t":
		return m.section != secQuery || m.answerShown()
	}
	return true
}

// sidebarActs reports whether a's key does something while the sidebar has the
// keys. The footer and ? both ask it.
func (m Model) sidebarActs(a action) bool {
	tok := a.key
	if a.shown != "" {
		tok = a.shown
	}
	switch {
	case a.panelKey:
		return false
	case tok == "enter": // it goes into the panel
		return true
	case tok == "ctrl+s": // see handleSidebarKey
		return m.section == secQuery && m.answerShown()
	case len([]rune(tok)) != 1 || !m.sidebarReplays(tok):
		return false
	}
	// The keys handleSidebarKey names replay; another needs a hint of its own.
	return a.label != "" || tok == "A" || tok == "F"
}

// advertisesKey reports whether key is one of the section's actions that apply
// now and can be used from the sidebar. "?" lists them all.
func (m Model) advertisesKey(key string) bool {
	return m.sidebarReplays(key) && slices.ContainsFunc(m.actions(), func(a action) bool {
		return a.key == key && a.label != "" && !a.panelKey
	})
}

// enterPanelAndReplay moves focus into the panel and replays key there. It
// enters without starting a Tuple Queries edit (like a digit jump): the
// replayed key decides whether editing starts, so it is never typed as text.
func (m Model) enterPanelAndReplay(key string) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	nm, cmd := m.onEnterSection()
	mm, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	m2, cmd2 := mm.handleSectionKey(key, keyMsg(key))
	return m2, tea.Batch(cmd, cmd2)
}

// gotoSection moves the highlighted tab (staying in sidebar focus) and lazy-loads the
// target section's data.
func (m Model) gotoSection(to section) (tea.Model, tea.Cmd) {
	if to != secModel && m.unwritten() > 0 {
		return m.leaving(func(m Model) (tea.Model, tea.Cmd) { return m.gotoSection(to) })
	}
	// The resolution tree is a secQuery sub-mode with its own layered esc
	// handling (see handleKey). Leaving the section any other way — mouse,
	// digit, tab cycling — must close it too, or re-entering finds queryBody()
	// still rendering the stale tree ahead of the editing form. Unconditional
	// because a jump to the section you are already in is no exception:
	// onEnterSection re-enters the query form either way, so leaving the tree
	// up would paint it over a focused, invisible form.
	m.showRes = false
	m.resFromAssert, m.resTyped, m.tryAt, m.checkedFrom = false, false, 0, secProfiles
	m.walk, m.queryBack = nil, nil
	m.qbtn = ""
	if to != secModel {
		m.stopOptimizer()
	}
	m.section = to
	m.detailFull, m.panelFocus = false, false
	// With the server gone a toast about a load says what this screen says.
	if m.connLost && m.shownFailure() != nil {
		m.toasts.Drop(loadToast)
	}
	// The window may have got shorter since the relation panel was last drawn.
	if m.relationOpen() && m.rel.inside {
		m.enterPanel(m.rel.at)
	}
	nm, cmd := m.onEnterSection()
	if mm, ok := nm.(Model); ok && mm.focus == shell.FocusPanel {
		mm.showParkedTree() // not while the sidebar merely passes over the section
		return mm, cmd
	}
	return nm, cmd
}

// handleModelPicker handles keys while the Model section's model-switcher
// overlay is open: enter loads the picked model, esc clears the filter and then
// closes the overlay.
func (m Model) handleModelPicker(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		if m.pickedOpenVersion() {
			m.modelPicking = false
			return m, nil
		}
		if it, ok := m.modelsList.Selected(); ok && it.Index < len(m.models) {
			// The write's reply loads the version it made, over a pick made
			// meanwhile.
			if m.modelApplying {
				return m, m.wbStatus(toast.Info, "A model is being written. Pick it again once that is done.")
			}
			m.modelPicking = false
			id := m.models[it.Index].ID
			// The answers belong to the model on screen until the picked one
			// has loaded, and a load that fails leaves it there.
			// A rapid re-pick before the previous one lands must not let the
			// stale response overwrite the newer pick's graph/DSL.
			m.beginLoad()
			m.modelGen++
			m.markLoading(secModel)
			m.status = "Loading the " + versionName(id) + "…"
			note := m.toasts.PushKeyed("model-load", toast.Info, m.status)
			return m, tea.Batch(note, loadModelByIDCmd(m.ctxFor(secModel), m.client, m.storeID, id, m.modelGen))
		}
		return m, nil
	case "y":
		if m.modelsList.SettingFilter() {
			break // typed into the filter
		}
		return m.copySelected()
	case "esc", "q":
		if msg.String() == "q" && m.modelsList.SettingFilter() {
			break // typed into the filter
		}
		if l := m.modelsList; l.SettingFilter() || l.FilterApplied() {
			clearFind(l)
			return m, nil
		}
		m.modelPicking = false
		return m, nil
	}
	cmd := m.modelsList.Update(msg)
	return m, cmd
}

// handleHistoryPicker handles keys while the Tuple Queries rerun overlay is
// open: enter reruns the picked query, esc clears the filter and then closes
// the overlay.
func (m Model) handleHistoryPicker(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		// Indexed against the snapshot the rows were built from, not m.history:
		// see historyShown.
		if it, ok := m.historyList.Selected(); ok && it.Index < len(m.historyShown) {
			m.historyPicking = false
			return m.rerunHistory(m.historyShown[it.Index])
		}
		return m, nil
	case "esc", "q":
		if msg.String() == "q" && m.historyList.SettingFilter() {
			break // typed into the filter
		}
		if l := m.historyList; l.SettingFilter() || l.FilterApplied() {
			clearFind(l)
			return m, nil
		}
		m.historyPicking = false
		return m, nil
	}
	cmd := m.historyList.Update(msg)
	return m, cmd
}

// descendSection is onEnterSection for an explicit descent from the sidebar
// (enter, l, →, the footer "↵ open" click): an empty Tuple Queries also starts
// with the caret in its first field, as openSection does.
func (m Model) descendSection() (tea.Model, tea.Cmd) {
	nm, cmd := m.onEnterSection()
	if m.section != secQuery || m.focus != shell.FocusPanel {
		return nm, cmd
	}
	mm, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	// Hoisted: startTyping mutates mm through a pointer (editing, and status
	// on the no-store path), and Go leaves a plain read of mm unordered
	// against that call — see TUI-F8.
	editCmd := mm.startTyping()
	return mm, tea.Batch(cmd, editCmd)
}

// onEnterSection lazy-loads data when first visiting a section.
func (m Model) onEnterSection() (tea.Model, tea.Cmd) {
	m.modelPicking = false
	m.historyPicking = false
	switch m.section {
	case secStores:
		m.selectCurrentStore()
	case secChanges:
		// changesStale forces a reload after a tuple mutation invalidated the
		// data (see the tupleWrittenMsg handler), even if the store legitimately
		// has zero changes and len(m.changes) == 0 would otherwise be
		// ambiguous between "never loaded" and "loaded, genuinely empty".
		// A search already in flight is waited for: a second one would cost the
		// same requests again.
		if m.storeID != "" && m.changesLoading != m.changesGen && (len(m.changes) == 0 || m.changesStale) {
			m.beginLoad()
			m.changesGen++
			cmd := m.loadChanges()
			return m, cmd
		}
	case secAssertions:
		// Assertions are stored per authorization model, so reload them when the
		// tab is first opened or the selected model has changed since they were
		// loaded — otherwise the tab would keep running the first model's set
		// against a now-different selection. (Skip the model check when no model
		// is resolved yet, to avoid reloading on every entry.)
		if m.storeID != "" && !m.sectionLoading(secAssertions) && (m.assertions == nil || (m.modelID != "" && m.assertModelID != m.modelID)) {
			m.beginLoad()
			m.assertLoadGen++
			cmd := m.loadAssertions(m.modelID)
			return m, cmd
		}
		cmd := m.askPreviousAssertions()
		return m, cmd
	case secAPILogs:
		m.apiLogSel, m.apiLogTop, m.apiLogHScroll, m.panelOff = 0, 0, 0, 0
		m.apiLogHeld, m.apiLogGone = false, false
		m.apiLogTab = apiLogTabRespBody
		m.syncAPILog()
		return m, nil
	}
	return m, nil
}

// activeList returns the list backing the current section, or nil.
func (m *Model) activeList() *list.List {
	switch m.section {
	case secProfiles:
		return m.profilesList
	case secStores:
		return m.storesList
	case secModel:
		if m.modelPicking {
			return m.modelsList
		}
	case secQuery:
		if m.historyPicking {
			return m.historyList
		}
	case secTuples:
		return m.tuplesList
	case secChanges:
		return m.changesList
	case secAssertions:
		return m.assertionsList
	}
	return nil
}

// --- forms ---

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	if strings.HasSuffix(noun, "y") {
		return strconv.Itoa(n) + " " + strings.TrimSuffix(noun, "y") + "ies"
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// refreshEditorDiagnostics re-parses the editor buffer for diagnostics, but
// only when the buffer actually changed since the last parse (an undo back to
// the parsed text needs no re-parse).
func (m *Model) refreshEditorDiagnostics() {
	m.editorDiagRev = m.editor.Revision()
	v := m.editor.Value()
	if v == m.lastEditorDSL {
		return
	}
	m.lastEditorDSL = v
	m.editorDiags = fga.ModelDiagnostics(v)
}

// editorDiagDelay is how long the buffer must sit unchanged before it is
// re-parsed for diagnostics, so typing on a large model doesn't parse it on
// every keystroke.
const editorDiagDelay = 150 * time.Millisecond

// editorDiagMsg asks for a diagnostics refresh of buffer revision rev.
type editorDiagMsg struct{ rev uint64 }

// editorDiagsMsg carries the diagnostics of buffer revision rev, whose text
// is dsl.
type editorDiagsMsg struct {
	rev   uint64
	dsl   string
	diags []dsl.Diagnostic
}

// afterEditorChange keeps the cursor on screen and, when the buffer changed
// since diagnostics last ran, schedules a debounced re-parse for this revision.
func (m *Model) afterEditorChange() tea.Cmd {
	// A refusal is about the text as it was; the next edit answers it.
	if m.editorErr != "" && m.editor.Revision() != m.editorErrRev {
		m.editorErr = ""
	}
	m.reflowEditorScroll()
	rev := m.editor.Revision()
	if rev == m.editorDiagRev {
		return nil
	}
	return tea.Tick(editorDiagDelay, func(time.Time) tea.Msg { return editorDiagMsg{rev: rev} })
}

// applyEditor sends the buffer to the server as a new model version.
func (m Model) applyEditor() (tea.Model, tea.Cmd) {
	if m.modelApplying {
		cmd := m.wbStatus(toast.Info, "The model is still being applied. Wait for it to finish.")
		return m, cmd
	}
	// Models are never overwritten, only added, so the newest one as it was read
	// would only become a second copy of itself. An older one still goes through:
	// that is how it is made the newest again.
	if !m.applyWouldWrite() {
		m.editorOpen, m.editorErr = false, ""
		return m, m.toasts.Push(toast.Info, "no changes to write")
	}
	// The server would refuse it, so say where; the check of the last keys may
	// still be waiting.
	m.refreshEditorDiagnostics()
	if len(m.editorDiags) > 0 {
		m.goToEditorError(m.editorDiags[0])
		return m, m.wbStatus(toast.Error, fmt.Sprintf("Line %d needs fixing first", m.editorDiags[0].Line+1))
	}
	if m.storeID == "" {
		m.editorErr, m.editorErrRev = m.noStoreReason(), m.editor.Revision()
		return m, nil
	}
	m.editorErr = ""
	if m.review = m.reviewApply(); m.review != nil {
		if !m.review.latest {
			return m, m.readNewest()
		}
		return m, nil
	}
	return m.writeModel(nil)
}

// writeModel is the write applyEditor decided on, after r when there was one.
func (m Model) writeModel(r *applyReview) (tea.Model, tea.Cmd) {
	m.beginLoad()
	m.modelApplying = true
	m.editorApplyRev = m.editor.Revision()
	m.editorSent = m.editor.Value()
	m.modelApplyGen++
	m.mutationStatus = "applying model…"
	m.status = m.mutationStatus
	var from []openfga.Assertion
	behind, latest := 0, m.modelIsLatest
	if r != nil {
		behind = len(r.assertions)
		if r.copy {
			from = r.assertions
		}
	}
	m.reviewedWrite = r != nil
	m.applyCopies = len(from) > 0
	return m, applyAndCopyCmd(m.ctx, m.client,
		m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), m.editorSent, from, behind, latest)
}

// applyWouldWrite is whether applying the editor would add a model. No write can
// start while one is on its way.
func (m Model) applyWouldWrite() bool {
	return !m.modelApplying && (m.modelDSL == "" || !m.modelIsLatest || m.modelEdited())
}

// modelEdited reports whether the open editor differs from what was loaded.
func (m Model) modelEdited() bool {
	baseline := m.modelDSL
	if baseline == "" {
		baseline = modelTemplate
	}
	return m.editorOpen && m.editor.Value() != baseline
}

// editsNotApplied is what a question about losing the edits says of them.
const editsNotApplied = "The changes to the model are not applied yet."

// editsDetail is editsNotApplied, unless the buffer is what is being written
// now; then it says so, and after it what leaving does to the write.
func (m Model) editsDetail(leaving string) string {
	if m.modelApplying && m.editor.Revision() == m.editorApplyRev {
		return "The new version is being written. " + leaving
	}
	// The editor's error is about the text as it is: an edit clears it.
	if strings.Contains(m.editorErr, writeUnsure) {
		return writeUnsure
	}
	return editsNotApplied
}

// keepUnapplied holds on to text whose write failed with the editor closed, so
// that e opens it with the reason under it, and says so.
func (m *Model) keepUnapplied() string {
	m.keep(keptKey{m.profile, m.storeID}, keptText{text: m.editorSent, why: m.editorErr})
	e := m.editorKey()
	// A write nobody answered is not said to have failed.
	if strings.Contains(m.editorErr, writeUnsure) {
		return m.editorErr + " " + e + " opens your text again."
	}
	return "Could not apply the model. " + e + " opens it again."
}

// keepLate is keepUnapplied for a write whose store or version has been left.
func (m *Model) keepLate(msg modelAppliedMsg) string {
	store := keptKey{msg.origin.profile, msg.origin.storeID}
	m.keep(store, keptText{text: msg.sent, why: m.lateReason(msg.origin, msg.err)})
	if store != (keptKey{m.profile, m.storeID}) {
		return "Your text is kept: e opens it in that store."
	}
	return m.editorKey() + " opens your text again."
}

// editorKey is what opens the editor from the section on screen.
func (m Model) editorKey() string {
	if m.section != secModel {
		return "3, then e"
	}
	return "e"
}

// keptText is a model that was sent from the editor and not applied.
type keptText struct {
	text, why string // why it was not applied
}

// keep holds on to text until e opens it in its store.
func (m *Model) keep(store keptKey, text keptText) {
	if m.editorKept == nil {
		m.editorKept = map[keptKey]keptText{}
	}
	m.editorKept[store] = text
}

// closeEditor closes the editor. Unless force is set it confirms first when
// the buffer differs from what was loaded, so a stray key never discards edits.
func (m Model) closeEditor(force bool) (tea.Model, tea.Cmd) {
	if !force && m.modelEdited() {
		m.confirm = &confirmAction{
			title:  "Discard the edits?",
			action: "Discard",
			detail: m.editsDetail("Closing does not stop it."),
			edits:  true,
			run: func(m *Model) tea.Cmd {
				m.editorOpen = false
				m.editorErr = ""
				return nil
			},
		}
		return m, nil
	}
	m.editorOpen = false
	m.editorErr = ""
	return m, nil
}

// reflowEditorScroll adjusts editorTop so the cursor's logical line stays
// within the visible window. Text panned aside stays there while the cursor
// shows in it.
func (m *Model) reflowEditorScroll() {
	m.editorPanned = m.editorPanned && m.editorCursorShown()
	h := m.editorViewportRows()
	if h < 1 {
		h = 1
	}
	row := m.editor.Cursor().Row
	switch {
	case row < m.editorTop:
		m.editorTop = row
	case row >= m.editorTop+h:
		m.editorTop = row - h + 1
	}
	if m.editorTop < 0 {
		m.editorTop = 0
	}
}

// scrollHelp moves the help overlay by delta lines, clamped to its content.
// A window that would show only blank rows (the spacer between groups) moves
// on, in the direction of the scroll, to the next row with text.
func (m *Model) scrollHelp(delta int) {
	body := m.helpBody()
	maxOff := m.sh.DialogMaxScroll(body)
	m.helpScroll = min(max(m.helpScroll+delta, 0), maxOff)
	if maxOff == 0 {
		return
	}
	lines := m.sh.DialogBodyLines(body)
	rows := len(lines) - maxOff
	blank := func(off int) bool {
		for _, l := range lines[off : off+rows] {
			if strings.TrimSpace(ansi.Strip(l)) != "" {
				return false
			}
		}
		return true
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	for blank(m.helpScroll) && m.helpScroll+step >= 0 && m.helpScroll+step <= maxOff {
		m.helpScroll += step
	}
}

// scrollMessageDialog scrolls the open error or confirm dialog for a scroll key,
// clamped to its content; any other key does nothing.
func (m *Model) scrollMessageDialog(k string) {
	_, body := m.dialogContent()
	page := m.helpPage()
	cur := min(m.dialogScrollOffset(), m.sh.DialogMaxScroll(body))
	var delta int
	switch k {
	case "up":
		delta = -1
	case "down":
		delta = 1
	case "pgup":
		delta = -page
	case "pgdown":
		delta = page
	case "home":
		delta = -(1 << 20)
	case "end":
		delta = 1 << 20
	default:
		return
	}
	next := min(max(cur+delta, 0), m.sh.DialogMaxScroll(body))
	if m.formErr != "" {
		m.errScroll = next
		return
	}
	if m.confirm == nil {
		r := *m.review
		r.scroll = next
		m.review = &r
		return
	}
	m.confirm.scroll, m.confirm.scrolled = next, true
}

// helpPage is how far pgup/pgdn move an overlay: the body rows it shows.
func (m *Model) helpPage() int {
	_, body := m.dialogContent()
	return max(len(m.sh.DialogBodyLines(body))-m.sh.DialogMaxScroll(body), 1)
}

// inWrittenOrder returns got arranged as order had it: the assertions order
// names come first, in its sequence, then any others in the order given. The server
// does not keep the order a set was written in.
func inWrittenOrder(got, order []openfga.Assertion) []openfga.Assertion {
	if len(order) == 0 {
		return got
	}
	rest := append([]openfga.Assertion(nil), got...)
	out := make([]openfga.Assertion, 0, len(got))
	for _, o := range order {
		if i := slices.IndexFunc(rest, func(a openfga.Assertion) bool {
			return a.TupleKey.User == o.TupleKey.User && a.TupleKey.Relation == o.TupleKey.Relation &&
				a.TupleKey.Object == o.TupleKey.Object && a.Expectation == o.Expectation
		}); i >= 0 {
			out = append(out, rest[i])
			rest = slices.Delete(rest, i, i+1)
		}
	}
	return append(out, rest...)
}

// addedInOrder is inWrittenOrder for a set just written with a new assertion at
// its end: that one stays last.
func addedInOrder(set, order []openfga.Assertion) []openfga.Assertion {
	last := len(set) - 1
	return append(inWrittenOrder(set[:last], order), set[last])
}

// setFormErr shows text as the error dialog. A different message opens at the
// top, not where the last one was scrolled to.
func (m *Model) setFormErr(text string) {
	if text != m.formErr {
		m.errScroll = 0
	}
	m.formErr = text
}

// keepVerdicts is the results of old carried over to set: an entry that was
// not touched keeps its own, any other has none.
func keepVerdicts(old []openfga.Assertion, results []assertResult, set []openfga.Assertion) []assertResult {
	if len(results) == 0 {
		return nil
	}
	out := make([]assertResult, len(set))
	for i, a := range set {
		if j := indexAssertion(old, a); j >= 0 && j < len(results) {
			out[i] = results[j]
		}
	}
	return out
}
