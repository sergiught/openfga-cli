package viz

import (
	"slices"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

var anne = TupleRef{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}

// cells lays a plain line out by screen column; a wide rune takes two.
func cells(line string) []rune {
	var out []rune
	for _, r := range line {
		out = append(out, r)
		for range lipgloss.Width(string(r)) - 1 {
			out = append(out, 0)
		}
	}
	return out
}

// assertCards walks every card from its top corners to its bottom ones.
func assertCards(t *testing.T, out string) {
	t.Helper()
	var grid [][]rune
	for _, ln := range strings.Split(ansi.Strip(out), "\n") {
		grid = append(grid, cells(ln))
	}
	at := func(y, x int) rune {
		if y < len(grid) && x < len(grid[y]) {
			return grid[y][x]
		}
		return -1
	}
	cards := 0
	for y, row := range grid {
		for x, r := range row {
			if r != '╭' {
				continue
			}
			end := x + slices.Index(row[x:], '╮')
			if end < x {
				t.Fatalf("card without a top right corner:\n%s", ansi.Strip(out))
			}
			i := y + 1
			for at(i, x) == '│' && at(i, end) == '│' {
				i++
			}
			if at(i, x) != '╰' || at(i, end) != '╯' {
				t.Fatalf("card borders not aligned at row %d:\n%s", i, ansi.Strip(out))
			}
			cards++
		}
	}
	if cards != 2 {
		t.Fatalf("cards = %d, want 2:\n%s", cards, ansi.Strip(out))
	}
}

func TestTupleStaysInsideItsWidth(t *testing.T) {
	long := strings.Repeat("a", 200)
	for _, ref := range []TupleRef{
		anne,
		{User: "user:abc", Relation: "viewer", Object: "doc:xyz"},
		{User: "user:" + long, Relation: "viewer", Object: "document:" + long},
		{User: "user:abc", Relation: "viewer", Object: "document:" + long},
		{User: "用户:张三", Relation: "viewer", Object: "文档:" + strings.Repeat("路", 40)},
		{User: "team:eng#member", Relation: "viewer", Object: "document:roadmap"},
		{User: "user:*", Relation: strings.Repeat("r", 60), Object: "document:roadmap"},
		{User: "user:\x1b[31mred", Relation: "view\x1b[31mer", Object: "doc:\x1b[31mx"},
	} {
		for w := 20; w <= 120; w++ {
			for name, out := range map[string]string{"Tuple": Tuple(ref, w, nil), "TupleLine": TupleLine(ref, w, nil)} {
				for _, ln := range strings.Split(out, "\n") {
					if got := lipgloss.Width(ln); got > w {
						t.Fatalf("%s(%q, %d): line is %d wide: %q", name, ref.User, w, got, ansi.Strip(ln))
					}
				}
				if strings.Contains(out, "\x1b[31m") {
					t.Fatalf("%s kept an escape sequence from an id", name)
				}
			}
			assertCards(t, Tuple(ref, w, nil))
		}
	}
}

func TestTupleCutsLongIdsToStaySideBySide(t *testing.T) {
	ref := TupleRef{User: "user:anne", Relation: "viewer", Object: "document:" + strings.Repeat("a", 200)}
	out := ansi.Strip(Tuple(ref, 80, nil))
	if n := len(strings.Split(out, "\n")); n != 4 {
		t.Fatalf("rows = %d, want 4:\n%s", n, out)
	}
	if !strings.Contains(out, "…") || !strings.Contains(out, "anne") {
		t.Fatalf("want the long id cut and the short one whole:\n%s", out)
	}
}

func TestTupleStacksWhenNarrow(t *testing.T) {
	if n := len(strings.Split(Tuple(anne, 80, nil), "\n")); n != 4 {
		t.Errorf("rows at w 80 = %d, want 4", n)
	}
	if n := len(strings.Split(Tuple(anne, 24, nil), "\n")); n <= 4 {
		t.Errorf("rows at w 24 = %d, want more than 4", n)
	}
}

func TestTupleArrowHeadWithIconsOff(t *testing.T) {
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
	for _, out := range []string{Tuple(anne, 80, nil), Tuple(anne, 24, nil), TupleLine(anne, 80, nil)} {
		plain := ansi.Strip(out)
		if !strings.Contains(plain, ">") || strings.ContainsAny(plain, "▶▼") {
			t.Errorf("want a > head only:\n%s", plain)
		}
	}
}

func TestTupleLineIsOneRow(t *testing.T) {
	if got, want := ansi.Strip(TupleLine(anne, 80, nil)), "user:anne ─ viewer ─▶ document:roadmap"; got != want {
		t.Errorf("TupleLine = %q, want %q", got, want)
	}
	cut := ansi.Strip(TupleLine(anne, 20, nil))
	if strings.Contains(cut, "\n") || lipgloss.Width(cut) > 20 || !strings.HasSuffix(cut, "…") {
		t.Errorf("TupleLine cut = %q", cut)
	}
}
