package fga

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// docsDSL has every kind of rule a line can come from.
const docsDSL = `model
  schema 1.1

type user

type group
  relations
    define member: [user, group#member]

type folder
  relations
    define parent: [folder]
    define owner: [user]
    define viewer: [user, user:*, group#member] or owner or viewer from parent

type document
  relations
    define parent: [folder]
    define approved: [user]
    define banned: [user]
    define editor: [user, user with in_office_hours, group#member with in_office_hours]
    define viewer: ([user, user:*] or editor or viewer from parent) but not banned
    define can_share: [user] and editor
    define can_publish: editor and approved

condition in_office_hours(hour: int) {
  hour >= 9 && hour < 17
}
`

// drawnLines writes each line as "from → to", ending at the row or title the line
// ends at with walked open on walkedType.
func drawnLines(g Graph, walkedType, walked string) []string {
	var out []string
	for _, l := range g.lines() {
		from, to := l.from, l.to
		if l.fromRel != "" {
			from += "#" + l.fromRel
		}
		open := ""
		if l.to == walkedType {
			open = walked
		}
		if head := l.head(open); head != "" {
			to += "#" + head
		}
		out = append(out, from+" → "+to)
	}
	return out
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLinesOfTheGithubSample(t *testing.T) {
	wantLines(t, drawnLines(sampleGraphs(t)["github"], "", ""),
		"user → team#member",
		"user → organization",
		"user → repo",
		"team#member → repo",
		"organization → repo#owner",
	)
}

func TestLinesOfAModelWithEveryKindOfRule(t *testing.T) {
	// user:* and user are one line, and folder's own parent draws none.
	wantLines(t, drawnLines(parseDSL(t, docsDSL), "", ""),
		"user → group#member",
		"user → folder",
		"user → document",
		"group#member → folder#viewer",
		"group#member → document#editor",
		"folder → document#parent",
	)
}

func TestLineEndsAtTheOpenRelationWhenItAccepts(t *testing.T) {
	g := parseDSL(t, docsDSL)
	wantLines(t, drawnLines(g, "document", "viewer"),
		"user → group#member",
		"user → folder",
		"user → document#viewer",
		"group#member → folder#viewer",
		"group#member → document#editor",
		"folder → document#parent",
	)
}

func TestLineListsItsRelationsInTheCardsOrder(t *testing.T) {
	g := parseDSL(t, docsDSL)
	for _, l := range g.lines() {
		if l.from != "user" || l.to != "document" {
			continue
		}
		var want []string
		for _, f := range g.Facts("document") {
			if slices.Contains([]string{"approved", "banned", "editor", "viewer", "can_share"}, f.Name) {
				want = append(want, f.Name)
			}
		}
		if !slices.Equal(l.rels, want) {
			t.Errorf("relations = %v, want %v", l.rels, want)
		}
		return
	}
	t.Fatal("no line from user to document")
}

func TestLinesIntoATuplesetOfTwoTypes(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type folder
  relations
    define viewer: [user]
type drive
  relations
    define viewer: [user]
type doc
  relations
    define parent: [folder, drive]
    define viewer: viewer from parent
`)
	wantLines(t, drawnLines(g, "", ""),
		"user → folder#viewer",
		"user → drive#viewer",
		"folder → doc#parent",
		"drive → doc#parent",
	)
}

func TestNoLinesWithoutRelations(t *testing.T) {
	if got := drawnLines(parseDSL(t, "model\n  schema 1.1\ntype user\n"), "", ""); got != nil {
		t.Errorf("lines = %v, want none", got)
	}
}

func TestLinesComeInTheSameOrderEveryTime(t *testing.T) {
	g := ParseModel(stressModel(t))
	want := drawnLines(g, "", "")
	for range 5 {
		if got := drawnLines(g, "", ""); !slices.Equal(got, want) {
			t.Fatalf("order changed:\n%v\n%v", got, want)
		}
	}
}

// Every type a relation accepts has exactly one line that names the relation,
// and there is no other line.
func TestEveryAcceptedTypeHasOneLine(t *testing.T) {
	graphs := sampleGraphs(t)
	graphs["large"] = ParseModel(largeModel(t))
	graphs["stacked"] = ParseModel(stackedModel(t))
	graphs["stress"] = ParseModel(stressModel(t))

	for name, g := range graphs {
		want := map[string]bool{} // "from to relation"
		for _, typ := range g.Types {
			for _, r := range typ.Relations {
				for _, e := range r.Edges {
					from := strings.TrimSuffix(e.Label, ":*")
					if e.Kind == "direct" && typePart(from) != typ.Name {
						want[from+" "+typ.Name+" "+r.Name] = true
					}
				}
			}
		}

		got, pairs := map[string]bool{}, map[string]bool{}
		for _, l := range g.lines() {
			from := l.from
			if l.fromRel != "" {
				from += "#" + l.fromRel
			}
			if pairs[from+" "+l.to] || len(l.rels) == 0 {
				t.Errorf("%s: second or empty line %s to %s", name, from, l.to)
			}
			pairs[from+" "+l.to] = true
			for _, rel := range l.rels {
				key := from + " " + l.to + " " + rel
				if got[key] {
					t.Errorf("%s: %q twice", name, key)
				}
				got[key] = true
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: lines name %v, the model accepts %v", name, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
		}
	}
}
