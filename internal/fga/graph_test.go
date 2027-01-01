package fga

import (
	"strings"
	"testing"

	"encoding/json"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
)

func TestRenderHeatLegendAndGlyph(t *testing.T) {
	g := ParseModel(weightModel())
	out := g.Render()

	// Verify the weight legend is present in the header
	for _, word := range []string{"cheap", "moderate", "costly", "grows with your data"} {
		if !strings.Contains(out, word) {
			t.Errorf("weight legend missing %q in output:\n%s", word, out)
		}
	}

	// Verify heat glyphs appear before relation names
	for _, want := range []string{"●", "∞"} {
		if !strings.Contains(out, want) {
			t.Errorf("heat glyph %q not found in output:\n%s", want, out)
		}
	}

	// Spot-check a few relations have glyphs
	docOwner := findRel(t, g, "doc", "owner")
	if docOwner.Weight != 1 {
		t.Errorf("doc#owner should have weight 1, got %d", docOwner.Weight)
	}

	groupMember := findRel(t, g, "group", "member")
	if !groupMember.Recursive {
		t.Errorf("group#member should be recursive")
	}
}

func TestParseModelToRelation(t *testing.T) {
	// doc.viewer: [group, group#member]; group.member: [user]
	g := ParseModel(&openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "group", Relations: map[string]openfga.Userset{
				"member": openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"member": {DirectlyRelatedUserTypes: []openfga.RelationReference{{Type: "user"}}},
			}}},
			{Type: "doc", Relations: map[string]openfga.Userset{
				"viewer": openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{
					{Type: "group"}, {Type: "group", Relation: "member"},
				}},
			}}},
		},
	})
	var toGroup []DiagramEdge
	for _, e := range g.Edges {
		if e.From == "doc" && e.To == "group" {
			toGroup = append(toGroup, e)
		}
	}
	if len(toGroup) != 2 {
		t.Fatalf("want 2 doc→group edges (type and userset), got %+v", toGroup)
	}
	got := map[string]bool{}
	for _, e := range toGroup {
		got[e.ToRelation] = true
	}
	if !got[""] || !got["member"] {
		t.Errorf("want ToRelation set {\"\", \"member\"}, got %v", got)
	}
}

func TestParseModelTTUEdgesHaveNoToRelation(t *testing.T) {
	g := ParseModel(githubModel())
	seen := false
	for _, e := range g.Edges {
		if e.Kind == "ttu" {
			seen = true
			if e.ToRelation != "" {
				t.Errorf("ttu edge %+v must have empty ToRelation", e)
			}
		}
	}
	if !seen {
		t.Fatal("fixture has no ttu edge")
	}
}

func twoTupleModel() *openfga.AuthorizationModel {
	folderRef := []openfga.RelationReference{openfga.DirectType("folder")}
	return &openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "folder", Relations: map[string]openfga.Userset{"viewer": openfga.This()},
				Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
					"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
				}}},
			{Type: "doc", Relations: map[string]openfga.Userset{
				"parent":       openfga.This(),
				"owner_folder": openfga.This(),
				"can_view":     openfga.TupleTo("parent", "viewer"),
				"can_edit":     openfga.TupleTo("owner_folder", "viewer"),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"parent":       {DirectlyRelatedUserTypes: folderRef},
				"owner_folder": {DirectlyRelatedUserTypes: folderRef},
			}}},
		},
	}
}

func TestParseModelKeepsTTUEdgesPerVia(t *testing.T) {
	g := ParseModel(twoTupleModel())
	vias := map[string]bool{}
	direct := 0
	for _, e := range g.Edges {
		if e.From != "doc" || e.To != "folder" {
			continue
		}
		switch e.Kind {
		case "ttu":
			vias[e.Via] = true
		case "direct":
			direct++
		}
	}
	if len(vias) != 2 || !vias["parent"] || !vias["owner_folder"] {
		t.Errorf("want ttu edges via parent and owner_folder, got %v", vias)
	}
	if direct != 1 {
		t.Errorf("want exactly one direct doc->folder edge, got %d", direct)
	}
}

func TestGrantsDirectly(t *testing.T) {
	js, err := transformer.TransformDSLToJSON(`model
  schema 1.1
type user
type document
  relations
    define a: [user]
    define b: [user]
    define plain: [user]
    define union: [user] or a
    define both: [user] and b
    define both_in_union: ([user] and b) or a
    define union_in_both: ([user] or a) and b
    define except: [user] but not b
    define except_in_union: ([user] but not b) or a
    define computed: a
`)
	if err != nil {
		t.Fatal(err)
	}
	var am openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(js), &am); err != nil {
		t.Fatal(err)
	}
	am.ID = "m1"
	g := ParseModel(&am)
	for rel, want := range map[string]bool{
		"plain": true, "union": true, "both": true, "union_in_both": true, "except": true,
		"both_in_union": false, "except_in_union": false, "computed": false, "missing": false,
	} {
		if got := g.GrantsDirectly("document", rel); got != want {
			t.Errorf("GrantsDirectly(document, %s) = %v, want %v", rel, got, want)
		}
	}
	if g.GrantsDirectly("folder", "plain") || (Graph{}).GrantsDirectly("document", "plain") {
		t.Error("an unknown type or model grants nothing directly")
	}
	if g.ModelID() != "m1" || (Graph{}).ModelID() != "" {
		t.Errorf("ModelID = %q", g.ModelID())
	}
}

func TestPlainLink(t *testing.T) {
	js, err := transformer.TransformDSLToJSON(`model
  schema 1.1
type user
type team
  relations
    define member: [user]
type folder
type document
  relations
    define group: [team#member]
    define conditioned: [team#member with before]
    define both: [team#member, team#member with before]
    define public: [user:*]
    define parent: [folder]

condition before(x: int) {
  x < 1
}
`)
	if err != nil {
		t.Fatal(err)
	}
	var am openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(js), &am); err != nil {
		t.Fatal(err)
	}
	g := ParseModel(&am)
	for name, tc := range map[string]struct {
		subject, relation, object string
		want                      bool
	}{
		"plain group":              {"team:eng#member", "group", "document:1", true},
		"conditioned group":        {"team:eng#member", "conditioned", "document:1", false},
		"group accepted both ways": {"team:eng#member", "both", "document:1", false},
		"public entry":             {"user:*", "public", "document:1", true},
		"plain parent":             {"folder:x", "parent", "document:1", true},
		"one user, public only":    {"user:anne", "public", "document:1", false},
		"public, plain only":       {"user:*", "group", "document:1", false},
		"a type, not its group":    {"team:eng", "group", "document:1", false},
		"unknown type":             {"folder:x", "parent", "nope:1", false},
		"unknown relation":         {"folder:x", "nope", "document:1", false},
	} {
		if got := g.PlainLink(tc.subject, tc.relation, tc.object); got != tc.want {
			t.Errorf("%s: PlainLink = %v, want %v", name, got, tc.want)
		}
	}
	if (Graph{}).PlainLink("folder:x", "parent", "document:1") {
		t.Error("a graph with no source vouches for no link")
	}
}
