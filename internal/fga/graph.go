package fga

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// RelationEdge describes one resolution path for a relation.
type RelationEdge struct {
	// Kind is "direct", "computed", or "ttu" (tuple-to-userset).
	Kind string `json:"kind"`
	// Label is a human-readable description of the edge target.
	Label string `json:"label"`
}

// Relation is a single relation on a type with its resolution edges.
type Relation struct {
	Name  string         `json:"name"`
	Edges []RelationEdge `json:"edges"`
	// Weight is how many lookups deep a check of the relation goes (>=1), the
	// number the cost view shows; -1 when Recursive: it grows with the data.
	Weight    int  `json:"weight"`
	Recursive bool `json:"recursive"`
}

// TypeNode is one object type in the model with its relations.
type TypeNode struct {
	Name      string     `json:"name"`
	Relations []Relation `json:"relations"`
}

// DiagramEdge is a directed dependency between two object types: type From has
// a relation that can be satisfied by users (or usersets) of type To. Kind is
// "direct" or "ttu" (tuple-to-userset / inherited). Via names the relation the
// dependency flows through (the relation on From for direct edges, the tupleset
// relation for ttu edges). ToRelation is the relation on To when a direct edge
// comes from a userset assignment (type#relation); it is empty for plain type
// assignments and for every ttu edge.
type DiagramEdge struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Kind       string `json:"kind"`
	Via        string `json:"via"`
	ToRelation string `json:"to_relation,omitempty"`
}

// Graph is the parsed, render-ready view of an authorization model.
type Graph struct {
	SchemaVersion string     `json:"schema_version"`
	Types         []TypeNode `json:"types"`
	// Edges are the inter-type dependencies used to draw the node-link diagram.
	Edges []DiagramEdge `json:"edges"`
	// src is retained so the weighted-graph view can be built on demand; it is
	// never serialized.
	src *openfga.AuthorizationModel
}

// HasConditions reports whether the model defines any ABAC conditions.
func (g Graph) HasConditions() bool {
	return g.src != nil && len(g.src.Conditions) > 0
}

// PlainLink reports whether the model accepts subject's shape ("team:x#member",
// "user:*", "folder:x") on relation of object's type, and never with a
// condition, so a tuple of that shape always holds.
func (g Graph) PlainLink(subject, relation, object string) bool {
	plain, conditioned := g.linkRefs(subject, relation, object)
	return plain && !conditioned
}

// AcceptsUnconditioned reports whether the model accepts a tuple of subject's
// shape on relation of object's type with no condition on it.
func (g Graph) AcceptsUnconditioned(subject, relation, object string) bool {
	plain, _ := g.linkRefs(subject, relation, object)
	return plain
}

// linkRefs says whether subject's shape is accepted on relation of object's
// type without a condition, and whether it is with one.
func (g Graph) linkRefs(subject, relation, object string) (plain, conditioned bool) {
	if g.src == nil {
		return false, false
	}
	typ, _, _ := strings.Cut(object, ":")
	name, member, _ := strings.Cut(subject, "#")
	subjectType, id, _ := strings.Cut(name, ":")
	for _, td := range g.src.TypeDefinitions {
		if td.Type != typ || td.Metadata == nil {
			continue
		}
		for _, ref := range td.Metadata.Relations[relation].DirectlyRelatedUserTypes {
			if ref.Type != subjectType || ref.Relation != member || (ref.Wildcard != nil) != (id == "*") {
				continue
			}
			if ref.Condition != "" {
				conditioned = true
			} else {
				plain = true
			}
		}
	}
	return plain, conditioned
}

// ModelID is the id of the model the graph was parsed from, "" when unknown.
func (g Graph) ModelID() string {
	if g.src == nil {
		return ""
	}
	return g.src.ID
}

// GrantsDirectly reports whether a tuple naming the user on typ#relation grants
// the relation by itself, given that the relation is known to hold.
func (g Graph) GrantsDirectly(typ, relation string) bool {
	if g.src == nil {
		return false
	}
	for _, td := range g.src.TypeDefinitions {
		if td.Type == typ {
			rule, ok := td.Relations[relation]
			return ok && directAlone(rule, true)
		}
	}
	return false
}

// BuiltOn lists the relations of typ whose rule names relation, itself or
// through others, the nearest first: those that follow from it alone, and those
// it is only a part of, by an "and" or a "but not".
func (g Graph) BuiltOn(typ, relation string) (follows, partly []string) {
	if g.src == nil {
		return nil, nil
	}
	for _, td := range g.src.TypeDefinitions {
		if td.Type != typ {
			continue
		}
		names := slices.Sorted(maps.Keys(td.Relations))
		reached := func(alone bool) []string {
			got := []string{relation}
			for {
				before := got
				for _, name := range names {
					if !slices.Contains(got, name) && namesOneOf(td.Relations[name], before, alone) {
						got = append(got, name)
					}
				}
				if len(got) == len(before) {
					return got[1:]
				}
			}
		}
		follows = reached(true)
		partly = slices.DeleteFunc(reached(false), func(name string) bool { return slices.Contains(follows, name) })
	}
	return follows, partly
}

// namesOneOf reports whether rule names one of held where it grants. With alone
// it also has to be enough: every side of an "and", and no "but not".
func namesOneOf(rule openfga.Userset, held []string, alone bool) bool {
	one := func(u openfga.Userset) bool { return namesOneOf(u, held, alone) }
	switch {
	case rule.ComputedUserset != nil:
		return slices.Contains(held, rule.ComputedUserset.Relation)
	case rule.Union != nil:
		return slices.ContainsFunc(rule.Union.Child, one)
	case rule.Intersection != nil && alone:
		return !slices.ContainsFunc(rule.Intersection.Child, func(u openfga.Userset) bool { return !one(u) })
	case rule.Intersection != nil:
		return slices.ContainsFunc(rule.Intersection.Child, one)
	case rule.Difference != nil:
		return !alone && one(rule.Difference.Base)
	}
	return false
}

// directAlone looks for a this that is enough on its own. known says the rule
// itself is known to hold, which carries to the children of an intersection
// and the base of an exclusion, not to the children of a union.
func directAlone(rule openfga.Userset, known bool) bool {
	alone := func(known bool) func(openfga.Userset) bool {
		return func(u openfga.Userset) bool { return directAlone(u, known) }
	}
	switch {
	case rule.This != nil:
		return true
	case rule.Union != nil:
		return slices.ContainsFunc(rule.Union.Child, alone(false))
	case rule.Intersection != nil:
		return known && slices.ContainsFunc(rule.Intersection.Child, alone(true))
	case rule.Difference != nil:
		return known && directAlone(rule.Difference.Base, true)
	}
	return false
}

// RelationsForObject returns every relation defined on the type of object (the
// part before the ":"), in the graph's sorted order. It backs the
// list-relations query, which tests a user against all of them. It errors when
// object carries no type, the type is absent from the model, or the type has no
// relations — none of which yield anything to test.
func (g Graph) RelationsForObject(object string) ([]string, error) {
	typ, _, ok := strings.Cut(object, ":")
	if !ok || typ == "" {
		return nil, fmt.Errorf("object %q has no type (expected type:id)", object)
	}
	for _, t := range g.Types {
		if t.Name != typ {
			continue
		}
		if len(t.Relations) == 0 {
			return nil, fmt.Errorf("type %q has no relations to test", typ)
		}
		rels := make([]string, len(t.Relations))
		for i, r := range t.Relations {
			rels[i] = r.Name
		}
		return rels, nil
	}
	return nil, fmt.Errorf("type %q is not defined in the model", typ)
}

// RenderWeightedDiagram draws the fully-expanded weighted graph (relation,
// operator, direct-grouping and terminal-type nodes with per-terminal-type
// weights), in the style of openfga/model-visualizer. It is built lazily so the
// text and JSON model-graph outputs, which never use it, do not pay for it.
func (g Graph) RenderWeightedDiagram() string {
	if g.src == nil {
		return style.Faint.Render("no authorization model in this store")
	}
	return buildWeightedGraph(g.src).render()
}

// PrepareWeighted is PrepareDiagram for the cost view, opened on the type from.
func (g Graph) PrepareWeighted(from string) func() *DiagramCache {
	theme, light := style.Active.Name, style.IsLight()
	var draw func() costMark
	if g.src == nil {
		out := g.RenderWeightedDiagram()
		draw = func() costMark {
			return func(string) (string, CardBounds) { return out, CardBounds{} }
		}
	} else {
		draw = buildWeightedGraph(g.src).prepare()
	}
	return func() *DiagramCache {
		mark := draw()
		out, first := mark(from)
		return &DiagramCache{weighted: weightedDiagram{types: g.Types, theme: theme, light: light, mark: mark, from: from, out: out, first: first}}
	}
}

// weightedDiagram is the last weighted graph drawn and what it was drawn from.
type weightedDiagram struct {
	types []TypeNode
	theme string
	light bool
	// mark draws the layout for another type than from, which out and first are.
	mark  costMark
	from  string
	out   string
	first CardBounds
}

// CostFirst is the card the cost view last drawn through dc marks and opens on,
// placed within the view's body, under the legend. Type is the node's name.
func (dc *DiagramCache) CostFirst() CardBounds { return dc.weighted.first }

// RenderWeightedCached is RenderWeightedDiagram, laid out again only when the
// model or the theme changed; another type only moves the mark. A nil cache
// always lays out.
func (g Graph) RenderWeightedCached(cache *DiagramCache, from string) string {
	if len(g.Types) == 0 {
		return g.RenderWeightedDiagram()
	}
	if cache == nil {
		return g.PrepareWeighted(from)().weighted.out
	}
	if !g.Holds(cache, true, DiagramOptions{}) {
		cache.Take(g.PrepareWeighted(from)())
	}
	if w := &cache.weighted; w.from != from {
		w.from = from
		w.out, w.first = w.mark(from)
	}
	return cache.weighted.out
}

// ParseModel converts an authorization model into a Graph by interpreting the
// relation rewrite rules and the directly-related-user-types metadata. Slices
// are initialized (never nil) so `--json` output serializes empty collections
// as [] rather than null.
func ParseModel(m *openfga.AuthorizationModel) Graph {
	g := Graph{SchemaVersion: m.SchemaVersion, Types: []TypeNode{}, Edges: []DiagramEdge{}}
	seen := map[string]bool{}
	for _, td := range m.TypeDefinitions {
		node := TypeNode{Name: td.Type, Relations: []Relation{}}

		// Collect relation names and sort for stable output.
		names := make([]string, 0, len(td.Relations))
		for name := range td.Relations {
			names = append(names, name)
		}
		sort.Strings(names)

		direct := directTypesByRelation(td.Metadata)

		for _, name := range names {
			rel := Relation{Name: name, Edges: []RelationEdge{}}
			// Directly assignable types from metadata.
			for _, dt := range direct[name] {
				rel.Edges = append(rel.Edges, RelationEdge{Kind: "direct", Label: dt})
				// Inter-type dependency: this type points at the target type.
				toRel := ""
				if i := strings.Index(dt, "#"); i >= 0 {
					toRel = dt[i+1:]
				}
				addEdge(&g, &seen, DiagramEdge{From: td.Type, To: typePart(dt), Kind: "direct", Via: name, ToRelation: toRel})
			}
			// Computed/TTU edges from the rewrite rule.
			for _, e := range rewriteEdges(td.Relations[name]) {
				rel.Edges = append(rel.Edges, e)
				// A tuple-to-userset edge "target from via" inherits through the
				// type(s) the tupleset relation `via` points to.
				if e.Kind == "ttu" {
					if _, via, ok := SplitTTU(e.Label); ok {
						for _, parent := range direct[via] {
							addEdge(&g, &seen, DiagramEdge{From: td.Type, To: typePart(parent), Kind: "ttu", Via: via})
						}
					}
				}
			}
			node.Relations = append(node.Relations, rel)
		}
		g.Types = append(g.Types, node)
	}

	weights := computeWeights(m)
	for ti := range g.Types {
		for ri := range g.Types[ti].Relations {
			w := weights[g.Types[ti].Name+"#"+g.Types[ti].Relations[ri].Name]
			if w == weightRecursive {
				g.Types[ti].Relations[ri].Weight = weightRecursive
				g.Types[ti].Relations[ri].Recursive = true
			} else {
				g.Types[ti].Relations[ri].Weight = w
			}
		}
	}
	g.src = m
	return g
}

// addEdge appends a deduplicated inter-type edge, skipping self-references and
// empty targets.
func addEdge(g *Graph, seen *map[string]bool, e DiagramEdge) {
	if e.To == "" || e.To == e.From {
		return
	}
	key := e.From + "\x00" + e.To + "\x00" + e.Kind + "\x00" + e.ToRelation
	if e.Kind == "ttu" {
		key += "\x00" + e.Via
	}
	if (*seen)[key] {
		return
	}
	if *seen == nil {
		*seen = map[string]bool{}
	}
	(*seen)[key] = true
	g.Edges = append(g.Edges, e)
}

// typePart returns the object type from a directly-related-user-type label such
// as "user", "group#member", or "user:*".
func typePart(label string) string {
	if i := strings.IndexAny(label, "#:"); i >= 0 {
		return label[:i]
	}
	return label
}

// SplitTTU parses a tuple-to-userset edge label of the form "target from via".
func SplitTTU(label string) (target, via string, ok bool) {
	parts := strings.SplitN(label, " from ", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// directTypesByRelation extracts each relation's directly-related user types from
// the type definition's metadata.
func directTypesByRelation(metadata *openfga.Metadata) map[string][]string {
	out := map[string][]string{}
	if metadata == nil {
		return out
	}
	for rel, relMeta := range metadata.Relations {
		for _, ref := range relMeta.DirectlyRelatedUserTypes {
			if ref.Type == "" {
				continue
			}
			label := ref.Type
			switch {
			case ref.Relation != "":
				label = ref.Type + "#" + ref.Relation
			case ref.Wildcard != nil:
				label = ref.Type + ":*"
			}
			out[rel] = append(out[rel], label)
		}
	}
	return out
}

// rewriteEdges interprets a userset rewrite rule into computed/ttu edges,
// recursing through union/intersection/difference. Direct ("this") nodes are
// ignored here because they are already represented via metadata.
func rewriteEdges(rule openfga.Userset) []RelationEdge {
	var edges []RelationEdge

	// rule.This is direct assignment; covered by metadata, ignored here.
	if cu := rule.ComputedUserset; cu != nil && cu.Relation != "" {
		edges = append(edges, RelationEdge{Kind: "computed", Label: cu.Relation})
	}
	if ttu := rule.TupleToUserset; ttu != nil {
		via := ttu.Tupleset.Relation
		target := ttu.ComputedUserset.Relation
		if target != "" {
			edges = append(edges, RelationEdge{Kind: "ttu", Label: fmt.Sprintf("%s from %s", target, via)})
		}
	}
	for _, set := range []*openfga.Usersets{rule.Union, rule.Intersection} {
		if set == nil {
			continue
		}
		for _, child := range set.Child {
			edges = append(edges, rewriteEdges(child)...)
		}
	}
	if diff := rule.Difference; diff != nil {
		edges = append(edges, rewriteEdges(diff.Base)...)
		for _, e := range rewriteEdges(diff.Subtract) {
			e.Label = "not " + e.Label
			edges = append(edges, e)
		}
	}
	return edges
}

// edgeGlyph returns a colored glyph and legend hint for an edge kind.
func edgeGlyph(kind string) string {
	switch kind {
	case "direct":
		return lipgloss.NewStyle().Foreground(style.Green).Render("←")
	case "computed":
		return lipgloss.NewStyle().Foreground(style.Cyan).Render("=")
	case "ttu":
		return lipgloss.NewStyle().Foreground(style.Amber).Render("⇡")
	default:
		return "·"
	}
}

// Render draws the graph as a colored tree with a legend. width is advisory.
func (g Graph) Render() string {
	var b strings.Builder

	legend := strings.Join([]string{
		edgeGlyph("direct") + " " + style.Faint.Render("directly assignable"),
		edgeGlyph("computed") + " " + style.Faint.Render("implied by relation"),
		edgeGlyph("ttu") + " " + style.Faint.Render("inherited (tuple-to-userset)"),
	}, "    ")
	b.WriteString(style.Subtitle.Render("schema "+style.SanitizeTerminal(g.SchemaVersion)) + "    " + legend + "\n")
	b.WriteString(weightLegend() + "\n\n")

	for ti, t := range g.Types {
		b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(style.Violet).Render(style.SanitizeTerminal(t.Name)))
		b.WriteString("\n")
		for ri, r := range t.Relations {
			lastRel := ri == len(t.Relations)-1
			relBranch := "├─"
			relIndent := "│  "
			if lastRel {
				relBranch = "└─"
				relIndent = "   "
			}
			glyph, color := r.heatGlyph()
			b.WriteString(style.Faint.Render(relBranch) + " " + lipgloss.NewStyle().Foreground(color).Render(string(glyph)) + " " + style.Key.Render(style.SanitizeTerminal(r.Name)) + "\n")
			if len(r.Edges) == 0 {
				b.WriteString(style.Faint.Render(relIndent+"└─ ") + style.Faint.Render("(no resolutions)") + "\n")
				continue
			}
			for ei, e := range r.Edges {
				lastEdge := ei == len(r.Edges)-1
				edgeBranch := "├─"
				if lastEdge {
					edgeBranch = "└─"
				}
				b.WriteString(style.Faint.Render(relIndent+edgeBranch+" ") + edgeGlyph(e.Kind) + " " + style.Value.Render(style.SanitizeTerminal(e.Label)) + "\n")
			}
		}
		if ti != len(g.Types)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// Summary returns a one-line summary like "4 types, 11 relations".
func (g Graph) Summary() string {
	rels := 0
	for _, t := range g.Types {
		rels += len(t.Relations)
	}
	return fmt.Sprintf("%d types, %d relations", len(g.Types), rels)
}
