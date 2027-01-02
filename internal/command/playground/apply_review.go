package playground

// Writing a model is quiet unless it leaves something behind: loaded tuples
// stop fitting, types or relations that go, or assertions, which belong to
// the version they were written on. Then it is shown first. An older version
// written as the newest is always shown, beside the newest one.

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/openfga/openfga/pkg/typesystem"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeldiff"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// misfitsShown is how many of the tuples that stop fitting the review names.
const misfitsShown = 5

// applyReview is what a write of the editor's model would leave behind.
type applyReview struct {
	connGen          int
	storeID, modelID string // what was compared with
	latest           bool   // modelID was the store's newest
	named            bool   // the store named a newer one when it was loaded

	// With an older version open the newest one is read, and only it.
	gen     int // of that read
	reading bool
	unread  bool
	moved   bool                          // it is about another version than the open one
	gone    []string                      // what the newest has and next does not
	written *openfgav1.AuthorizationModel // next, to set beside the newest

	compared bool // the open version could be read
	changes  []modeldiff.Entry

	tuplesRead     bool
	checked        int
	partial        bool // the store may hold more than was checked
	misfits        []openfga.TupleKey
	next           *openfga.AuthorizationModel // what would be written
	assertionsRead bool
	waited         bool                // they were not read when it opened
	assertions     []openfga.Assertion // the open version's
	fit            int                 // how many of them the new model takes
	copy           bool
	scroll         int
}

// needed reports whether there is anything to look at before the write.
func (r applyReview) needed() bool {
	removed := slices.ContainsFunc(r.changes, func(e modeldiff.Entry) bool {
		return e.Kind == modeldiff.TypeRemoved || e.Kind == modeldiff.RelationRemoved
	})
	// Unread ones may be there.
	return !r.latest || removed || len(r.misfits) > 0 || !r.assertionsRead || len(r.assertions) > 0
}

// reviewApply compares the editor's model with the open one, using only what is
// loaded. It is nil when the write needs no look.
func (m Model) reviewApply() *applyReview {
	if m.modelID == "" {
		return nil
	}
	next, err := modeltest.LoadModelBytes([]byte(m.editor.Value()))
	if err != nil {
		return nil // the write says why
	}
	r := &applyReview{
		connGen: m.connGen, storeID: m.storeID, modelID: m.modelID, latest: m.modelIsLatest, named: m.modelIsOlder, written: next.Proto,
		tuplesRead: m.tuplesLoaded, partial: m.tuplesCapped || m.tupleFilters.applied.Active(),
		next: next.SDK, waited: !m.assertionsKnown(),
	}
	if m.modelDSL != "" {
		// Parsed only as far as comparing needs: the check is made on the key.
		if was, err := transformer.TransformDSLToProto(m.modelDSL); err == nil {
			res := modeldiff.Diff(&optimize.Model{Proto: was}, &optimize.Model{Proto: next.Proto})
			r.compared = true
			r.changes = slices.Concat(res.Breaking, res.Changed, res.Added)
		}
	}
	fits := tupleFitter(next.SDK)
	if r.tuplesRead {
		// Against the newest version only what stops fitting counts: what never
		// fitted would otherwise bring the review up on every edit. An older
		// version is not what the tuples were written for.
		var before func(openfga.TupleKey) bool
		if r.latest && r.compared {
			// The old model is loaded in full only once a tuple needs it.
			var old func(openfga.TupleKey) bool
			before = func(k openfga.TupleKey) bool {
				if old == nil {
					was, err := modeltest.LoadModelBytes([]byte(m.modelDSL))
					if err != nil {
						old = func(openfga.TupleKey) bool { return true }
					} else {
						old = tupleFitter(was.SDK)
					}
				}
				return old(k)
			}
		}
		r.checked = len(m.tuples)
		for _, t := range m.tuples {
			if !fits(t.Key) && (before == nil || before(t.Key)) {
				r.misfits = append(r.misfits, t.Key)
			}
		}
	}
	if m.assertionsKnown() {
		r.take(m.assertions)
	}
	if !r.needed() {
		return nil
	}
	return r
}

// newestModelMsg is the store's newest model, read for the review.
type newestModelMsg struct {
	gen     int
	id, dsl string
	err     error
}

// readNewest asks for the store's newest model for the open review. One this
// program has in memory may have been passed since.
func (m *Model) readNewest() tea.Cmd {
	m.newestGen++
	r := *m.review
	r.gen, r.reading, r.unread, r.moved = m.newestGen, true, false, false
	m.review = &r
	m.beginLoad()
	ctx, cl, storeID, gen := m.reqCtx, m.client, m.storeID, m.newestGen
	return func() tea.Msg {
		newest, err := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(storeID))
		if err != nil {
			return newestModelMsg{gen: gen, err: err}
		}
		return newestModelMsg{gen: gen, id: newest.ID, dsl: modelToDSL(newest)}
	}
}

// takeNewest puts the newest model into the review that asked for it.
func (m Model) takeNewest(msg newestModelMsg) (tea.Model, tea.Cmd) {
	m.endLoad()
	if m.review == nil || m.review.gen != msg.gen {
		return m, nil
	}
	r := *m.review
	r.reading = false
	// What it was about went meanwhile: the next key looks again.
	if !m.reviewHolds(&r) {
		r.unread, r.moved = true, true
		m.keepFocus(func() { m.review = &r })
		return m, nil
	}
	m.heard(msg.err)
	// It was not older after all: whether it was the newest was never learned.
	if msg.err == nil && msg.id == r.modelID {
		m.modelIsLatest, m.modelIsOlder, m.modelFollows = true, false, true
		m.review = nil
		return m.applyEditor()
	}
	was, err := transformer.TransformDSLToProto(msg.dsl)
	if r.unread = msg.err != nil || err != nil; !r.unread {
		r.gone = goneWords(modeldiff.Diff(&optimize.Model{Proto: was}, &optimize.Model{Proto: r.written}))
	}
	m.keepFocus(func() { m.review = &r })
	return m, nil
}

// goneWords names what the old side of res has and the new one does not. A
// definition that differs is one of them: the newest one goes.
func goneWords(res modeldiff.Result) []string {
	var out []string
	for _, e := range slices.Concat(res.Breaking, res.Changed) {
		var s string
		switch e.Kind {
		case modeldiff.TypeRemoved:
			s = "type " + e.Type
		case modeldiff.RelationRemoved:
			s = "relation " + e.Type + "#" + e.Relation
		case modeldiff.DirectTypeRemoved:
			s = e.User + " as a user of " + e.Type + "#" + e.Relation
		case modeldiff.RewriteChanged:
			s = "the newest definition of " + e.Type + "#" + e.Relation
		case modeldiff.ConditionRemoved:
			s = "condition " + e.Condition
		case modeldiff.ConditionParamRemoved, modeldiff.ConditionParamTypeChanged,
			modeldiff.ConditionParamAdded, modeldiff.ConditionExpressionChanged:
			s = "the newest definition of condition " + e.Condition
		default:
			continue
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// assertionsKnown reports whether the open version's assertions are read, and
// no write that changes them is out.
func (m Model) assertionsKnown() bool {
	return m.assertionsLoaded && !m.assertionsWriting && m.assertModelID == m.modelID && m.loadErr[secAssertions] == nil
}

// readAssertions asks for them, so that a write knows what it would leave
// behind. It is nil when they are read or on their way: a write reloads them.
func (m *Model) readAssertions() tea.Cmd {
	if m.storeID == "" || m.modelID == "" || m.assertionsKnown() || m.assertionsWriting || m.sectionLoading(secAssertions) {
		return nil
	}
	m.beginLoad()
	m.assertLoadGen++
	return m.loadAssertions(m.modelID)
}

// take notes the open version's assertions and which of them can be copied.
func (r *applyReview) take(list []openfga.Assertion) {
	r.assertionsRead, r.assertions, r.fit = true, slices.Clone(list), 0
	types := conditionTypes(r.next)
	for _, a := range r.assertions {
		if fitsModel(r.next, types, a) {
			r.fit++
		}
	}
	r.copy = r.fit > 0
}

// taking is r with the assertions it was still waiting for, on a copy so that
// the model before keeps its own.
func (r *applyReview) taking(modelID string, list []openfga.Assertion) *applyReview {
	if r == nil || r.assertionsRead || r.modelID != modelID {
		return r
	}
	next := *r
	next.take(list)
	return &next
}

// offerAssertions puts them into a question that waited for them. One whose
// write is out keeps what it said when it was sent.
func (m *Model) offerAssertions() {
	if !m.assertionsKnown() || m.modelApplying {
		return
	}
	m.keepFocus(func() {
		m.review = m.review.taking(m.modelID, m.assertions)
		m.opt.carry = m.opt.carry.taking(m.modelID, m.assertions)
	})
}

// tupleFitter reports whether model takes a tuple: what the write form asks of
// one, and of its condition what a contextual tuple is asked. Tuples alike in
// everything but their ids get one answer, so it is worked out once.
func tupleFitter(model *openfga.AuthorizationModel) func(openfga.TupleKey) bool {
	probe := Model{graph: fga.ParseModel(model)}
	types := conditionTypes(model)
	check := func(k openfga.TupleKey) bool {
		if _, misfit := probe.tupleMisfit(k); misfit != "" {
			return false
		}
		return fitsModel(model, types, openfga.Assertion{
			TupleKey:         openfga.CheckRequestTupleKey{User: k.User, Relation: k.Relation, Object: k.Object},
			ContextualTuples: []openfga.TupleKey{k},
		})
	}
	seen := map[[5]string]bool{}
	return func(k openfga.TupleKey) bool {
		if k.Condition != nil && len(k.Condition.Context) > 0 {
			return check(k)
		}
		name, member, _ := strings.Cut(k.User, "#")
		userType, id, _ := strings.Cut(name, ":")
		if id != "*" {
			id = ""
		}
		objectType, _, _ := strings.Cut(k.Object, ":")
		condition := ""
		if k.Condition != nil {
			condition = k.Condition.Name
		}
		shape := [5]string{userType + id, member, k.Relation, objectType, condition}
		fits, ok := seen[shape]
		if !ok {
			fits = check(k)
			seen[shape] = fits
		}
		return fits
	}
}

// conditionTypes is typeSystemOf for a model that has a context to judge; to
// build it is most of the cost of a review.
func conditionTypes(model *openfga.AuthorizationModel) *typesystem.TypeSystem {
	if len(model.Conditions) == 0 {
		return nil
	}
	return typeSystemOf(model)
}

// shownReview is the review on screen, nil with none.
func (m Model) shownReview() *applyReview {
	if !m.editorOpen {
		return nil
	}
	return m.review
}

// handleReviewApplyKey answers the open review.
func (m Model) handleReviewApplyKey(key string) (tea.Model, tea.Cmd) {
	// Changed on a copy: the model before this key keeps its own.
	next := *m.review
	m.review = &next
	r := m.review
	switch key {
	case "esc", "n":
		m.review = nil
	case "c":
		if r.fit > 0 {
			r.copy = !r.copy
		}
	case "enter", "ctrl+s":
		// An older version takes "y": neither ↵ nor a second ctrl+s writes it.
		if r.latest {
			return m.writeReviewed(r)
		}
	case "y":
		if !r.latest && !r.reading {
			return m.writeReviewed(r)
		}
	case "r":
		if r.unread {
			if !m.reviewHolds(r) {
				m.review = nil
				return m.applyEditor()
			}
			return m, m.readNewest()
		}
	case "j":
		m.scrollMessageDialog("down")
	case "k":
		m.scrollMessageDialog("up")
	case "ctrl+d":
		m.scrollMessageDialog("pgdown")
	case "ctrl+u":
		m.scrollMessageDialog("pgup")
	default:
		m.scrollMessageDialog(key)
	}
	return m, nil
}

// reviewHolds reports whether what r compared with is still what is open.
func (m Model) reviewHolds(r *applyReview) bool {
	return r.connGen == m.connGen && r.storeID == m.storeID && r.modelID == m.modelID
}

// writeReviewed is the write the review was about.
func (m Model) writeReviewed(r *applyReview) (tea.Model, tea.Cmd) {
	m.review = nil
	// Something landed under it: look again.
	if !m.reviewHolds(r) {
		return m.applyEditor()
	}
	return m.writeModel(r)
}

// buttons are the review's, the way out last.
func (r applyReview) buttons() []widget.Button {
	apply, out := widget.Button{ID: "type:enter", Label: "Apply", Main: true}, widget.Button{ID: "type:esc", Label: "Back"}
	if !r.latest {
		apply.ID, apply.Disabled, out.Label = "type:y", r.reading, "Cancel"
	}
	return append(r.copyButtons(), apply, out)
}

// counts is the review in one line, for a window that shows little more.
func (r applyReview) counts() string {
	var parts []string
	removed := 0
	for _, e := range r.changes {
		if e.Kind == modeldiff.TypeRemoved || e.Kind == modeldiff.RelationRemoved {
			removed++
		}
	}
	if n := len(r.gone); n > 0 {
		parts = append(parts, plural(n, "thing")+" will be gone")
	} else if removed > 0 && r.latest {
		parts = append(parts, itoa(removed)+" removed")
	}
	switch n := len(r.misfits); {
	case n == 1:
		parts = append(parts, "1 tuple doesn't fit")
	case n > 1:
		parts = append(parts, itoa(n)+" tuples don't fit")
	}
	switch {
	case !r.assertionsRead:
		parts = append(parts, "assertions not read")
	case len(r.assertions) > 0:
		parts = append(parts, plural(len(r.assertions), "assertion"))
	}
	return strings.Join(parts, " · ")
}

// copyButtons is the box that asks for the copy, none where nothing fits.
func (r applyReview) copyButtons() []widget.Button {
	if r.fit == 0 {
		return nil
	}
	box := "[ ] "
	if r.copy {
		box = "[x] "
	}
	return []widget.Button{{ID: "type:c", Label: box + "Copy " + plural(r.fit, "assertion")}}
}

// older reports whether modelID is known to be older than the store's newest:
// the store said so when it was loaded, or the newest has been read since.
func (r *applyReview) older() bool {
	return !r.latest && (r.named || !r.reading && !r.unread)
}

// body is the review's text, in the theme in use. A small window starts with the
// counts, as the rest is below the fold.
func (r applyReview) body(small bool) string {
	var out []string
	head := func(s string) {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render(s))
	}
	plain := func(s string) { out = append(out, viz.Fg(style.Fg, s)) }
	faint := func(s string) { out = append(out, viz.Fg(style.Muted, s)) }

	if small {
		if c := r.counts(); c != "" {
			out = append(out, viz.Fg(style.Amber, c))
		}
	}
	if r.latest {
		plain("Apply writes a new version. The old one stays.")
		head("Changes")
	} else {
		opened := "You opened version " + midElide(safeText(r.modelID)) + "."
		switch {
		case r.reading:
			plain(opened)
			faint("Reading the newest version…")
		case r.moved:
			plain(opened)
			out = append(out, viz.Fg(style.Amber, "The open version changed meanwhile, so what will be gone is not known. r looks again."))
		case r.unread:
			plain(opened)
			out = append(out, viz.Fg(style.Amber, "The newest version could not be read, so what will be gone is not known. r tries again."))
		case len(r.gone) == 0:
			plain(opened + " No type, relation or condition of the newest version will be gone.")
		default:
			plain(opened + " The newest version has these, and they will be gone:")
			for _, line := range r.gone {
				out = append(out, viz.Fg(style.Red, safeText(line)))
			}
		}
		if r.older() {
			head("Changes from the older version you opened")
		} else {
			head("Changes from the version you opened")
		}
	}
	switch {
	case !r.compared:
		faint("The open version can't be read, so they are not listed.")
	case len(r.changes) == 0:
		faint("No type or relation changes.")
	}
	for _, e := range r.changes {
		line := safeText(changeWords(e))
		if removesSomething(e.Kind) {
			out = append(out, viz.Fg(style.Red, line))
		} else {
			plain(line)
		}
	}

	head("Tuples")
	loaded := plural(r.checked, "loaded tuple")
	switch n := len(r.misfits); {
	case !r.tuplesRead:
		faint("The tuples were not read, so none were checked.")
	case r.checked == 0:
		faint("No tuples are loaded.")
	case n == 0 && r.latest:
		plain("No loaded tuple stops fitting.")
	case n == 0:
		plain("Every loaded tuple fits the new model.")
	default:
		var verb string
		switch {
		case r.latest && n == 1:
			verb = "no longer fits"
		case r.latest:
			verb = "no longer fit"
		case n == 1:
			verb = "doesn't fit the new model"
		default:
			verb = "don't fit the new model"
		}
		which := itoa(n) + " of the " + loaded
		kept := "They are not deleted, but the new version does not count them."
		if n == 1 {
			kept = "It is not deleted, but the new version does not count it."
			if r.checked == 1 {
				which = "The loaded tuple"
			}
		}
		out = append(out, viz.Fg(style.Amber, which+" "+verb+":"))
		for _, k := range r.misfits[:min(n, misfitsShown)] {
			plain("  " + safeText(fga.FormatTuple(k)))
		}
		if n > misfitsShown {
			faint("  and " + itoa(n-misfitsShown) + " more")
		}
		faint(kept)
	}
	if r.tuplesRead && r.partial {
		was := "were"
		if r.checked == 1 {
			was = "was"
		}
		faint("Only the " + loaded + " " + was + " checked.")
	}

	if lines := r.assertionLines(); len(lines) > 0 {
		head("Assertions")
		out = append(out, lines...)
	}
	return strings.Join(out, "\n")
}

// assertionLines is what a write does with the open version's assertions, none
// where it is known that there are none.
func (r applyReview) assertionLines() []string {
	plain := func(s string) string { return viz.Fg(style.Fg, s) }
	faint := func(s string) string { return viz.Fg(style.Muted, s) }
	n := len(r.assertions)
	switch {
	case !r.assertionsRead:
		return []string{faint("The assertions of this version were not read, so they can't be copied here. They stay on it.")}
	case n == 0 && !r.waited:
		return nil
	case n == 0:
		return []string{plain("This version has no assertions.")}
	}
	saved := " are saved with the old version."
	if n == 1 {
		saved = " is saved with the old version."
	}
	out := []string{plain(plural(n, "assertion") + saved)}
	switch {
	case r.fit == 0 && n == 1:
		return append(out, faint("It does not fit the new model."))
	case r.fit == 0:
		return append(out, faint("None of them fits the new model."))
	case r.fit == n && n == 1:
		return append(out, faint("It fits the new model."))
	case r.fit == n:
		return append(out, faint("All of them fit the new model."))
	case r.fit == 1:
		return append(out, faint("1 of them fits the new model."))
	}
	return append(out, faint(itoa(r.fit)+" of them fit the new model."))
}

// assertionRow is assertionLines in one row, for a window with no more.
func (r applyReview) assertionRow() string {
	n := len(r.assertions)
	switch {
	case !r.assertionsRead:
		return viz.Fg(style.Muted, "Assertions were not read.")
	case n == 0:
		return viz.Fg(style.Fg, "No assertions.")
	}
	verb := " fit."
	if r.fit == 1 {
		verb = " fits."
	}
	return viz.Fg(style.Fg, itoa(r.fit)+" of "+plural(n, "assertion")+verb)
}

// changeWords is one difference between the models, in words.
func changeWords(e modeldiff.Entry) string {
	if e.Kind == modeldiff.RewriteChanged {
		return e.Type + "#" + e.Relation + " is defined differently"
	}
	return strings.ReplaceAll(e.Detail, "`", "")
}

// removesSomething reports whether a difference of this kind takes something
// away, so that it is drawn red.
func removesSomething(kind string) bool {
	switch kind {
	case modeldiff.TypeRemoved, modeldiff.RelationRemoved, modeldiff.DirectTypeRemoved, modeldiff.ConditionRemoved:
		return true
	}
	return false
}

// modelCopy is how the copy that follows a write ended.
type modelCopy struct {
	copied, dropped, kept int
	err                   error
}

// applyAndCopyCmd writes the model and then, only if that succeeded, copies
// from onto the new version. behind and wasLatest go back with the answer, for
// appliedWords.
func applyAndCopyCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, dsl string, from []openfga.Assertion, behind int, wasLatest bool) tea.Cmd {
	apply := applyModelCmd(ctx, cl, origin, dsl)
	return func() tea.Msg {
		msg, ok := apply().(modelAppliedMsg)
		if !ok {
			return msg
		}
		msg.sent, msg.behind, msg.wasLatest = dsl, behind, wasLatest
		if msg.err == nil && len(from) > 0 {
			var c modelCopy
			_, c.copied, c.dropped, c.kept, c.err = copyAssertions(ctx, cl, origin.storeID, msg.modelID, from)
			msg.copy = &c
		}
		return msg
	}
}

// appliedWords says what a write did with the assertions it was to leave behind
// or bring along, and whether that went wrong.
func appliedWords(msg modelAppliedMsg) (string, bool) {
	const wrote = "Wrote a new version"
	c := msg.copy
	switch {
	case c != nil && c.err != nil:
		how := "They stay on the older version (m switches)."
		if msg.wasLatest {
			how = "c in Assertions copies them."
		}
		// The server ends its message how it likes.
		return wrote + ". " + strings.TrimRight(copyFailedWords(c.err), ".") + ". " + how, true
	case c != nil:
		said := wrote + ". " + copiedWords(c.copied, c.dropped, c.kept)
		if c.dropped > 0 {
			said += " The old version keeps all of them (m switches)."
		}
		return said, false
	case msg.behind == 1:
		return wrote + ". 1 assertion stays on the old one (m switches)", false
	case msg.behind > 1:
		return wrote + ". " + itoa(msg.behind) + " assertions stay on the old one (m switches)", false
	}
	if msg.origin.modelID == "" {
		return "Wrote the model", false
	}
	return wrote + "; the old one stays (m switches)", false
}
