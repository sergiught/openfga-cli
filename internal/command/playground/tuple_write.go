package playground

import (
	"cmp"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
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
// could still have reached the server: not when nothing could be sent, as no
// connection or TLS handshake was made or the address has no scheme to send by,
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
	var cert *tls.CertificateVerificationError
	// Conn is set only while the first reply of a handshake is being read.
	var record tls.RecordHeaderError
	if errors.As(err, &cert) || errors.Is(err, http.ErrSchemeMismatch) || errors.As(err, &record) && record.Conn != nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	// net/http has no types for the last two.
	for _, s := range []string{"connection refused", "no such host", "network is unreachable", "tls handshake timeout", "unsupported protocol scheme"} {
		if strings.Contains(msg, s) {
			return false
		}
	}
	return true
}

const writeUnsure = "The write may or may not have arrived."

// writeError is what a form says about a write that failed: that the server is
// away and whether the write may still have happened, or else other.
func (m Model) writeError(err error, other string) string {
	if !isConnErr(err) && !cutShort(err) {
		return other
	}
	if !mayHaveArrived(err) {
		return m.failReason(err)
	}
	return m.failReason(err) + ".\n\n" + writeUnsure
}

// ownLate reports whether an outdated reply is for a write sent over the
// connection in use. One from another profile's server is left alone.
func (m Model) ownLate(o mutationOrigin) bool {
	return o.connGen == m.connGen && o.profile == m.profile && o.storeID != ""
}

// lateTupleWrite says how a tuple write ended after its store or model was
// left, and reads the list again if that store is still open.
func (m *Model) lateTupleWrite(msg tupleWrittenMsg) tea.Cmd {
	own := m.ownLate(msg.origin)
	// A success over a connection that was left needs no words. A failure does:
	// nothing else will ever say the tuple is not there.
	if !own && (msg.err == nil || msg.origin.storeID == "") {
		return nil
	}
	verb, did := "write", "written"
	if msg.deleted {
		verb, did = "delete", "deleted"
	}
	tuple, where := safeText(fga.FormatTuple(msg.key)), m.inStore(msg.origin)
	var said tea.Cmd
	if msg.err != nil {
		said = m.toasts.Push(toast.Error, "could not "+verb+" tuple "+tuple+where+": "+m.lateReason(msg.origin, msg.err))
	} else {
		said = m.toasts.Push(toast.Success, "tuple "+did+where+": "+tuple)
	}
	if !own || msg.origin.storeID != m.storeID {
		return said
	}
	made := 1
	if msg.err != nil {
		made = 0
	}
	return tea.Batch(said, m.reloadAfterWrite(made))
}

// lateAssertionWrite is lateTupleWrite for the assertions.
func (m *Model) lateAssertionWrite(o mutationOrigin, err error) tea.Cmd {
	// Another model of the open store has its own set: nothing on screen is
	// about this one.
	if o.storeID == "" {
		return nil
	}
	if err != nil {
		return m.toasts.Push(toast.Error, "could not save the assertions"+m.inStore(o)+": "+m.lateReason(o, err))
	}
	if !m.ownLate(o) || (o.storeID == m.storeID && o.modelID != m.modelID) {
		return nil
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
	where := " in store " + safeText(cmp.Or(o.storeName, o.storeID))
	if o.profile != m.profile {
		where += " of profile " + safeText(o.profile)
	}
	return where
}

// lateReason is the first line of why a write failed.
func (m Model) lateReason(o mutationOrigin, err error) string {
	reason, _, _ := strings.Cut(m.writeError(err, errStr(err)), "\n")
	// failReason names the server in use, which may not be the one written to.
	if _, token := tokenServer(err); !token && isConnErr(err) && !m.ownLate(o) {
		reason = "Can't reach the server."
	}
	if (isConnErr(err) || cutShort(err)) && mayHaveArrived(err) {
		reason += " " + writeUnsure
	}
	return reason
}

// lateStoreWrite says that a store could not be created or deleted, when the
// answer comes after its profile was left. Nobody waits for a success.
func (m *Model) lateStoreWrite(verb string, o mutationOrigin, err error) tea.Cmd {
	if err == nil {
		return nil
	}
	store := strings.TrimPrefix(m.inStore(o), " in") // " store x of profile y"
	return m.toasts.Push(toast.Error, "could not "+verb+store+": "+m.lateReason(o, err))
}

// reloadAfterWrite reads the tuples again, and the change log, which a write to
// the open store has made old. made is how many changes are known to have been
// added to it.
func (m *Model) reloadAfterWrite(made int) tea.Cmd {
	// The sidebar keeps its count until the log is read again.
	if m.changesLoaded {
		m.changesCount, m.changesCounted = len(m.changes), true
		if m.changesKind != feedExact {
			m.changesCount = changesDisplayCap + 1 // shown as "200+"
		}
	}
	m.changesCount += made
	m.dropObjectTuples()
	m.beginLoad()
	m.tuplesGen++
	m.markLoading(secTuples)
	// changesGen is a fence too: a load from before this write must not land
	// and bring the old log back.
	m.changesLoaded = false
	m.loadErr[secChanges] = nil
	m.changesGen++
	m.cancelChangesLoad()
	// On screen the log is read at once, over the rows it has. Elsewhere that
	// would cost requests nobody looks at: it is read when the tab is opened.
	if m.section == secChanges {
		m.beginLoad()
		return tea.Batch(m.tuplesReloadCmd(), m.loadChanges())
	}
	m.changes = nil
	m.changesKind = feedExact
	m.changesStale = true
	return m.tuplesReloadCmd()
}

// refusedAsStale is what to say when the server refused a delete or an undo
// because the store had already changed, and "" for any other failure.
func refusedAsStale(msg tupleWrittenMsg, undo bool) string {
	key := msg.key
	switch {
	case msg.deleted && strings.Contains(msg.err.Error(), "tuple which does not exist"):
		return "Could not delete the tuple: " + safeText(fga.FormatTuple(key)) + " was already deleted elsewhere"
	case undo && tupleExists(msg.err):
		// The one that is there may have another condition, or none.
		key.Condition = nil
		return "Could not undo: tuple " + safeText(fga.FormatTuple(key)) + " already exists"
	}
	return ""
}

func noRelation(typ, relation string, has []string) string {
	return fmt.Sprintf("%s has no relation %s, it has: %s", typ, relation, strings.Join(has, ", "))
}

// assertionMisfit is the part of key the model does not have, and the form
// field to put right, or "". An assertion's user need not be one the relation
// takes, so this asks less of it than tupleMisfit does.
func (m Model) assertionMisfit(key openfga.TupleKey) (int, string) {
	const userField, relationField, objectField = 0, 1, 2
	if len(m.graph.Types) == 0 {
		return 0, ""
	}
	typ, _, _ := strings.Cut(key.Object, ":")
	has, err := m.graph.RelationsForObject(key.Object)
	if err != nil {
		return objectField, upperFirst(err.Error())
	}
	if !slices.Contains(has, key.Relation) {
		return relationField, noRelation(typ, key.Relation, has)
	}
	userType, _, _ := strings.Cut(key.User, ":")
	if !slices.ContainsFunc(m.graph.Types, func(t fga.TypeNode) bool { return t.Name == userType }) {
		return userField, fmt.Sprintf("Type %q is not defined in the model", userType)
	}
	return 0, ""
}

// tupleMisfit is why the model can't take key, and the form field to put right,
// or "" to send it. A graph with no types is no model to judge by.
func (m Model) tupleMisfit(key openfga.TupleKey) (int, string) {
	const userField, relationField, objectField = 0, 1, 2
	if m.knownNoModel() {
		return userField, noModelAdviceTyping
	}
	if len(m.graph.Types) == 0 {
		return 0, ""
	}
	typ, _, _ := strings.Cut(key.Object, ":")
	if typ, _, ok := strings.Cut(key.Object, ":"); ok && m.takesNoTuples(typ) {
		why := fmt.Sprintf("Nothing can be written on %s: the type has no relations.", withArticle(typ))
		userType, _, _ := strings.Cut(key.User, ":")
		if _, err := m.graph.RelationsForObject(userType + ":"); err == nil {
			why += " The user and object may be swapped."
		}
		return objectField, why
	}
	has, err := m.graph.RelationsForObject(key.Object)
	if err != nil {
		return objectField, upperFirst(err.Error())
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

// takesNoTuples reports whether the model has typ and gives it no relations.
func (m Model) takesNoTuples(typ string) bool {
	return slices.ContainsFunc(m.graph.Types, func(t fga.TypeNode) bool { return t.Name == typ && len(t.Relations) == 0 })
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
// The key works in Tuples only, so the button is drawn only there. It spells
// the key out: an underlined letter would read as the plain "a".
func (m *Model) offerAnother(k openfga.TupleKey, said string) tea.Cmd {
	m.lastWritten = &k
	if m.section != secTuples {
		return m.toasts.Push(toast.Success, said)
	}
	m.offerAgain = true
	again := widget.Button{ID: "do:write-another", Label: "Write another (A)", Key: "A"}
	return m.toasts.PushAction(anotherToast, toast.Success, said, again.View())
}

func canWriteAnother(m Model) bool { return m.lastWritten != nil && hasStore(m) && !m.tupleMutating }

// writeAnother opens the form on all of the last tuple but its user: who gets
// it is what usually changes, and a limit left out would go unnoticed.
func (m Model) writeAnother() (tea.Model, tea.Cmd) {
	if !canWriteAnother(m) {
		return m, nil
	}
	m.toasts.Drop(anotherToast)
	k := *m.lastWritten
	k.User = ""
	return m.enterWriteTuple(k)
}

// enterWriteTuple opens the Write Tuple form with k filled in, and the first one left blank focused.
func (m Model) enterWriteTuple(k openfga.TupleKey) (tea.Model, tea.Cmd) {
	next, cmd := m.enterForm(formWriteTuple)
	m = next.(Model)
	if m.formKind != formWriteTuple {
		return m, cmd
	}
	vals := []string{k.User, k.Relation, k.Object, "", ""}
	if c := k.Condition; c != nil {
		vals[3] = c.Name
		if len(c.Context) > 0 {
			b, _ := json.Marshal(c.Context) // it was parsed from JSON
			vals[4] = string(b)
		}
	}
	// A model without conditions has no fields for them.
	vals = vals[:len(m.form.Values())]
	m.form.SetValues(vals)
	if i := slices.Index(vals, ""); i >= 0 {
		cmd = tea.Batch(cmd, m.form.FocusIndex(i))
	}
	m.refreshFormSuggestions()
	return m, cmd
}
