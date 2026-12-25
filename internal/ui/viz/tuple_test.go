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

// An end's name stands over the middle of its card, or under it at the foot of
// the stacked drawing, and an id in the middle of the card: as near as whole cells allow, which is half a cell off.
func TestTupleNamesItsPartsCentred(t *testing.T) {
	for _, ref := range []TupleRef{
		anne,
		{User: "user:beth", Relation: "writer", Object: "repo:openfga/openfga"},
		{User: "u:a", Relation: "r", Object: "d:1"},
		{User: "user:anne", Relation: "can_administer_billing", Object: "repo:openfga/openfga"},
		{User: "u:a", Relation: "can_administer", Object: "d:1"},
		{User: "team:eng#member", Relation: "viewer", Object: "document:roadmap"},
	} {
		for _, w := range []int{80, 79, 30, 29} {
			lines := strings.Split(ansi.Strip(Tuple(ref, w)), "\n")
			// middle is twice the column of the middle of text, to stay whole.
			middle := func(text string) (row, mid int) {
				t.Helper()
				for i, ln := range lines {
					if at := strings.Index(" "+ln+" ", " "+text+" "); at >= 0 {
						return i, 2*lipgloss.Width((" " + ln)[:at]) + lipgloss.Width(text)
					}
				}
				t.Fatalf("no %q at %d columns:\n%s", text, w, strings.Join(lines, "\n"))
				return 0, 0
			}
			near := func(what string, a, b int) {
				t.Helper()
				if a-b > 1 || b-a > 1 {
					t.Errorf("%s: middles at %d and %d half cells:\n%s", what, a, b, strings.Join(lines, "\n"))
				}
			}
			for name, part := range map[string]string{"User": ref.User, "Object": ref.Object} {
				nameRow, nameMid := middle(name)
				row, mid := middle(part)
				edge := row - 1 // the card's top
				stacked := strings.Contains(strings.Join(lines, "\n"), "▼")
				if want := row - 2; !stacked || name == "User" {
					if nameRow != want {
						t.Errorf("%s is on row %d, %q on row %d", name, nameRow, part, row)
					}
				} else if nameRow != row+2 {
					t.Errorf("%s is on row %d, %q on row %d", name, nameRow, part, row)
				}
				near(name+" and "+part, nameMid, mid)
				// The card is the one whose top edge spans the name's middle.
				top, found := []rune(lines[edge]), false
				for l := 0; l < len(top); l++ {
					if top[l] != '╭' {
						continue
					}
					r := l
					for top[r] != '╮' {
						r++
					}
					if 2*l <= nameMid && nameMid <= 2*(r+1) {
						near(name+" and its card", nameMid, l+r+1)
						found = true
					}
				}
				if !found {
					t.Errorf("no card at %s:\n%s", name, strings.Join(lines, "\n"))
				}
				if stacked {
					_, arrow := middle("▼")
					near("arrow and "+name, arrow, nameMid)
					relation, relMid := middle(ref.Relation)
					near("relation and "+name, relMid, nameMid)
					if name == "Object" && relation != edge-2 {
						t.Errorf("relation on row %d, the card under its arrow on row %d", relation, edge)
					}
				}
			}
		}
	}
}

// A relation too long for the pane is cut.
func TestTupleCutsALongRelation(t *testing.T) {
	out := ansi.Strip(Tuple(TupleRef{User: "u:a", Relation: strings.Repeat("r", 60), Object: "d:1"}, 24))
	if !strings.Contains(out, "\n"+strings.Repeat("r", 23)+"…\n") {
		t.Errorf("long relation:\n%s", out)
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
		case 11:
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
	for out, want := range map[string]string{
		Tuple(anne, 80):     ">",
		Tuple(anne, 24):     "\n           v            \n", // alone on its row, pointing down
		TupleLine(anne, 80): ">",
	} {
		plain := ansi.Strip(out)
		if !strings.Contains(plain, want) || strings.ContainsAny(plain, "▶▼") {
			t.Errorf("want the plain head %q:\n%s", want, plain)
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

// The drawing has one shape below sideFrom columns, whatever the ids, with
// cards as wide as there is room for up to stackCard.
func TestTupleKeepsItsShapeInAPanel(t *testing.T) {
	for w, card := range map[int]int{sideFrom - 1: stackCard, 50: stackCard, 40: 40, 24: 24} {
		for _, ref := range []TupleRef{anne, {User: "u:a", Relation: "r", Object: "d:1"}} {
			lines := strings.Split(ansi.Strip(Tuple(ref, w)), "\n")
			if len(lines) != 11 || lines[1] != "╭"+strings.Repeat("─", card-2)+"╮" {
				t.Errorf("%d columns, %s: want two cards %d wide:\n%s", w, ref.User, card, strings.Join(lines, "\n"))
			}
		}
	}
	if lines := strings.Split(Tuple(anne, sideFrom), "\n"); len(lines) != 4 {
		t.Errorf("%d columns: %d rows, want the ends side by side", sideFrom, len(lines))
	}
}

// A tuple still being typed asks for what is missing.
func TestTupleAskAsksForWhatIsMissing(t *testing.T) {
	for want, ref := range map[string]TupleRef{
		"who ─ can what ─▶ on what":              {},
		"user:anne ─ can what ─▶ on what":        {User: "user:anne", Relation: "  "},
		"who ─ viewer ─▶ document:roadmap":       {Relation: "viewer", Object: "document:roadmap"},
		"user:anne ─ viewer ─▶ document:roadmap": anne,
	} {
		out := TupleAsk(ref, 80)
		if got := ansi.Strip(out); got != want {
			t.Errorf("TupleAsk(%v) = %q, want %q", ref, got, want)
		}
		if asks := strings.Contains(out, Fg(style.Muted, "who")); asks != (strings.TrimSpace(ref.User) == "") {
			t.Errorf("TupleAsk(%v): asks for the user: %v", ref, asks)
		}
	}
	if got := ansi.Strip(TupleAsk(TupleRef{}, 10)); lipgloss.Width(got) != 10 || !strings.HasSuffix(got, "…") {
		t.Errorf("cut to 10 cells: %q", got)
	}
}
