package viz

import (
	"slices"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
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
			for name, out := range map[string]string{"Tuple": Tuple(ref, w), "TupleLine": TupleLine(ref, w)} {
				for _, ln := range strings.Split(out, "\n") {
					if got := lipgloss.Width(ln); got > w {
						t.Fatalf("%s(%q, %d): line is %d wide: %q", name, ref.User, w, got, ansi.Strip(ln))
					}
				}
				if strings.Contains(out, "\x1b[31m") {
					t.Fatalf("%s kept an escape sequence from an id", name)
				}
			}
			assertCards(t, Tuple(ref, w))
		}
	}
}

// Each part is named right above where it starts.
func TestTupleNamesItsParts(t *testing.T) {
	for _, ref := range []TupleRef{
		anne,
		{User: "u:a", Relation: "r", Object: "d:1"},
		{User: "user:anne", Relation: "can_administer_billing", Object: "repo:openfga/openfga"},
		{User: "team:eng#member", Relation: "viewer", Object: "document:roadmap"},
	} {
		for _, w := range []int{80, 24} {
			lines := strings.Split(ansi.Strip(Tuple(ref, w)), "\n")
			column := func(text string) (row, col int) {
				t.Helper()
				for i, ln := range lines {
					if at := strings.Index(ln+" ", text); at >= 0 {
						return i, lipgloss.Width(ln[:at])
					}
				}
				t.Fatalf("no %q at %d columns:\n%s", text, w, strings.Join(lines, "\n"))
				return 0, 0
			}
			for name, part := range map[string]string{"User": ref.User, "Relation": ref.Relation, "Object": ref.Object} {
				if w == 24 && lipgloss.Width(part) > 20 {
					continue // cut
				}
				nameRow, nameCol := column(name)
				if row, col := column(" " + part + " "); col+1 != nameCol || row <= nameRow || row > nameRow+2 {
					t.Errorf("%s is at %d,%d and %q at %d,%d:\n%s", name, nameRow, nameCol, part, row, col+1, strings.Join(lines, "\n"))
				}
			}
		}
	}
}

func TestTuplePartsKeepTheirColours(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, light := range []bool{false, true} {
		for _, name := range theme.Names() {
			th, ok := theme.GetVariant(name, light)
			if !ok || name == "mono" {
				continue
			}
			style.Apply(th)
			if style.TupleUser == style.TupleObject || style.TupleUser == style.TupleRelation || style.TupleObject == style.TupleRelation {
				t.Errorf("%s, light %v: two parts share a colour", name, light)
			}
			for _, out := range []string{Tuple(anne, 80), Tuple(anne, 24)} {
				for _, want := range []string{
					Bold(style.TupleUser, anne.User), Bold(style.TupleRelation, anne.Relation), Bold(style.TupleObject, anne.Object),
				} {
					if !strings.Contains(out, want) {
						t.Errorf("%s, light %v: no %q in\n%q", name, light, want, out)
					}
				}
			}
			line := TupleLine(anne, 80)
			for _, want := range []string{
				Fg(style.TupleUser, anne.User), Fg(style.TupleRelation, anne.Relation), Fg(style.TupleObject, anne.Object),
			} {
				if !strings.Contains(line, want) {
					t.Errorf("%s, light %v: no %q in %q", name, light, want, line)
				}
			}
		}
	}
}

func TestTupleSaysWhatAUsersetMeans(t *testing.T) {
	out := ansi.Strip(Tuple(TupleRef{User: "team:eng#member", Relation: "viewer", Object: "document:roadmap"}, 80))
	if !strings.Contains(out, "team:eng#member") || !strings.Contains(out, "every member") {
		t.Errorf("userset:\n%s", out)
	}
}

// Side by side while both ids are whole; stacked, where a card has the full
// width, rather than cut.
func TestTupleStacksRatherThanCut(t *testing.T) {
	stacked := 0
	for w := 20; w <= 80; w++ {
		out := ansi.Strip(Tuple(anne, w))
		if strings.Contains(out, "…") {
			t.Fatalf("cut at %d columns:\n%s", w, out)
		}
		switch n := len(strings.Split(out, "\n")); n {
		case 4:
		case 10:
			stacked++
		default:
			t.Fatalf("%d rows at %d columns:\n%s", n, w, out)
		}
	}
	if stacked == 0 || stacked == 61 {
		t.Errorf("stacked at %d of 61 widths, want some", stacked)
	}
	long := ansi.Strip(Tuple(TupleRef{User: "user:anne", Relation: "viewer", Object: "document:" + strings.Repeat("a", 200)}, 80))
	if !strings.Contains(long, "…") || !strings.Contains(long, "user:anne") {
		t.Errorf("an id wider than the pane is cut, the other stays whole:\n%s", long)
	}
}

func TestTupleArrowHeadWithIconsOff(t *testing.T) {
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
	for _, out := range []string{Tuple(anne, 80), Tuple(anne, 24), TupleLine(anne, 80)} {
		plain := ansi.Strip(out)
		if !strings.Contains(plain, ">") || strings.ContainsAny(plain, "▶▼") {
			t.Errorf("want a > head only:\n%s", plain)
		}
	}
}

func TestTupleLineIsOneRow(t *testing.T) {
	if got, want := ansi.Strip(TupleLine(anne, 80)), "user:anne ─ viewer ─▶ document:roadmap"; got != want {
		t.Errorf("TupleLine = %q, want %q", got, want)
	}
	cut := ansi.Strip(TupleLine(anne, 20))
	if strings.Contains(cut, "\n") || lipgloss.Width(cut) > 20 || !strings.HasSuffix(cut, "…") {
		t.Errorf("TupleLine cut = %q", cut)
	}
}
