package playground

import (
	"errors"
	"image/color"
	"slices"
	"sort"
	"strings"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
)

// modelExamples picks the example user, relation and object the forms show as
// placeholders while there is nothing to suggest: the first relation of the
// loaded model that takes a plain (non-userset) user type directly. Without
// such a relation (no model loaded yet) it falls back to the generic document
// example. The validation messages quote these same examples.
func modelExamples(g fga.Graph) (user, relation, object string) {
	for _, t := range g.Types {
		for _, e := range g.Edges {
			if e.Kind == "direct" && e.From == t.Name && e.ToRelation == "" && e.Via != "" &&
				safeName(t.Name) && safeName(e.To) && safeName(e.Via) {
				return e.To + ":anne", e.Via, t.Name + ":roadmap"
			}
		}
	}
	// No plain direct edge (a model of only usersets, say): borrow real names so
	// the examples still exist in the model. The rule is deterministic: the first
	// type, in model order, that has relations and a drawable name supplies the
	// object type and its first relation; the user type is the first drawable
	// type with no relations (the usual actor), else the default.
	user, relation, object = "user:anne", "viewer", "document:roadmap"
	for _, t := range g.Types {
		if len(t.Relations) > 0 && safeName(t.Name) && safeName(t.Relations[0].Name) {
			relation, object = t.Relations[0].Name, t.Name+":roadmap"
			break
		}
	}
	for _, t := range g.Types {
		if len(t.Relations) == 0 && safeName(t.Name) {
			user = t.Name + ":anne"
			break
		}
	}
	return user, relation, object
}

// safeName reports whether a model name can be drawn and typed as is. Names
// with control or escape bytes (the server allows them) never reach the
// terminal as suggestions or placeholders.
func safeName(n string) bool { return style.SanitizeTerminal(n) == n }

// typeOf is the type part of a type:id example.
func typeOf(ref string) string {
	t, _, _ := strings.Cut(ref, ":")
	return t
}

// queryLabels returns the three field labels+placeholders for a query mode,
// with examples drawn from the loaded model.
func queryLabels(mode string, g fga.Graph) (labels [3]string, placeholders [3]string) {
	u, r, o := modelExamples(g)
	switch mode {
	case "list-objects":
		return [3]string{"User", "Relation", "Object type"}, [3]string{u, r, typeOf(o)}
	case "list-users":
		return [3]string{"User type", "Relation", "Object"}, [3]string{typeOf(u), r, o}
	case "list-relations":
		return [3]string{"User", "Object", ""}, [3]string{u, o, ""}
	default: // check
		return [3]string{"User", "Relation", "Object"}, [3]string{u, r, o}
	}
}

// queryParts picks the user, relation and object out of a mode's values, which
// are in the form's order. list-relations asks for no relation; the user of
// list-users and the object of list-objects are bare types.
func queryParts(mode string, vals [3]string) (user, relation, object string) {
	if mode == "list-relations" {
		return vals[0], "", vals[1]
	}
	return vals[0], vals[1], vals[2]
}

// typeSources names, for each type field, the id field it is filled from.
var typeSources = map[string]string{"User type": "User", "Object type": "Object"}

// typeFromID is what the type field label takes from id: its type, and for a
// user type the userset's relation too. An id without a ":" has no type yet.
func typeFromID(label, id string) string {
	t, rest, ok := strings.Cut(id, ":")
	if !ok {
		return ""
	}
	if _, rel, userset := strings.Cut(rest, "#"); userset && label == "User type" {
		return t + "#" + rel
	}
	return t
}

// querySuggestions returns the completion candidates for field idx of a query
// mode, drawn from the model's types and relations only. vals are the current
// form values; the relation field narrows to the relations of the type already
// typed in the mode's object (or object type) field, and that field to the
// types that have the relation already typed. The user fields offer the types
// some relation takes directly, the object fields the types that have
// relations, and either offers every type when that leaves none. It returns nil
// for the toggle and context fields and whenever no model is loaded.
func querySuggestions(mode string, idx int, vals []string, g fga.Graph) []string {
	if len(g.Types) == 0 || idx < 0 || idx >= queryFieldCount(mode) {
		return nil
	}
	val := func(i int) string {
		if i < len(vals) {
			return vals[i]
		}
		return ""
	}
	var out []string
	switch {
	case idx == 1 && mode != "list-relations":
		// The third field is the object, or its bare type in list-objects.
		typ := strings.TrimSpace(typeOf(val(2)))
		known := false
		for _, t := range g.Types {
			if t.Name == typ {
				known = true
				for _, r := range t.Relations {
					if safeName(r.Name) {
						out = append(out, r.Name)
					}
				}
			}
		}
		if !known {
			for _, t := range g.Types {
				for _, r := range t.Relations {
					if safeName(r.Name) {
						out = append(out, r.Name)
					}
				}
			}
		}
	default:
		bareType := (mode == "list-objects" && idx == 2) || (mode == "list-users" && idx == 0)
		// A relation no type has, such as a half-typed one, narrows nothing.
		rel := strings.TrimSpace(val(1))
		hasRel := func(t fga.TypeNode) bool {
			return slices.ContainsFunc(t.Relations, func(r fga.Relation) bool { return r.Name == rel })
		}
		fits := func(t fga.TypeNode) bool { return len(t.Relations) > 0 }
		switch {
		case idx == 0:
			fits = func(t fga.TypeNode) bool {
				return slices.ContainsFunc(g.Edges, func(e fga.DiagramEdge) bool { return e.Kind == "direct" && e.To == t.Name })
			}
		case idx == 2 && slices.ContainsFunc(g.Types, hasRel):
			fits = hasRel
		}
		narrow := slices.ContainsFunc(g.Types, fits)
		for _, t := range g.Types {
			if !safeName(t.Name) || narrow && !fits(t) {
				continue
			}
			if bareType {
				out = append(out, t.Name)
			} else {
				out = append(out, t.Name+":")
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// relationNotes names, for each relation querySuggestions offers in field idx,
// the types that have it. It returns nil for every other field, and once the
// object (or object type) field names a type of the model.
func relationNotes(mode string, idx int, vals []string, g fga.Graph) map[string]string {
	if idx != 1 || mode == "list-relations" {
		return nil
	}
	object := ""
	if len(vals) > 2 {
		object = strings.TrimSpace(typeOf(vals[2]))
	}
	types := map[string][]string{}
	for _, t := range g.Types {
		if t.Name == object {
			return nil
		}
		if !safeName(t.Name) {
			continue
		}
		for _, r := range t.Relations {
			if safeName(r.Name) {
				types[r.Name] = append(types[r.Name], t.Name)
			}
		}
	}
	if len(types) == 0 {
		return nil
	}
	notes := make(map[string]string, len(types))
	for rel, names := range types {
		sort.Strings(names)
		notes[rel] = strings.Join(names, ", ")
	}
	return notes
}

// contextToggle labels the switch that shows a form's context fields.
const contextToggle = "Context + tuples"

// authMethod labels the profile form's choice of one.
const authMethod = "Sign-in"

// tintParts gives the leading fields, which ask for the parts of a tuple, the
// colour each part has elsewhere on screen.
func tintParts(fields []*field.Field, colors ...color.Color) {
	for i := range min(len(fields), len(colors)) {
		fields[i].SetTint(colors[i])
	}
}

// buildQueryForm builds the query form. The ABAC context + contextual-tuples
// fields are hidden behind a toggle so the common query stays three fields;
// flipping the toggle reveals them (see advanceQueryForm's rebuild).
// Values() = [a, b, c, show_context, context_json?, contextual?].
func buildQueryForm(mode string, w int, showContext bool, g fga.Graph) *field.Form {
	labels, ph := queryLabels(mode, g)
	fields := make([]*field.Field, 0, 4)
	for i := 0; i < queryFieldCount(mode); i++ {
		fields = append(fields, field.NewSuggested(labels[i], ph[i]))
	}
	fields = append(fields, field.NewSwitch(contextToggle, showContext))
	// list-relations asks for two parts of the question.
	if mode == "list-relations" {
		tintParts(fields, style.TupleUser, style.TupleObject)
	} else {
		tintParts(fields, style.TupleUser, style.TupleRelation, style.TupleObject)
	}
	// An id field wants type:id, a type field a type alone.
	switch mode {
	case "check":
		fields[0].WithValidate(vUser(ph[0]))
		fields[2].WithValidate(vAskedObject(ph[2]))
	case "list-objects":
		fields[0].WithValidate(vUser(ph[0]))
		fields[2].WithValidate(vType(ph[2]))
	case "list-users":
		fields[0].WithValidate(vType(ph[0]))
		fields[2].WithValidate(vAskedObject(ph[2]))
	case "list-relations":
		fields[0].WithValidate(vUser(ph[0]))
		fields[1].WithValidate(vAskedObject(ph[1]))
	}
	if showContext {
		fields = append(fields,
			field.NewExample("Context (JSON)", `{"current_time":"2023-01-01T00:00:00Z"}`).WithValidate(vJSON),
			field.NewExample("Contextual Tuples", "user:anne member team:eng; user:bob viewer doc:1").WithValidate(vContextualTuples),
		)
	}
	f := field.NewForm(fields...)
	f.SetWidth(w)
	if mode == "check" {
		f.SpreadPaste() // its first three fields are a whole tuple
	}
	f.SetName("query")
	return f
}

// refreshQuerySuggestions sets the model-based suggestions on the focused query
// field. The relation's candidates depend on the object just typed, so it runs
// after every key and whenever the form is rebuilt.
func (m *Model) refreshQuerySuggestions() {
	if m.qform == nil {
		return
	}
	i := m.qform.FocusedIndex()
	mode, vals := queryModes[m.qmode], m.qform.Values()
	m.qform.SetSuggestions(i, querySuggestions(mode, i, vals, m.graph))
	m.qform.SetSuggestionNotes(i, relationNotes(mode, i, vals, m.graph))
}

// buildCreateStoreForm builds the create-store form. Read with Values()[0].
func buildCreateStoreForm(w int) *field.Form {
	f := field.NewForm(field.NewExample("Store name", "my-store").WithValidate(vStoreName).WithSubmitCheck(vRequired("Store name required")))
	f.SetWidth(w)
	f.SetName("form")
	return f
}

// buildWriteTupleForm builds the add-tuple form. The optional condition fields
// (for `[user with …]` relations) appear only when the model defines
// conditions.
// Values() = [user, relation, object] or, with conditions,
// [user, relation, object, condition, condition_context].
func buildWriteTupleForm(w int, g fga.Graph) *field.Form {
	u, r, o := modelExamples(g)
	fields := []*field.Field{
		field.NewSuggested("User", u).WithValidate(vUser(u)).WithSubmitCheck(vRequired("User required")),
		field.NewSuggested("Relation", r).WithSubmitCheck(vRequired("Relation required")),
		field.NewSuggested("Object", o).WithValidate(vObject(o)).WithSubmitCheck(vRequired("Object required")),
	}
	tintParts(fields, style.TupleUser, style.TupleRelation, style.TupleObject)
	if g.HasConditions() {
		fields = append(fields,
			field.NewExample("Condition", "non_expired_grant"),
			field.NewExample("Condition context (JSON)", `{"grant_duration":"10m"}`).WithValidate(vJSON),
		)
	}
	f := field.NewForm(fields...)
	if g.HasConditions() {
		// Said at the Condition field, where it is put right.
		fields[3].WithSubmitCheck(func(name string) error {
			_, err := parseCondition(name, f.Values()[4])
			if errors.Is(err, errContextWithoutCondition) {
				return err
			}
			return nil
		})
	}
	f.SetWidth(w)
	f.SetRow(30, 20, 32) // user, relation and object, side by side when wide
	f.SpreadPaste()      // a copied tuple is one line of the first three
	f.SetName("form")
	return f
}

// buildTupleFilterForm builds the tuples section's server-side /read filter
// form, pre-filled with cur so editing is cumulative. Callers pass the draft
// filter, which is the active one except while a submit is in flight and after
// a refusal, when it is the text the user still has to fix. All three fields
// are optional; submitting them all empty clears the filter.
// Values() = [user, relation, object].
func buildTupleFilterForm(w int, cur tupleFilter, g fga.Graph) *field.Form {
	u, r, o := modelExamples(g)
	var f *field.Form
	other := func(i int) func() string {
		return func() string { return f.Values()[i] }
	}
	// The same decisions the --user, --relation and --object flags make, so
	// the two surfaces accept the same values; only the wording differs.
	fields := []*field.Field{
		field.NewSuggested("User", u).WithValidate(vReadUser(u)),
		field.NewSuggested("Relation", r).WithValidate(vReadRelation(r)),
		field.NewSuggested("Object", o).WithValidate(vReadObject(o)).WithSubmitCheck(vFilterObject(o, other(0), other(1))),
	}
	tintParts(fields, style.TupleUser, style.TupleRelation, style.TupleObject)
	f = field.NewForm(fields...)
	f.SetWidth(w)
	f.SetRow(30, 20, 32) // user, relation and object, side by side when wide
	f.SetValues([]string{cur.User, cur.Relation, cur.Object})
	f.SetName("form")
	return f
}

// tupleFilterFromForm reads buildTupleFilterForm's values back into a filter,
// trimming each field: a stray space would otherwise produce a filter that
// looks inactive in the header while still narrowing the read.
func tupleFilterFromForm(vals []string) tupleFilter {
	return fga.NewReadFilter(vals[0], vals[1], vals[2])
}

// findAsFilter is the server filter that asks for what "/" looked for, with the
// text in the field it belongs to, and the zero filter when that can't be told.
func findAsFilter(find string, g fga.Graph) tupleFilter {
	find = strings.TrimSpace(find)
	typ, _, typed := strings.Cut(find, ":")
	switch {
	case strings.ContainsAny(find, " \t"):
	case typed && (strings.Contains(find, "#") || slices.ContainsFunc(g.Types, func(t fga.TypeNode) bool {
		return t.Name == typ && len(t.Relations) == 0
	})):
		return tupleFilter{User: find}
	case typed:
		return tupleFilter{Object: find}
	case slices.ContainsFunc(g.Types, func(t fga.TypeNode) bool {
		return slices.ContainsFunc(t.Relations, func(r fga.Relation) bool { return r.Name == find })
	}):
		return tupleFilter{Relation: find}
	}
	return tupleFilter{}
}

// buildWriteAssertionForm builds the add/edit-assertion form. The context
// fields stay hidden until their switch is on, as in the query form.
// Values() = [user, relation, object, expect, show_context, context_json, contextual_tuples].
func buildWriteAssertionForm(w int, g fga.Graph) *field.Form {
	u, r, o := modelExamples(g)
	fields := []*field.Field{
		field.NewSuggested("User", u).WithValidate(vUser(u)).WithSubmitCheck(vRequired("User required")),
		field.NewSuggested("Relation", r).WithSubmitCheck(vRequired("Relation required")),
		field.NewSuggested("Object", o).WithValidate(vObject(o)).WithSubmitCheck(vRequired("Object required")),
		field.NewToggle("Expect", "Allowed", "Denied", true),
		field.NewSwitch(contextToggle, false),
		field.NewExample("Context (JSON)", `{"current_time":"2023-01-01T00:00:00Z"}`).WithValidate(vJSON),
		field.NewExample("Contextual Tuples", "user:anne member team:eng; user:bob viewer doc:1"),
	}
	tintParts(fields, style.TupleUser, style.TupleRelation, style.TupleObject)
	f := field.NewForm(fields...)
	f.SetWidth(w)
	f.SetRow(30, 20, 32) // user, relation and object, side by side when wide
	syncAssertionContext(f)
	f.SetName("form")
	return f
}

// syncAssertionContext shows the assertion form's context fields while their
// switch is on. Call it whenever the form's values may have changed.
func syncAssertionContext(f *field.Form) {
	on := f.Values()[4] == "true"
	f.SetVisible(5, on)
	f.SetVisible(6, on)
}

// authMethods is the ordered set of auth methods the profile form cycles
// through; authMethodIndex maps a method name to its position.
var authMethods = []string{
	config.AuthNone, config.AuthAPIToken, config.AuthClientCredentials, config.AuthPrivateKeyJWT,
}

func authMethodIndex(m string) int {
	for i, x := range authMethods {
		if x == m {
			return i
		}
	}
	return 0
}

// buildProfileForm builds the add/edit-profile form for a given auth method.
// Store ID and Model ID are optional connection fields, so a profile can be
// pinned to a specific store/model without using the store picker. The fields
// after the auth-method selector depend on the method; changing the selector
// rebuilds the form (see rebuildProfileForm). Field order:
//
//	add:  [name, api_url, store_id, model_id, auth_method, <method fields…>]
//	edit: [api_url, store_id, model_id, auth_method, <method fields…>]
func buildProfileForm(add bool, method string, w int, keeps bool, secret func(string) error) *field.Form {
	var fields []*field.Field
	if add {
		fields = append(fields, field.NewExample("Profile name", "staging").WithSubmitCheck(vRequired("Profile name required")))
	}
	fields = append(fields,
		field.New("API URL", config.DefaultAPIURL).WithValidate(vURL).Masked(cli.RedactedURL),
		field.New("Store ID", "store id (optional)"),
		field.New("Model ID", "model id (optional)"),
		field.NewSelect(authMethod, authMethods, authMethodIndex(method)),
	)
	// On edit we never pre-fill stored secrets, so the placeholder tells the
	// user that leaving a secret blank keeps the current one, if there is one.
	secretPlaceholder := func(hint string) string {
		if !keeps {
			return hint
		}
		return "leave blank to keep current"
	}
	switch method {
	case config.AuthAPIToken:
		fields = append(fields, field.New("API token", secretPlaceholder("token")).Secret().WithSubmitCheck(secret))
	case config.AuthClientCredentials:
		fields = append(fields,
			field.New("Client ID", "client id"),
			field.New("Client secret", secretPlaceholder("client secret")).Secret().WithSubmitCheck(secret),
			field.New("Token URL", issuerURLExample).WithValidate(vTokenURL).Masked(cli.RedactedURL),
			field.New("Audience", "https://api.us1.fga.dev/"),
			field.New("Scopes", "space-separated (optional)"),
		)
	case config.AuthPrivateKeyJWT:
		fields = append(fields,
			field.New("Client ID", "client id"),
			field.New("Token URL", issuerURLExample).WithValidate(vTokenURL).Masked(cli.RedactedURL),
			field.New("Audience (assertion)", "https://issuer/"),
			field.New("API audience", "https://api.us1.fga.dev/"),
			field.New("Key file", "/path/to/key.pem"),
			field.New("Signing method", "RS256"),
		)
	}
	f := field.NewForm(fields...)
	f.SetWidth(w)
	f.SetName("form")
	return f
}

// profileFormValues returns the SetValues slice pre-filling buildProfileForm for
// the given (existing) profile auth, matching the field order above.
func profileFormValues(add bool, apiURL, storeID, modelID string, a config.Auth) []string {
	method := a.Method
	if method == "" {
		method = config.AuthNone
	}
	var vals []string
	if add {
		vals = append(vals, "")
	}
	vals = append(vals, apiURL, storeID, modelID, method)
	// Secrets (token, client secret) are intentionally left blank rather than
	// pre-filled: they are never surfaced in the form. A blank secret field on
	// save means "keep the stored secret" (see the edit-profile handler).
	switch method {
	case config.AuthAPIToken:
		vals = append(vals, "")
	case config.AuthClientCredentials:
		vals = append(vals, a.ClientID, "", a.TokenURL, a.Audience, strings.Join(a.Scopes, " "))
	case config.AuthPrivateKeyJWT:
		vals = append(vals, a.ClientID, a.TokenURL, a.Audience, a.APIAudience, a.KeyFile, a.SigningMethod)
	}
	return vals
}

// profileFromForm reads a completed profile form's values back into a Profile
// (auth included). Store and model are read from their own fields, alongside
// api_url and auth.
func profileFromForm(add bool, vals []string) (name string, p config.Profile) {
	get := func(i int) string {
		if i < len(vals) {
			return strings.TrimSpace(vals[i])
		}
		return ""
	}
	i := 0
	if add {
		name = get(i)
		i++
	}
	p.APIURL = get(i)
	i++
	p.StoreID = get(i)
	i++
	p.ModelID = get(i)
	i++
	method := get(i)
	i++
	p.Auth.Method = method
	switch method {
	case config.AuthAPIToken:
		p.Auth.Token = get(i)
	case config.AuthClientCredentials:
		p.Auth.ClientID, p.Auth.ClientSecret, p.Auth.TokenURL, p.Auth.Audience = get(i), get(i+1), get(i+2), get(i+3)
		p.Auth.Scopes = strings.Fields(get(i + 4))
	case config.AuthPrivateKeyJWT:
		p.Auth.ClientID, p.Auth.TokenURL, p.Auth.Audience = get(i), get(i+1), get(i+2)
		p.Auth.APIAudience, p.Auth.KeyFile, p.Auth.SigningMethod = get(i+3), get(i+4), get(i+5)
	}
	if p.APIURL == "" {
		p.APIURL = config.DefaultAPIURL
	}
	return name, p
}
