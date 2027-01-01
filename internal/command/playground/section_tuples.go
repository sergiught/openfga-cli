package playground

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

func tuplesUI() sectionUI {
	return sectionUI{noun: "tuple", actions: tupleActions, body: tuplesBody, panel: tuplesPanel, keys: tuplesKeys}
}

func tupleActions() []action {
	// "A" is in the list twice: the status row names it only right after a
	// write, ? and the palette for as long as there is a last one.
	again := action{key: "A", name: "Write another tuple", words: "add again next", help: [2]string{"A", "write another like the last"}, run: Model.writeAnother}
	offered, later := again, again
	offered.label, offered.when = "another like it", offeringAnother
	later.when = func(m Model) bool { return !m.offerAgain && canWriteAnother(m) }
	return slices.Concat([]action{
		// First, so a narrow status row still names it when only a part is loaded.
		{key: "f", label: "server filter", name: "Server filter", words: "search find query", help: [2]string{"f", "server filter"}, when: capped, anywhere: capped},
		listRows("↑↓", "move"),
	}, detailRow(), []action{
		{key: "a", label: "add", name: "Add tuple", words: "new create write", help: [2]string{"a", "add"}, at: inTitle, main: true, when: hasStore, anywhere: hasStore},
		offered,
		{key: "d", label: "delete", name: "Delete the tuple", words: "remove", help: [2]string{"d", "delete"}, on: onSelected, at: inPanel, danger: true, when: hasStore},
		{key: "c", label: "check", name: "Check this tuple", words: "query test", help: [2]string{"c", "check the selected tuple"}, on: onSelected, at: inPanel, main: true, panelKey: true, when: hasStore},
		{key: "C", name: "Who can access this object", words: "list users query", help: [2]string{"C", "list who has access"}, on: onSelected, panelKey: true, when: hasStore},
		filterRows("filter the loaded rows"),
		{key: "f", label: "server filter", name: "Server filter", words: "search find query", help: [2]string{"f", "server filter"}, when: notCapped, anywhere: notCapped},
		{key: "u", label: "undo", name: "Undo the last tuple delete", words: "restore put back", help: [2]string{"u", "put the deleted tuple back"}, when: canUndo, anywhere: canUndo, run: Model.undoDelete},
		later,
		{key: "F", name: "Clear the server filter", words: "show all reset", help: [2]string{"F", "clear the server filter"}, when: filtered, run: Model.clearTupleFilter},
	}, compactToggle(func(m Model) bool { return hasStore(m) && !m.splitNarrow() }), []action{
		{key: "r", label: "reload", quiet: true, name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: func(m Model) bool { return hasStore(m) && idle(secTuples)(m) }},
		{key: "y", label: "copy", quiet: true, name: "Copy the tuple", words: "clipboard yank", help: [2]string{"y", "copy the tuple"}, on: onSelected, at: inPanel},
	})
}

func tuplesBody(m Model, w, _ int) (body string) {
	switch {
	case m.waiting(secTuples) && m.storeID != "" && len(m.tuples) == 0:
		body = m.sectionLoadingLine("loading tuples…", w)
	case len(m.tuples) == 0:
		body = m.tupleEmptyBody()
	case m.cutFindMissed():
		// "/" looks at what was loaded; the tuple may be past it. While it is
		// being typed, "f" is a letter of it.
		keys := "f"
		if m.tuplesList.SettingFilter() {
			keys = "enter, then f"
		}
		// In the column the rows' text starts in, past the selection bar.
		const lead = "  "
		text := ansi.Wordwrap("Not in the first "+itoa(len(m.tuples))+": "+keys+" opens the server filter", max(w-len(lead), 1), "")
		body = lead + style.Faint.Render(strings.ReplaceAll(text, "\n", "\n"+lead))
	default:
		body = m.tuplesList.View()
	}
	return body
}

// cutFindMissed is whether "/" found nothing in a list that holds only part of
// the store's tuples.
func (m Model) cutFindMissed() bool {
	return m.tuplesCapped && len(m.tuplesList.Model.VisibleItems()) == 0 && m.tuplesList.Model.FilterValue() != ""
}

func tuplesPanel(m Model, w, _ int) *shell.Panel {
	it, ok := m.tuplesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.tuples) {
		return textPanel("", "", w)
	}
	cw := m.kvWidth()
	drawing, facts := m.tupleSections(m.tuples[it.Index])
	p := textPanel("Selected tuple", clip(drawing, cw, len(drawing)), w)
	p.After = "\n" + style.WrapID(clip(facts, cw, len(facts)), w)
	return p
}

// tupleEmptyBody is the Tuples pane when it holds no rows. A filter that
// matches nothing keeps its single line; a genuinely empty store gets the
// centred empty state.
func (m Model) tupleEmptyBody() string {
	if m.storeID == "" {
		return m.noStoreBody(secTuples, "tuples")
	}
	if body, ok := m.loadFailed(secTuples, "tuples"); ok {
		return body
	}
	if m.tupleFilters.applied.Active() {
		// Never cut short: the half that says what to do would be the first to go.
		for _, line := range []string{"No matches, f edits or clears the server filter", "No matches, f edits the server filter"} {
			if lipgloss.Width(line) <= m.tuplesList.Model.Width() {
				return style.Faint.Render(line)
			}
		}
		return style.Faint.Render("No matches")
	}
	if m.knownNoModel() {
		return m.noModelBody(icons.I().Tuple, "No tuples yet")
	}
	return m.emptyState(icons.I().Tuple, "No tuples yet", "[a] add a tuple")
}

func tuplesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
	case "u":
		nm, cmd := m.undoDelete()
		return nm, cmd, true
	case "A":
		nm, cmd := m.writeAnother()
		return nm, cmd, true
	case "F":
		if m.tupleFilters.applied.Active() {
			nm, cmd := m.clearTupleFilter()
			return nm, cmd, true
		}
	case "y":
		return handled(m.copySelected())
	case "a":
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		if m.knownNoModel() {
			// Said before the form is filled in, not after.
			cmd := m.wbStatus(toast.Info, noModelAdvice)
			return handled(m, cmd)
		}
		return handled(m.enterForm(formWriteTuple))
	case "f":
		// This shadows the list's own next-page binding (bubbles binds f
		// alongside right/l/pgdown, which still page), the same way d is
		// already shadowed by delete.
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		return handled(m.enterForm(formTupleFilter))
	case "c", "C":
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		if k, ok := m.selectedTuple(); ok {
			if key == "C" {
				return handled(m.whoCanAccess(k))
			}
			return handled(m.checkTuple(k))
		}
		return handled(m, nil)
	case "d":
		if k, ok := m.selectedTuple(); ok {
			styled := askedTuple(k.User, k.Relation, k.Object)
			// Whatever the plain form adds after the tuple, such as its condition.
			if rest := strings.TrimPrefix(fga.FormatTuple(k), k.User+" "+k.Relation+" "+k.Object); rest != "" {
				styled += style.Faint.Render(safeText(rest))
			}
			question := &confirmAction{
				ofStore: m.storeID,
				title:   "Delete this tuple from " + m.openStoreName() + m.onProfile(),
				action:  "Delete tuple",
				subject: fga.FormatTuple(k),
				styled:  styled,
				detail:  "Access that depends on it stops at once.",
			}
			question.run = func(m *Model) tea.Cmd {
				// An undo can still be writing: the question stays for another "y".
				if m.tupleMutating {
					m.confirm = question
					return m.toasts.Push(toast.Info, "A tuple change is still being sent. Wait for it to finish.")
				}
				m.beginLoad()
				m.tupleMutating = true
				m.tupleMutationGen++
				m.mutationStatus = "deleting tuple " + fga.FormatTuple(k) + "…"
				m.status = m.mutationStatus
				return writeTupleCmd(m.ctx, m.client,
					m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), k, true)
			}
			m.confirm = question
		}
		return handled(m, nil)
	case "r":
		if m.sectionLoading(secTuples) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.beginLoad()
			m.tuplesGen++
			m.markLoading(secTuples)
			m.dropObjectTuples()
			return handled(m, m.tuplesReloadCmd())
		}
	}
	return m, nil, false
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

func offeringAnother(m Model) bool { return m.offerAgain && canWriteAnother(m) }

func canUndo(m Model) bool { return m.deletedTuple != nil && !m.tupleMutating }

func filtered(m Model) bool { return m.tupleFilters.applied.Active() }

func capped(m Model) bool { return hasStore(m) && m.tuplesCapped }

func notCapped(m Model) bool { return hasStore(m) && !m.tuplesCapped }

// shortCounts are the heading's count in fewer words, for a row that would
// otherwise lose the filter chip or a button. That only a part is loaded outlasts
// the buttons; a plain number gives way to the chip.
func (m Model) shortCounts() []string {
	if m.section != secTuples || m.mutationStatus != "" || !m.tuplesCapped && !filtered(m) {
		return nil
	}
	if !m.tuplesCapped {
		return []string{""}
	}
	n := itoa(len(m.tuples)) + "+"
	if shown, ok := filteredRows(m.tuplesList); ok {
		return []string{itoa(shown) + " of " + n, n}
	}
	return []string{n}
}

// The list widths and window widths below which the table gives way.
const (
	tupleTableFrom   = 58
	tupleWrittenFrom = 90
)

// nameColumns are the columns of a tuple's three names, each at least as wide
// as its longest.
func nameColumns(widths [3]int) []uilist.Column {
	cols := []uilist.Column{
		{Title: "User", Weight: 1},
		{Title: "Relation", Weight: 1, Tint: style.Muted, Lit: style.TupleRelation},
		{Title: "Object", Weight: 1, Tint: style.TupleObject, Bold: true},
	}
	for i := range cols {
		cols[i].Min = max(widths[i], len(cols[i].Title))
	}
	return cols
}

// layoutTuples fits the list to its width: columns that hold the longest
// names, so Written goes before a name is cut, or two lines in a narrow list.
func (m *Model) layoutTuples() {
	m.tuplesList.SetTwoLine(m.tuplesList.Model.Width() < tupleTableFrom)
	cols := nameColumns(m.tupleNameWidths)
	if m.width >= tupleWrittenFrom {
		cols = append(cols, uilist.Column{Title: "Written", Min: len("just now"), Drop: 1, Tint: style.Faintc})
	}
	m.tuplesList.SetColumns(cols)
}

// filterChip is the server filter in the title row; pressing it clears it.
func (m Model) filterChip() (widget.Button, bool) {
	f := m.tupleFilters.applied
	if m.section != secTuples || !f.Active() {
		return widget.Button{}, false
	}
	text := tupleFilterFields(f)
	if f.User == "" && f.Relation == "" {
		text = safeText(f.Object)
	}
	most := max(m.width/5, 12)
	if m.tuplesCapped && m.width < 50 {
		most = 6 // room for the count beside it
	}
	text = ansi.Truncate(text, most, "…")
	return widget.Button{ID: "key:F", Label: text + "  " + icons.ASCII("×") + " F"}, true
}

func (m Model) clearTupleFilter() (tea.Model, tea.Cmd) {
	m.tupleFilters.request(tupleFilter{})
	m.beginLoad()
	m.tuplesGen++
	m.markLoading(secTuples)
	return m, m.tuplesReloadCmd()
}

const undoToast = "tuple-undo"

// offerUndo keeps k to be written back and says so in a toast. It takes the
// place of the offer to write another: "written" and "restored" would else
// stand together.
func (m *Model) offerUndo(k openfga.TupleKey, said string) tea.Cmd {
	m.deletedTuple = &k
	m.offerAgain = false
	m.toasts.Drop(anotherToast)
	m.undoSaid, m.undoUntil = said, m.clock.Now().Add(undoDwell)
	return m.pushUndo()
}

// undoDwell is how long a toast with a button stays.
const undoDwell = 12 * time.Second

// pushUndo draws the undo toast. Its key works in Tuples only, so elsewhere the
// button is drawn without it.
func (m *Model) pushUndo() tea.Cmd {
	undo := widget.Button{ID: "do:undo-tuple", Label: "Undo"}
	if m.section == secTuples {
		undo.Key = "u"
	}
	return m.toasts.PushAction(undoToast, toast.Success, m.undoSaid, undo.View())
}

// undoExpiredMsg takes the undo toast down at the time it was first given.
type undoExpiredMsg struct{ until time.Time }

// offersFollowSection keeps the tuple toasts' buttons true to where the person
// is: from is the section just left.
func (m *Model) offersFollowSection(from section) tea.Cmd {
	m.offerAgain = false
	if from == secTuples {
		m.toasts.Drop(anotherToast)
	} else if m.section != secTuples {
		return nil
	}
	until := m.undoUntil
	left := until.Sub(m.clock.Now())
	if m.deletedTuple == nil || left <= 0 {
		return nil
	}
	// Drawn anew, the toast would start its time over: it ends on its first one.
	m.pushUndo()
	return tea.Tick(left, func(time.Time) tea.Msg { return undoExpiredMsg{until: until} })
}

func (m *Model) forgetDelete() {
	m.deletedTuple = nil
	m.toasts.Drop(undoToast)
}

// undoDelete writes the last deleted tuple back, with its condition.
func (m Model) undoDelete() (tea.Model, tea.Cmd) {
	if m.deletedTuple == nil {
		return m, nil
	}
	if m.tupleMutating {
		cmd := m.wbStatus(toast.Info, "A tuple change is still being sent. Wait for it to finish.")
		return m, cmd
	}
	k := *m.deletedTuple
	// Both toasts: "written" and "restored" would else stand together. With no
	// time left, the offer does not come back while this is on its way.
	m.toasts.Drop(undoToast)
	m.toasts.Drop(anotherToast)
	m.undoUntil = time.Time{}
	m.beginLoad()
	m.tupleMutating = true
	m.tupleDraft = nil // of a write that was left, which this is not
	m.tupleMutationGen++
	m.mutationStatus = "restoring tuple " + fga.FormatTuple(k) + "…"
	m.status = m.mutationStatus
	m.pendingTupleSelect = fga.FormatTuple(k)
	return m, writeTupleCmd(m.ctx, m.client, m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), k, false)
}

// tupleExists is whether the server refused a write because the tuple is there.
func tupleExists(err error) bool {
	var apiErr *openfga.ErrorResponse
	return errors.As(err, &apiErr) && strings.Contains(apiErr.Message, "already exists")
}

// worthRetrying is whether a write that failed this way could work if tried
// again, rather than having been refused for what it says.
func worthRetrying(err error) bool {
	var apiErr *openfga.ErrorResponse
	if isConnErr(err) || !errors.As(err, &apiErr) {
		return true
	}
	s := apiErr.StatusCode()
	return s == http.StatusConflict && !tupleExists(err) || s == http.StatusTooManyRequests || s >= http.StatusInternalServerError
}

// pressTuple selects the loaded tuple at the position a panel row names,
// clearing a "/" filter that hides it.
func (m Model) pressTuple(at string) (tea.Model, tea.Cmd) {
	i, err := strconv.Atoi(at)
	if err != nil || i < 0 || i >= len(m.tuples) {
		return m, nil
	}
	id := fga.FormatTuple(m.tuples[i].Key)
	if !m.tuplesList.SelectID(id) {
		m.tuplesList.ResetFilter()
		m.tuplesList.SelectID(id)
	}
	return m, nil
}
