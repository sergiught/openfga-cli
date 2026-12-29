package tui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// What the Apply pane says when it cannot list events, and on unsaved edits.
const (
	applyMustLoad  = "Apply needs the file to load first. e opens it in your editor."
	applyKeepStore = "ofga profiles set store_id <id> keeps one for later."
	applyNoStore   = "No store is set. " + applyKeepStore
	applyMustSave  = "Apply uses the saved file. Save it first with ctrl+s."
	applyUnsaved   = "Apply uses the saved file, and you have unsaved edits. ctrl+s saves them."

	applyChangedOnDisk = "the file changed on disk: ctrl+s reloads it or saves over it"
	applyRunning       = "events are being applied: wait, or ctrl+c stops them"
	applyLocksFile     = "the file can't change while events are applied: wait, or ctrl+c stops them"
)

// planMaxAge is how old a plan may be when a asks for it. An older one is
// made again before the question, since the store may have moved on.
const planMaxAge = 5 * time.Minute

// The messages planning and applying send back. One whose gen is not
// applyGen comes from a run since replaced: only its busy count still counts.
type (
	planDoneMsg struct {
		gen  int
		plan *mapping.Plan
		read bool // making it read the store
		// readErr is why a read of the store failed, when one did.
		readErr, err error
	}
	planProgressMsg struct{ gen, done, total int }
	applyDoneMsg    struct {
		gen, applied int
		wrote        bool  // the store may have changed
		err          error // nil: every event was sent
	}
	applyProgressMsg struct{ gen, done, total int }
)

// storeNameMsg is the name of store id arriving: "" when it could not be
// looked up.
type storeNameMsg struct{ id, name string }

// applyBlocked is why the Apply pane shows only a message, in order of
// precedence, or "" when it lists events.
func (w *workspace) applyBlocked() string {
	switch {
	case w.loadErr != nil:
		return applyMustLoad
	case w.opts.Apply == nil && w.opts.ApplyErr != "":
		// The reason quotes the configuration, which can hold anything.
		return strings.Join(sanitizedLines("The store can't be used: "+w.opts.ApplyErr), "\n")
	case w.opts.Apply == nil:
		return applyNoStore
	case w.fresh:
		return applyMustSave
	}
	return ""
}

// blockedSteps is applySteps for why, applyBlocked's reason, and the button
// that chooses a store where one can be chosen.
func (w *workspace) blockedSteps(width int, why string) string {
	said := style.Subtitle.Render(why)
	if why == applyNoStore {
		// The cross by "Store set" has said it already.
		said = style.Subtitle.Render(applyKeepStore)
	}
	var next int
	var wrong string
	switch why {
	case applyMustLoad:
		next, wrong = 0, "File does not load"
	case applyMustSave:
		next, wrong = 2, "Not saved yet"
	case applyNoStore:
		next, wrong = 1, "No store chosen"
	default:
		next, wrong = 1, "Store not usable"
	}
	has := stepState{saved: !w.fresh && !w.dirty, unusable: w.opts.Apply == nil && w.opts.ApplyErr != ""}
	if w.opts.Apply != nil {
		has.store = style.SanitizeTerminal(w.storeLabel())
	}
	out := applySteps(width, next, wrong, said, has)
	if !w.canChooseStore() {
		return out
	}
	label := "Choose a store"
	if w.opts.Apply != nil || w.opts.ApplyErr != "" {
		label = "Choose another store"
	}
	return out + "\n\n" + widget.Button{ID: titleRegion + "s", Label: label, Key: "s", Main: true}.View()
}

// canChooseStore is whether s offers the stores: not while the file is broken,
// which Apply waits for anyway, and not under an apply.
func (w *workspace) canChooseStore() bool {
	return w.opts.Stores != nil && w.opts.UseStore != nil && w.loadErr == nil && !w.applying
}

// chooseStore asks for the stores and opens the dialog that waits for them.
func (w *workspace) chooseStore() tea.Cmd {
	ctx, cancel := context.WithCancel(w.ctx)
	w.storesGen++
	w.busy++
	gen, list := w.storesGen, w.opts.Stores
	fetch := func() tea.Msg {
		stores, err := list(ctx)
		return storesMsg{gen: gen, stores: stores, err: err}
	}
	current := ""
	if a := w.opts.Apply; a != nil {
		current = a.StoreID
	}
	st := newStack(w.sess, &storeWait{s: w.sess, gen: gen, current: current})
	opened := w.openOverlay(st, func(result any) tea.Cmd {
		cancel()
		if c, ok := result.(storeChoice); ok {
			return w.useStore(c)
		}
		return nil
	})
	return tea.Batch(opened, w.spin.Tick, fetch)
}

// storesArrived hands the list to the dialog waiting for it. With the dialog
// gone, or another asked for since, it is dropped.
func (w *workspace) storesArrived(msg storesMsg) tea.Cmd {
	w.busy--
	if msg.gen != w.storesGen || w.overlay == nil {
		return nil
	}
	return w.route(overlayPane, msg)
}

// useStore makes c the store Apply writes to, for this session. What was
// worked out against the store before goes with it.
func (w *workspace) useStore(c storeChoice) tea.Cmd {
	if a := w.opts.Apply; w.applying || a != nil && a.StoreID == c.id {
		return nil
	}
	a, why := w.opts.UseStore(c.id)
	if a == nil {
		return w.toast("could not use that store: "+why, true)
	}
	if old := w.opts.Apply; old != nil {
		name := old.StoreID
		if w.storeName != "" {
			name = style.SanitizeTerminal(w.storeName + " (" + old.StoreID + ")")
		}
		// After a lost server only r was offered, which goes with the store.
		if c := w.apply; c.resumeAt > 0 && len(c.resumeHow) == 0 {
			c.resumeHow = w.resumeCommand(c.resumeAt)
		}
		w.apply.leaveStore(old.StoreID, name)
	}
	dropped := w.selectionChanged("the store changed")
	w.opts.Apply, w.opts.ApplyErr = a, ""
	w.storeName, w.storeAsked = c.name, c.name != ""
	w.headApply()
	named := c.name
	if named == "" {
		named = c.id
	}
	return tea.Batch(dropped, w.applyShown(),
		w.done("Apply uses store "+named+" for this session"), w.storeChanged(a))
}

// applyShown is what showing the Apply pane does: the events of the file as it
// is now, and the first time, the store's name, looked up in the background.
func (w *workspace) applyShown() tea.Cmd {
	synced := w.syncApply()
	a := w.opts.Apply
	if a == nil || a.Name == nil || w.storeAsked {
		return synced
	}
	w.storeAsked = true
	ctx := w.ctx
	id := a.StoreID
	return tea.Batch(synced, func() tea.Msg { return storeNameMsg{id: id, name: a.Name(ctx)} })
}

// syncApply lists the saved file's events in the Apply pane again. A sample
// that changed takes its selection with it, which drops the plan. Nothing
// changes under an apply.
func (w *workspace) syncApply() tea.Cmd {
	if w.applyBlocked() != "" || w.applying {
		return nil
	}
	before := w.planKey()
	w.apply.setSamples(mapping.Events(w.savedDoc()))
	if w.planKey() != before {
		return w.selectionChanged("the selection changed")
	}
	return nil
}

// storeNamed takes the store's name for the pane's header.
func (w *workspace) storeNamed(msg storeNameMsg) tea.Cmd {
	// Another store may have been chosen while this was looked up.
	if a := w.opts.Apply; a == nil || msg.id != a.StoreID {
		return nil
	}
	w.storeName = msg.name
	// A server that did not answer is asked again when the pane is shown next.
	w.storeAsked = msg.name != ""
	w.headApply()
	return nil
}

// headApply tells the pane which store it is on.
func (w *workspace) headApply() {
	w.apply.header, w.apply.store = w.applyHeader(), ""
	if w.opts.Apply != nil {
		w.apply.store = style.SanitizeTerminal(w.storeLabel())
	}
}

// applyHeader is the store line: "store <name> (<id>) · profile <p>", the id
// alone until the name arrives. The name comes from the store, so the line is
// sanitized.
func (w *workspace) applyHeader() string {
	a := w.opts.Apply
	if a == nil {
		return ""
	}
	store := a.StoreID
	if w.storeName != "" {
		store = w.storeName + " (" + a.StoreID + ")"
	}
	line := "store " + store
	if a.Profile != "" {
		line += " · profile " + a.Profile
	}
	return style.SanitizeTerminal(line)
}

// applyBadge is the Apply pane's sidebar badge: a dash with no usable store,
// the writes and deletes of the plan on screen, how the last apply ended, else
// how many events are selected.
func (w *workspace) applyBadge() string {
	c := w.apply
	switch {
	case w.opts.Apply == nil:
		return "–"
	case c.plan != nil:
		return fmt.Sprintf("+%d −%d", c.plan.plan.Writes, c.plan.plan.Deletes)
	case c.outcome != "":
		return c.outcome
	}
	return strconv.Itoa(c.selected())
}

// applyRequested is what the Apply pane asked for: p, a or r.
func (w *workspace) applyRequested(r applyRequest) tea.Cmd {
	switch r {
	case requestPlan:
		return w.startPlan(1, false)
	case requestApply:
		return w.askApply()
	case requestResume:
		return w.startPlan(w.apply.resumeAt, true)
	case requestRetry:
		if p := w.apply.lost; p != nil {
			return w.startPlan(p.from, p.confirm)
		}
	}
	return nil
}

// planKey is what a plan depends on: the selected events' sample keys in
// order, a hash of w.file.Src, and the store ID. A plan whose key differs
// from the current one is dropped.
func (w *workspace) planKey() string {
	h := sha256.New()
	if w.file != nil {
		src := sha256.Sum256(w.file.Src)
		h.Write(src[:])
	}
	if a := w.opts.Apply; a != nil {
		h.Write([]byte(a.StoreID))
	}
	for _, e := range w.apply.events {
		if e.selected {
			key, _ := mapping.SampleKey(e.payload)
			h.Write([]byte("\x00" + key))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// planRefusal is why the pane cannot plan now, or "". Apply uses the saved
// file, so not while there are edits on top of it, or with no events to plan,
// or when the file on disk is no longer the one saved.
func (w *workspace) planRefusal() string {
	switch {
	case w.applyBlocked() != "":
		return w.applyBlocked()
	case w.dirty:
		return applyUnsaved
	case w.apply.selected() == 0:
		return "no events selected: space selects one"
	case w.changedOnDisk():
		return applyChangedOnDisk
	}
	return ""
}

// changedOnDisk is whether the file on disk is not the one loaded or saved.
// A file that cannot be read counts: Apply must not run on a guess.
func (w *workspace) changedOnDisk() bool {
	changed, err := w.file.ChangedOnDisk()
	return changed || err != nil
}

// startPlan plans the selected events from event from in the background,
// from the saved file. confirm asks to apply the plan once it lands, as a
// does.
func (w *workspace) startPlan(from int, confirm bool) tea.Cmd {
	if w.applying {
		return w.toast(applyRunning, true)
	}
	if why := w.planRefusal(); why != "" {
		return w.toast(why, true)
	}
	w.cancelPlanning()
	c := w.apply
	c.setPlan(nil)
	c.clearPlanErr()
	m, _, err := mapping.CompileSource(w.file.Src)
	if err != nil {
		c.planErr = sanitizedLines("the saved file does not compile: " + err.Error())
		return nil
	}
	events := c.selectedEvents()
	ctx, cancel := context.WithCancel(w.ctx)
	w.applyGen++
	gen, reader := w.applyGen, &notedReader{TupleReader: w.opts.Apply.Reader}
	feed := make(chan tea.Msg, 1)
	w.applyCancel, w.applyFeed = cancel, feed
	w.pending = &applyPlan{key: w.planKey(), from: from, confirm: confirm}
	w.confirmNext = confirm
	w.busy++
	c.progress("planning", 0, len(events)+1-from)
	run := func() tea.Msg {
		defer close(feed)
		p, err := mapping.PlanEvents(ctx, m, events, from, reader, func(done, total int) {
			offer(feed, planProgressMsg{gen: gen, done: done, total: total})
		})
		return planDoneMsg{gen: gen, plan: p, read: reader.read, readErr: reader.err, err: err}
	}
	return tea.Batch(w.spin.Tick, run, readFeed(feed))
}

// notedReader notes that a plan read the store, which it does only for what a
// rule's filter covers, and why a read failed.
type notedReader struct {
	mapping.TupleReader
	read bool
	err  error
}

func (r *notedReader) ReadTuples(ctx context.Context, filter language.TupleFilter) ([]language.Tuple, error) {
	r.read = true
	tuples, err := r.TupleReader.ReadTuples(ctx, filter)
	r.err = err
	return tuples, err
}

// planProgress moves the planning line on, and waits for the next.
func (w *workspace) planProgress(msg planProgressMsg) tea.Cmd {
	if msg.gen != w.applyGen || w.pending == nil {
		return nil
	}
	w.apply.progress("planning", msg.done, msg.total)
	return readFeed(w.applyFeed)
}

// planDone shows the plan that landed, or why there is none, unless a later
// run replaced it. A plan a or r asked for goes on to the question, but only
// where the user is waiting for it; a plan from p replaces the last report.
func (w *workspace) planDone(msg planDoneMsg) tea.Cmd {
	w.busy--
	if msg.gen != w.applyGen || w.pending == nil {
		return nil
	}
	p, confirm := w.pending, w.confirmNext
	w.endRun()
	c := w.apply
	c.idle()
	if msg.err != nil {
		// Only a failed read is asked about: an expression that runs out of
		// time looks like a server that did.
		if msg.readErr != nil {
			if f, ok := serverFailure(msg.readErr); ok {
				c.setPlanLost(f, p)
				return nil
			}
		}
		c.planErr = sanitizedLines(msg.err.Error())
		return nil
	}
	if w.planKey() != p.key {
		return w.toast("the plan was dropped: the events or the file changed", false)
	}
	// Its age counts from now, so a plan slow to make can still be confirmed.
	p.plan, p.read, p.at = msg.plan, msg.read, w.now()
	c.setPlan(p)
	switch {
	case !confirm:
		c.clearResume()
	case w.atApplyRoot():
		return w.askApply()
	default:
		// The user is typing, or elsewhere: a question opening there would
		// take their next y.
		return w.toast("the plan is ready: a applies it", false)
	}
	return nil
}

// atApplyRoot is whether the user is at the Apply pane's root with nothing
// else taking the keys: the only place the question may open by itself.
func (w *workspace) atApplyRoot() bool {
	return w.overlay == nil && !w.help && w.pal == nil && w.focus == shell.FocusPanel && w.active == paneApply &&
		w.stacks[paneApply].Depth() == 1 && !w.typing()
}

// cancelPlanning stops the plan in flight, whose result then arrives late.
// It reports whether there was one.
func (w *workspace) cancelPlanning() bool {
	if w.pending == nil {
		return false
	}
	w.endRun()
	w.applyGen++
	w.apply.idle()
	return true
}

// endRun forgets the run in flight, releasing its context.
func (w *workspace) endRun() {
	if w.applyCancel != nil {
		w.applyCancel()
	}
	w.applyCancel, w.applyFeed, w.applying, w.pending, w.confirmNext = nil, nil, false, nil, false
}

// dropPlan forgets the plan on screen, or the one being made, and why the
// last one failed, because why: what they were made from changed. It says so
// when there was a plan. The resume point stays: a save is how a failed rule
// gets fixed before r. An apply that is running is left alone: it sends the
// plan that was confirmed, and its report says how far it got.
func (w *workspace) dropPlan(why string) tea.Cmd {
	if w.applying {
		return nil
	}
	c := w.apply
	planning := w.cancelPlanning()
	had := planning || c.plan != nil
	c.setPlan(nil)
	c.clearPlanErr()
	if !had {
		return nil
	}
	return w.toast("the plan was dropped: "+why, false)
}

// selectionChanged is another set of events selected: the plan goes, and the
// resume point with it, since r counts the events it failed on.
func (w *workspace) selectionChanged(why string) tea.Cmd {
	if w.applying {
		return nil
	}
	w.apply.clearResume()
	w.apply.unsure = 0
	return w.dropPlan(why)
}

// readyToApply is the checks a plan passes before the question opens and
// again before it runs: still the plan on screen, of the saved file and the
// selection as they are, with something to change, and fresh. When it is
// not, cmd says why, drops the plan, or plans again.
func (w *workspace) readyToApply(p *applyPlan) (cmd tea.Cmd, ok bool) {
	switch {
	case w.apply.plan != p:
		return nil, false
	case p.plan.Writes+p.plan.Deletes == 0:
		return w.toast("nothing to change", true), false
	case w.dirty:
		return w.toast(applyUnsaved, true), false
	case w.changedOnDisk():
		return w.dropPlan(applyChangedOnDisk), false
	case w.planKey() != p.key:
		return w.dropPlan("the events or the file changed"), false
	case w.now().Sub(p.at) > planMaxAge:
		return tea.Batch(w.toast("the plan is over five minutes old: planning it again", false),
			w.startPlan(p.from, true)), false
	}
	return nil, true
}

// askApply is a: the question, in the words of the CLI's prompt, on the plan on
// screen. Only y applies it.
func (w *workspace) askApply() tea.Cmd {
	p := w.apply.plan
	if p == nil || w.applying {
		return nil
	}
	if cmd, ok := w.readyToApply(p); !ok {
		return cmd
	}
	a := w.opts.Apply
	q := mapping.ApplyQuestion(p.plan.Writes, p.plan.Deletes, style.SanitizeTerminal(w.storeName),
		style.SanitizeTerminal(a.StoreID))
	what := strings.TrimSuffix(strings.TrimPrefix(q, "Apply "), "?") + "."
	return w.openOverlay(newStack(w.sess, newConfirm(w.sess, "Apply this plan?", what, "apply")), func(result any) tea.Cmd {
		if result != true {
			return nil
		}
		return w.startApply(p)
	})
}

// startApply sends p, the plan the user said y to, in the background.
func (w *workspace) startApply(p *applyPlan) tea.Cmd {
	if cmd, ok := w.readyToApply(p); !ok {
		return cmd
	}
	ctx, cancel := context.WithCancel(w.ctx)
	w.applyGen++
	gen, plan := w.applyGen, p.plan
	feed := make(chan tea.Msg, 1)
	w.applyCancel, w.applyFeed, w.applying = cancel, feed, true
	w.busy++
	c := w.apply
	c.clearResume()
	c.clearPlanErr()
	c.applying = true
	c.progress("applying", 0, len(plan.Events))
	// A stop cancels ctx, which Execute checks before each request. The
	// request in flight runs on the workspace's context instead, so it
	// finishes rather than being cut off halfway.
	writer := &inFlight{ctx: w.ctx, w: w.opts.Apply.Writer}
	if newRun := w.opts.Apply.NewRun; newRun != nil {
		writer.w = newRun()
	}
	run := func() tea.Msg {
		defer close(feed)
		n, err := mapping.Execute(ctx, plan, writer, func(done, total int) {
			offer(feed, applyProgressMsg{gen: gen, done: done, total: total})
		})
		return applyDoneMsg{gen: gen, applied: n, wrote: writer.wrote, err: err}
	}
	return tea.Batch(w.spin.Tick, run, readFeed(feed))
}

// applyProgress moves the applying line on, and waits for the next.
func (w *workspace) applyProgress(msg applyProgressMsg) tea.Cmd {
	if msg.gen != w.applyGen || !w.applying {
		return nil
	}
	w.apply.progress("applying", msg.done, msg.total)
	return readFeed(w.applyFeed)
}

// applyDone reports how the apply ended: a toast when every event was sent,
// or else the CLI's report and the offer to resume.
func (w *workspace) applyDone(msg applyDoneMsg) tea.Cmd {
	w.busy--
	if msg.gen != w.applyGen || !w.applying {
		return nil
	}
	w.endRun()
	c := w.apply
	p := c.plan
	c.applying = false
	c.idle()
	c.setPlan(nil)
	if slices.ContainsFunc(p.plan.Events[:msg.applied], func(ep mapping.EventPlan) bool { return ep.Index == c.unsure }) {
		c.unsure = 0
	}
	// An older record of the store holds until something is written to it, or
	// a run goes through, changes or none.
	if msg.wrote || msg.err == nil {
		c.forgetRuns(w.opts.Apply.StoreID)
	}
	if msg.err == nil {
		c.outcome = icons.I().Check
		// The plan stays under its outcome, so that the write is seen.
		c.setReport(sanitizedLines(fmt.Sprintf("%s Written: %s, %s to %s.", icons.I().Check,
			mapping.Plural(p.plan.Writes, "write"), mapping.Plural(p.plan.Deletes, "delete"), w.storeLabel())), 0, nil)
		c.sent = p.plan
		return w.done(mapping.SentLine(p.plan, w.storeLabel()))
	}
	c.outcome = icons.I().Cross
	if f, ok := serverFailure(msg.err); ok {
		c.setLost(f, p.plan, msg.applied)
	} else {
		c.setReport(w.applyReport(p.plan, msg.applied, msg.err))
	}
	// What is left of it can fit in one request, and look untouched when a
	// later try of that fails.
	if ep := p.plan.Events[msg.applied]; msg.wrote && !ep.Atomic {
		c.unsure = ep.Index
	}
	return nil
}

// stopApply is ctrl+c or q while applying: Execute returns before its next
// request, and the report says what landed. Nothing quits until then.
func (w *workspace) stopApply() tea.Cmd {
	w.applyCancel()
	return w.toast("stopping after the request in flight", false)
}

// applyReport is how an apply that did not finish ended, worded as the CLI
// reports it (reportApplyFailure): what was applied, why it stopped, the
// hints, then the event to resume from and the CLI command that does.
func (w *workspace) applyReport(p *mapping.Plan, applied int, err error) (report []string, resumeAt int, how []string) {
	a := w.opts.Apply
	ep := p.Events[applied]
	failed := ep.Index
	done := mapping.AppliedSoFar(p, applied)
	if errors.Is(err, context.Canceled) {
		text := fmt.Sprintf("%s; stopped before event %d finished", done, failed)
		if !ep.Atomic {
			text += " (it may be partly written)"
		}
		report = []string{text}
	} else {
		msg := strings.TrimPrefix(err.Error(), fmt.Sprintf("event %d: ", failed))
		report = []string{fmt.Sprintf("%s; event %d failed: %s", done, failed, msg)}
		if !ep.Atomic {
			report = append(report, fmt.Sprintf("event %d goes out in several requests and may be partly written", failed))
		}
		if a.Hints != nil {
			report = append(report, a.Hints(err)...)
		}
	}
	// An earlier try may have got through, whatever stopped this one.
	if w.apply.unsure != 0 {
		report[0] = strings.TrimPrefix(report[0], "no events applied; ")
	}
	if w.apply.unsure == failed {
		report = append(report, mayBeApplied(failed))
	}
	return sanitizedLines(report...), failed, w.resumeCommand(failed)
}

// resumeCommand is the CLI command that resumes from event, then what it needs.
func (w *workspace) resumeCommand(event int) []string {
	a, file := w.opts.Apply, w.apply.eventsFile()
	how := []string{a.Resume(w.path, file, event)}
	if strings.Contains(how[0], "--model-id "+ModelIDPlaceholder) {
		how = append(how, "put the store's latest model ID for "+ModelIDPlaceholder+", which this lists:", a.ListModels)
	}
	if file == "" {
		how = append(how, "put the selected events in a file first")
	}
	return sanitizedLines(how...)
}

// storeLabel is the store as the success toast names it: its name, or its ID
// until the name is known.
func (w *workspace) storeLabel() string {
	if name := style.SanitizeTerminal(w.storeName); name != "" {
		return name
	}
	return w.opts.Apply.StoreID
}

// sanitizedLines is lines split at their newlines, each made safe to draw and
// with the secrets in any address an error quotes hidden. They are hidden
// before the split, since one can run over a newline.
func sanitizedLines(lines ...string) []string {
	var out []string
	for _, l := range lines {
		for _, part := range strings.Split(apilog.RedactText(l), "\n") {
			out = append(out, style.SanitizeTerminal(part))
		}
	}
	return out
}

// readFeed waits for a run's next progress message: nothing once the run is
// over.
func readFeed(feed <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg { return <-feed }
}

// offer puts msg on feed unless the last one is still unread. Progress can
// skip a step, and the run must never wait on the screen.
func offer(feed chan<- tea.Msg, msg tea.Msg) {
	select {
	case feed <- msg:
	default:
	}
}

// inFlight is the writer an apply sends through. Each request runs on ctx,
// which a stop does not cancel, so the request in flight when ctrl+c is
// pressed finishes; Execute's own context, which the stop does cancel, keeps
// the next one from starting.
type inFlight struct {
	ctx context.Context
	w   mapping.TupleWriter
	// wrote is whether a request may have changed the store: one that went
	// through, or whose answer may be what was lost, and not the write.
	wrote bool
}

func (f *inFlight) Write(_ context.Context, writes, deletes []language.Tuple) error {
	err := f.w.Write(f.ctx, writes, deletes)
	if err == nil {
		f.wrote = true
	} else if lost, ok := serverFailure(err); ok && !lost.unsent {
		f.wrote = true
	}
	return err
}
