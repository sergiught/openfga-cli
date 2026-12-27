package fga

import "slices"

// line is one line of the drawing: from what a tuple can name to the type that accepts it.
type line struct {
	from, fromRel string // "team", "member" for team#member; fromRel "" for the type itself
	to            string
	rels          []string // the relations of to that accept it, in the cards' order
	kind          string   // cost view: which of its kinds of line
}

// lines is one line for each pair of what a tuple can name and the type that
// accepts it, in the order of the types and their cards. A type that accepts
// itself has none: its row says so with ↻. "x from y" has none of its own, the
// line into y is that one.
func (g Graph) lines() []line {
	x := g.explainer()
	var lines []line
	for _, t := range g.Types {
		at := map[RelationRef]int{} // the line of each source of t, by type and userset relation
		for _, f := range g.Facts(t.Name) {
			for _, ref := range x.refs(RelationRef{t.Name, f.Name}) {
				if ref.Type == t.Name {
					continue
				}
				from := RelationRef{ref.Type, ref.Relation}
				i, ok := at[from]
				if !ok {
					i, at[from] = len(lines), len(lines)
					lines = append(lines, line{from: ref.Type, fromRel: ref.Relation, to: t.Name})
				}
				// user, user:* and user with a condition are one line.
				if !slices.Contains(lines[i].rels, f.Name) {
					lines[i].rels = append(lines[i].rels, f.Name)
				}
			}
		}
	}
	return lines
}

// head is the relation row the line ends at, "" for the title. walked is the open relation of the type, or "".
func (l line) head(walked string) string {
	switch {
	case slices.Contains(l.rels, walked):
		return walked
	case len(l.rels) == 1:
		return l.rels[0]
	}
	return ""
}
