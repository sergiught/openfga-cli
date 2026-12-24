package mapping

// RelationUse is one directly assignable relation of a model and whether the
// mapping writes it.
type RelationUse struct {
	Type, Relation string
	Written        bool
}

// RelationUses is every directly assignable relation of ix, by type then name,
// and whether a tuple of d writes it. unknown counts the tuples whose object
// type or relation is only known when they run. A tuple the server would refuse
// for its literal user or object is neither.
func RelationUses(d *Document, ix *ModelIndex) (uses []RelationUse, unknown int) {
	if ix.Empty() {
		return nil, 0
	}
	written := map[[2]string]bool{}
	for _, r := range d.Rules {
		all := r.Tuples
		if r.Iterator != nil {
			all = append(append([]Tuple{}, all...), r.Iterator.Tuples...)
		}
		for _, t := range all {
			if r.Action == "delete" || t.Action == "delete" || t.User == "" || t.Object == "" ||
				userShape(t.User, false) != "" || objectShape(t.Object) != "" {
				continue
			}
			typ, ok := literalObjectType(t.Object)
			if !ok || !fixed(t.Relation) {
				unknown++
				continue
			}
			written[[2]string{typ, t.Relation}] = true
		}
	}
	for _, typ := range ix.TypeNames() {
		for _, rel := range ix.RelationsFor(typ) {
			if len(ix.UserTypesFor(typ, rel)) > 0 {
				uses = append(uses, RelationUse{Type: typ, Relation: rel, Written: written[[2]string{typ, rel}]})
			}
		}
	}
	return uses, unknown
}
