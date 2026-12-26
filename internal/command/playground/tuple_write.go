package playground

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// This file holds what is said, and done, about a write that did not simply
// succeed where it was made.

// mayHaveArrived reports whether a write that failed for want of a connection
// could still have reached the server: not when the connection was never made,
// or when what failed was a token request or the read before the write.
func mayHaveArrived(err error) bool {
	if _, token := tokenServer(err); token {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return false
	}
	var u *url.Error
	if errors.As(err, &u) && u.Op == "Get" {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"connection refused", "no such host", "network is unreachable"} {
		if strings.Contains(msg, s) {
			return false
		}
	}
	return true
}

// writeError is what a form says about a write that failed: that the server is
// away and whether the write may still have happened, or else other.
func (m Model) writeError(err error, other string) string {
	if !isConnErr(err) {
		return other
	}
	if !mayHaveArrived(err) {
		return m.failReason(err)
	}
	return m.failReason(err) + ".\n\nThe write may or may not have arrived."
}

// ownLate reports whether an outdated reply is for a write sent over the
// connection in use. One from another profile's server is left alone.
func (m Model) ownLate(o mutationOrigin) bool {
	return o.connGen == m.connGen && o.profile == m.profile && o.storeID != ""
}

// lateTupleWrite says how a tuple write ended after its store or model was
// left, and reads the list again if that store is still open.
func (m *Model) lateTupleWrite(msg tupleWrittenMsg) tea.Cmd {
	if !m.ownLate(msg.origin) {
		return nil
	}
	verb, did := "write", "written"
	if msg.deleted {
		verb, did = "delete", "deleted"
	}
	tuple, where := safeText(fga.FormatTuple(msg.key)), m.inStore(msg.origin)
	if msg.err != nil {
		return m.toasts.Push(toast.Error, "could not "+verb+" tuple "+tuple+where+": "+m.lateReason(msg.err))
	}
	said := m.toasts.Push(toast.Success, "tuple "+did+where+": "+tuple)
	if msg.origin.storeID != m.storeID {
		return said
	}
	return tea.Batch(said, m.reloadAfterWrite())
}

// lateAssertionWrite is lateTupleWrite for the assertions.
func (m *Model) lateAssertionWrite(o mutationOrigin, err error) tea.Cmd {
	// Another model of the open store has its own set: nothing on screen is
	// about this one.
	if !m.ownLate(o) || (o.storeID == m.storeID && o.modelID != m.modelID) {
		return nil
	}
	if err != nil {
		return m.toasts.Push(toast.Error, "could not save the assertions"+m.inStore(o)+": "+m.lateReason(err))
	}
	said := m.toasts.Push(toast.Success, "assertions saved"+m.inStore(o))
	if o.storeID != m.storeID {
		return said
	}
	m.beginLoad()
	m.assertLoadGen++
	return tea.Batch(said, m.loadAssertions(m.modelID))
}

func (m Model) inStore(o mutationOrigin) string {
	return " in store " + safeText(cmp.Or(o.storeName, o.storeID))
}

// lateReason is the first line of why a write failed.
func (m Model) lateReason(err error) string {
	reason, _, _ := strings.Cut(m.writeError(err, errStr(err)), "\n")
	if isConnErr(err) && mayHaveArrived(err) {
		reason += " The write may or may not have arrived."
	}
	return reason
}

// reloadAfterWrite reads the tuples again and forgets the change log, which a
// write to the open store has made old.
func (m *Model) reloadAfterWrite() tea.Cmd {
	m.dropObjectTuples()
	m.beginLoad()
	m.tuplesGen++
	m.markLoading(secTuples)
	// A write/delete also changes the store's change log, so the Changes
	// pane must not keep showing pre-write data. An eager reload would
	// cost requests after every mutation for a screen nobody has open.
	// Invalidate instead: clear the stale data and set changesStale so
	// onEnterSection's lazy load re-fires next time the tab is actually
	// opened, whether or not the store's own count of changes is zero.
	// changesGen is still bumped (with no matching beginLoad/dispatch of
	// its own) purely as a fence: a load already in flight from before
	// this write (e.g. a manual refresh, or the tab's own first lazy
	// load) must not land afterward and silently overwrite this
	// invalidated state with pre-write data — its gen no longer matches,
	// so the changesLoadedMsg handler's existing staleGen check drops it.
	m.changes, m.changesLoaded = nil, false
	m.loadErr[secChanges] = nil
	m.changesKind = feedExact
	m.changesStale = true
	m.changesGen++
	m.cancelChangesLoad()
	return m.tuplesReloadCmd()
}

// refusedAsStale is what to say when the server refused a delete or an undo
// because the store had already changed, and "" for any other failure.
func refusedAsStale(msg tupleWrittenMsg, undo bool) string {
	key := msg.key
	switch {
	case msg.deleted && strings.Contains(msg.err.Error(), "tuple which does not exist"):
		return "tuple " + safeText(fga.FormatTuple(key)) + " was already deleted elsewhere"
	case undo && tupleExists(msg.err):
		// The one that is there may have another condition, or none.
		key.Condition = nil
		return "undo: tuple " + safeText(fga.FormatTuple(key)) + " already exists"
	}
	return ""
}

func noRelation(typ, relation string, has []string) string {
	return fmt.Sprintf("%s has no relation %s, it has: %s", typ, relation, strings.Join(has, ", "))
}

// tupleMisfit is why the model can't take key, and the form field to put right,
// or "" to send it. A graph with no types is no model to judge by.
func (m Model) tupleMisfit(key openfga.TupleKey) (int, string) {
	const userField, relationField, objectField = 0, 1, 2
	if m.knownNoModel() {
		return userField, noModelAdvice
	}
	if len(m.graph.Types) == 0 {
		return 0, ""
	}
	typ, _, _ := strings.Cut(key.Object, ":")
	has, err := m.graph.RelationsForObject(key.Object)
	if err != nil {
		return objectField, err.Error()
	}
	if !slices.Contains(has, key.Relation) {
		return relationField, noRelation(typ, key.Relation, has)
	}
	takes := userTypes(m.graph, typ, key.Relation)
	if len(takes) == 0 {
		return relationField, fmt.Sprintf("%s on %s can't be written: the model works it out", key.Relation, withArticle(typ))
	}
	userType, id, _ := strings.Cut(key.User, ":")
	id, userset, isSet := strings.Cut(id, "#")
	given := userType
	switch {
	case isSet:
		given += "#" + userset
	case id == "*":
		given += ":*"
	}
	if slices.Contains(takes, given) {
		return 0, ""
	}
	return userField, fmt.Sprintf("%s on %s takes: %s. You typed %s.", key.Relation, withArticle(typ), strings.Join(takes, ", "), withArticle(given))
}

// userTypes is what a tuple may name as the user of typ's relation.
func userTypes(g fga.Graph, typ, relation string) []string {
	var out []string
	for _, t := range g.Types {
		if t.Name != typ {
			continue
		}
		for _, r := range t.Relations {
			if r.Name != relation {
				continue
			}
			for _, e := range r.Edges {
				if e.Kind == "direct" && !slices.Contains(out, e.Label) {
					out = append(out, e.Label)
				}
			}
		}
	}
	return out
}

// withArticle puts "a" or "an" before a type's name. "u" takes "a", as in user.
func withArticle(name string) string {
	if name != "" && strings.ContainsRune("aeio", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}

const anotherToast = "tuple-again"

// offerAnother says a tuple from the form was written and offers the next one.
// The key works in Tuples only, so the button is drawn only there.
func (m *Model) offerAnother(k openfga.TupleKey, said string) tea.Cmd {
	m.lastWritten = &k
	if m.section != secTuples {
		return m.toasts.Push(toast.Success, said)
	}
	again := widget.Button{ID: "do:write-another", Label: "Write another", Key: "A"}
	return m.toasts.PushAction(anotherToast, toast.Success, said, again.View())
}

func canWriteAnother(m Model) bool { return m.lastWritten != nil && hasStore(m) && !m.tupleMutating }

// writeAnother opens the form on the last tuple's relation and object: who gets
// them is what usually changes.
func (m Model) writeAnother() (tea.Model, tea.Cmd) {
	if !canWriteAnother(m) {
		return m, nil
	}
	m.toasts.Drop(anotherToast)
	return m.enterWriteTuple(openfga.TupleKey{Relation: m.lastWritten.Relation, Object: m.lastWritten.Object})
}

// enterWriteTuple opens the Write Tuple form with k's user, relation and object
// filled in, and the first one left blank focused.
func (m Model) enterWriteTuple(k openfga.TupleKey) (tea.Model, tea.Cmd) {
	next, cmd := m.enterForm(formWriteTuple)
	m = next.(Model)
	if m.formKind != formWriteTuple {
		return m, cmd
	}
	vals := []string{k.User, k.Relation, k.Object}
	m.form.SetValues(vals)
	if i := slices.Index(vals, ""); i >= 0 {
		cmd = tea.Batch(cmd, m.form.FocusIndex(i))
	}
	m.refreshFormSuggestions()
	return m, cmd
}
