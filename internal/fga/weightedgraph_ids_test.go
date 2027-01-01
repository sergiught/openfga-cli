package fga

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
)

const costModel = `model
  schema 1.1
type user
type document
  relations
    define banned: [user]
    define editor: [user]
    define viewer: ([user] or editor) but not banned
    define can_share: viewer
`

// costView draws dsl's cost view as it opens from the type named from.
func costView(t *testing.T, dsl, from string) (lines []string, out string, marked CardBounds) {
	t.Helper()
	dc := ParseModel(dslModel(t, dsl)).PrepareWeighted(from)()
	out = dc.HeldWeighted()
	_, body, _ := strings.Cut(ansi.Strip(out), "\n\n")
	return strings.Split(body, "\n"), out, dc.CostFirst()
}

// costCard is the rows of the first card named name, and where it starts.
func costCard(t *testing.T, lines []string, name string) (x, y int, inside []string) {
	t.Helper()
	for y, line := range lines {
		before, _, ok := strings.Cut(line, "╭─ "+name+" ─")
		if !ok {
			continue
		}
		x = len([]rune(before))
		width := slices.Index([]rune(line)[x:], '╮') + 1
		for _, row := range lines[y+1:] {
			r := []rune(row)
			if r[x] == '╰' {
				return x, y, inside
			}
			inside = append(inside, string(r[x:min(len(r), x+width+1)]))
		}
	}
	t.Fatalf("no card %q in:\n%s", name, strings.Join(lines, "\n"))
	return 0, 0, nil
}

func TestCostOfAnOperatorInsideAnother(t *testing.T) {
	lines, _, _ := costView(t, costModel, "")
	_, _, inside := costCard(t, lines, "union")
	if !strings.Contains(strings.Join(inside, "\n"), "⚖ user: 1") {
		t.Errorf("the union inside the exclusion shows no cost: %q", inside)
	}
}

func TestCostExclusionNamesTheBranchTakenAway(t *testing.T) {
	lines, _, _ := costView(t, costModel, "")
	_, _, inside := costCard(t, lines, "exclusion")
	var marked []string
	for _, row := range inside {
		if strings.Contains(row, "but not") {
			marked = append(marked, row)
		}
	}
	// Its own row, with its own line out of the card.
	if len(marked) != 1 || !strings.Contains(marked[0], "but not banned ├") {
		t.Fatalf("no row of its own for the branch taken away: %q", inside)
	}
	if n := strings.Count(strings.Join(inside, "\n"), "├"); n != 2 {
		t.Errorf("the exclusion has %d lines out, want one per branch: %q", n, inside)
	}
}

func TestCostViewMarksTheFirstRelationOfTheType(t *testing.T) {
	for from, want := range map[string]string{"document": "document#banned", "user": "user"} {
		lines, out, marked := costView(t, costModel, from)
		x, y, _ := costCard(t, lines, want)
		if marked.X != x || marked.Y != y {
			t.Errorf("from %s: the view opens at %d,%d, want %s at %d,%d", from, marked.X, marked.Y, want, x, y)
		}
		_, body, _ := strings.Cut(out, "\n\n")
		if got := cellStyle(body, x, y); !strings.Contains(got, fgCode(style.Primary)) {
			t.Errorf("from %s: %s is not marked: %q", from, want, got)
		}
	}
}

// A relation that nothing builds on starts its own tree at the left edge, so
// that no other tree's line runs past it.
func TestCostRootsStandAtTheLeft(t *testing.T) {
	const dsl = `model
  schema 1.1
type user
type team
  relations
    define member: [user, team#member]
type document
  relations
    define parent: [document]
    define banned: [user]
    define owner: [user, team#member]
    define editor: [user] or owner
    define viewer: ([user] or editor or viewer from parent) but not banned
    define audit: owner
`
	lines, _, _ := costView(t, dsl, "")
	left, top, _ := costCard(t, lines, "document#audit")
	if left != margin {
		t.Errorf("document#audit starts at column %d, want %d", left, margin)
	}
	// Free rows around it.
	for _, y := range []int{top - 1, top + 3} {
		if y >= 0 && y < len(lines) && strings.TrimSpace(string([]rune(lines[y] + strings.Repeat(" ", 20))[:20])) != "" {
			t.Errorf("row %d beside document#audit is not free: %q", y, lines[y])
		}
	}
}
