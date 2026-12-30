package playground

// Assertions are stored per model version, so a new version starts with none.
// This file offers the previous version's and copies the ones that still fit.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/openfga/pkg/typesystem"
	"github.com/sergiught/go-openfga/openfga"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

// previousAssertionsMsg is what the version before key's model holds.
type previousAssertionsMsg struct {
	key string
	set []openfga.Assertion
	// noneFit is that this version's model takes none of them.
	noneFit bool
}

// previousAssertionsCmd reads the assertions of the version before modelID. A
// failed read offers nothing.
func previousAssertionsCmd(ctx context.Context, cl *openfga.Client, key, storeID, modelID string) tea.Cmd {
	return func() tea.Msg {
		out := previousAssertionsMsg{key: key}
		var now *openfga.AuthorizationModel
		// Newest first, so the one before follows.
		for md, err := range cl.AuthorizationModels.All(ctx, nil, openfga.WithStore(storeID)) {
			if err != nil {
				return out
			}
			if now != nil {
				res, err := cl.Assertions.Read(ctx, md.ID, openfga.WithStore(storeID))
				if err == nil {
					out.set = res.Assertions
					types := typeSystemOf(now)
					out.noneFit = !slices.ContainsFunc(out.set, func(a openfga.Assertion) bool { return fitsModel(now, types, a) })
				}
				return out
			}
			if md.ID == modelID {
				now = &md
			}
		}
		return out
	}
}

// askPreviousAssertions reads the previous version's set, once per model, when
// Assertions is open and known to be empty.
func (m *Model) askPreviousAssertions() tea.Cmd {
	key := m.storeID + "/" + m.assertModelID
	if m.section != secAssertions || !m.assertionsLoaded || len(m.assertions) > 0 ||
		m.storeID == "" || m.assertModelID == "" || m.prevKey == key {
		return nil
	}
	m.prevKey, m.prevSet, m.prevNoneFit = key, nil, false
	return previousAssertionsCmd(m.reqCtx, m.client, key, m.storeID, m.assertModelID)
}

// canCopyAssertions is whether there are assertions to bring over.
func canCopyAssertions(m Model) bool {
	return m.assertionsLoaded && len(m.assertions) == 0 && len(m.prevSet) > 0 && !m.prevNoneFit &&
		m.prevKey == m.storeID+"/"+m.assertModelID
}

// copyAssertions adds to modelID's assertions those of the given ones that the
// model still has room for, and reports how many were added, how many do not
// fit it, and how many the model already asks expecting the other answer: those
// stay as they are. It returns the set the model holds afterwards.
func copyAssertions(ctx context.Context, cl *openfga.Client, storeID, modelID string, from []openfga.Assertion) (set []openfga.Assertion, copied, dropped, kept int, err error) {
	model, err := cl.AuthorizationModels.Get(ctx, modelID, openfga.WithStore(storeID))
	if err != nil {
		return nil, 0, 0, 0, err
	}
	// Built before the read: the less between it and the write, the better.
	types := typeSystemOf(model)
	res, err := cl.Assertions.Read(ctx, modelID, openfga.WithStore(storeID))
	if err != nil {
		return nil, 0, 0, 0, err
	}
	set = res.Assertions
	asked := map[string]bool{}
	for _, a := range set {
		asked[assertionQuestion(a)] = true
	}
	for _, a := range from {
		switch {
		case !fitsModel(model, types, a):
			dropped++
		case indexAssertion(res.Assertions, a) >= 0:
		case asked[assertionQuestion(a)]:
			kept++
		default:
			set = append(set, a)
			copied++
		}
	}
	if copied > 0 {
		req := &openfga.WriteAssertionsRequest{Assertions: set}
		if err := cl.Assertions.Write(ctx, modelID, req, openfga.WithStore(storeID)); err != nil {
			// Only a refusal says that nothing was written.
			var res *openfga.ErrorResponse
			if !errors.As(err, &res) || res.StatusCode() >= http.StatusInternalServerError {
				err = unsureWrite{err}
			}
			return nil, 0, 0, 0, err
		}
	}
	return set, copied, dropped, kept, nil
}

// unsureWrite is a failed write that may have arrived.
type unsureWrite struct{ error }

func (e unsureWrite) Unwrap() error { return e.error }

// copyAssertionsCmd is copyAssertions onto origin's model.
func copyAssertionsCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, from []openfga.Assertion) tea.Cmd {
	return func() tea.Msg {
		set, copied, dropped, kept, err := copyAssertions(ctx, cl, origin.storeID, origin.modelID, from)
		return assertionsWrittenMsg{origin: origin, modelID: origin.modelID, err: err,
			changed: true, set: set, copying: true, copied: copied, dropped: dropped, kept: kept}
	}
}

// fitsModel reports whether the server would take a onto model: what it asks
// and each contextual tuple must be something the model defines.
func fitsModel(model *openfga.AuthorizationModel, system *typesystem.TypeSystem, a openfga.Assertion) bool {
	types := map[string]openfga.TypeDefinition{}
	for _, td := range model.TypeDefinitions {
		types[td.Type] = td
	}
	has := func(typ, relation string) bool {
		_, ok := types[typ].Relations[relation]
		return ok
	}
	knows := func(user, relation, object string) bool {
		objectType, _, _ := strings.Cut(object, ":")
		name, member, userset := strings.Cut(user, "#")
		userType, _, _ := strings.Cut(name, ":")
		_, ok := types[userType]
		return ok && has(objectType, relation) && (!userset || has(userType, member))
	}
	if !knows(a.TupleKey.User, a.TupleKey.Relation, a.TupleKey.Object) {
		return false
	}
	for _, t := range a.ContextualTuples {
		if !knows(t.User, t.Relation, t.Object) {
			return false
		}
		objectType, _, _ := strings.Cut(t.Object, ":")
		name, member, _ := strings.Cut(t.User, "#")
		userType, id, _ := strings.Cut(name, ":")
		condition := ""
		if t.Condition != nil {
			condition = t.Condition.Name
		}
		md := types[objectType].Metadata
		if md == nil || !slices.ContainsFunc(md.Relations[t.Relation].DirectlyRelatedUserTypes, func(r openfga.RelationReference) bool {
			return r.Type == userType && r.Relation == member && (r.Wildcard != nil) == (id == "*") && r.Condition == condition
		}) {
			return false
		}
		if t.Condition != nil && !takesContext(system, t.Condition) {
			return false
		}
	}
	return true
}

// typeSystemOf is model as the server's checks read it, nil when it can't be
// read here.
func typeSystemOf(model *openfga.AuthorizationModel) *typesystem.TypeSystem {
	// The SDK's model and the server's share their JSON.
	raw, err := json.Marshal(model)
	if err != nil {
		return nil
	}
	var pb openfgav1.AuthorizationModel
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &pb); err != nil {
		return nil
	}
	types, err := typesystem.New(&pb)
	if err != nil {
		return nil
	}
	return types
}

// takesContext reports whether the condition has a parameter for each key of
// cond's context, of a type the value can be. It is the server's own check;
// without the types it is left for the server to judge.
func takesContext(types *typesystem.TypeSystem, cond *openfga.RelationshipCondition) bool {
	if types == nil || len(cond.Context) == 0 {
		return true
	}
	c, ok := types.GetCondition(cond.Name)
	fields, err := structpb.NewStruct(cond.Context)
	if !ok || err != nil {
		return true
	}
	typed, err := c.CastContextToTypedParameters(fields.GetFields())
	return err == nil && len(typed) >= len(fields.GetFields())
}

// copyFailedWords says what a failed copy left behind.
func copyFailedWords(err error) string {
	var unsure unsureWrite
	var answer *openfga.ErrorResponse
	switch {
	case errors.As(err, &unsure):
		return "The copy may have arrived: r loads the list again. " + errStr(err)
	case errors.As(err, &answer):
		return "Nothing was copied. The server said: " + errStr(err)
	}
	return "Nothing was copied. " + errStr(err)
}

// copiedWords says what a copy did.
func copiedWords(copied, dropped, kept int) string {
	var left []string
	switch {
	case dropped == 1:
		left = append(left, "1 does not fit this model and was not copied.")
	case dropped > 1:
		left = append(left, itoa(dropped)+" do not fit this model and were not copied.")
	}
	switch {
	case kept == 1:
		left = append(left, "1 is asked here expecting the other answer and is kept as it is.")
	case kept > 1:
		left = append(left, itoa(kept)+" are asked here expecting the other answer and are kept as they are.")
	}
	switch {
	case copied > 0:
		left = append([]string{"Copied " + plural(copied, "assertion") + "."}, left...)
	case len(left) == 0:
		return "Nothing copied: they are here already."
	default:
		left = append([]string{"Nothing copied."}, left...)
	}
	return strings.Join(left, " ")
}
