package viz

import (
	"slices"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func done(s string) Part { return Part{Text: s} }

func open(s string) Part { return Part{Text: s, Open: true} }

// questionRows is Question's plain rows, which are always four.
func questionRows(t *testing.T, user, relation, object Part, v Verdict, w int) []string {
	t.Helper()
	rows := strings.Split(ansi.Strip(Question(user, relation, object, v, w)), "\n")
	if len(rows) != 4 {
		t.Fatalf("%d rows at %d columns:\n%s", len(rows), w, strings.Join(rows, "\n"))
	}
	return rows
}

func TestQuestionNamesItsPartsCentred(t *testing.T) {
	rows := questionRows(t, done("user:anne"), done("reader"), done("repo:x"), Unanswered, 70)
	// middle is twice the column of the middle of text, to stay whole.
	middle := func(row, text string) int {
		t.Helper()
		at := strings.Index(row, text)
		if at < 0 {
			t.Fatalf("no %q in:\n%s", text, strings.Join(rows, "\n"))
		}
		return 2*lipgloss.Width(row[:at]) + lipgloss.Width(text)
	}
	for name, part := range map[string]string{"User": "user:anne", "Relation": "reader", "Object": "repo:x"} {
		if d := middle(rows[0], name) - middle(rows[2], part); d < -2 || d > 2 {
			t.Errorf("%s is %d half cells off %q:\n%s", name, d, part, strings.Join(rows, "\n"))
		}
	}
	if !strings.Contains(rows[2], "│ ─── reader ──▶ │") {
		t.Errorf("arrow:\n%s", strings.Join(rows, "\n"))
	}
}

func TestQuestionVerdictsDifferWithoutColour(t *testing.T) {
	for v, want := range map[Verdict]string{
		Unanswered: "│ ─── reader ──▶ │",
		Yes:        "│ ━━━ reader ━━▶ │",
		No:         "│ ╌╌╌ reader ╌╌✗ │",
	} {
		rows := questionRows(t, done("user:anne"), done("reader"), done("repo:x"), v, 70)
		if !strings.Contains(rows[2], want) {
			t.Errorf("verdict %d: no %q in %q", v, want, rows[2])
		}
	}
}

func TestQuestionDrawsAnOpenPartFaintAndDashed(t *testing.T) {
	for _, v := range []Verdict{Unanswered, Yes, No} {
		out := Question(done("user:anne"), done("reader"), open("on what"), v, 70)
		rows := strings.Split(ansi.Strip(out), "\n")
		// The finished user's card is solid, the open object's dashed.
		for i, want := range [][2]string{{"╭───", "╭╌╌╌"}, {"│ ", "╎   on what   ╎"}, {"╰───", "╰╌╌╌"}} {
			if row := rows[i+1]; !strings.HasPrefix(row, want[0]) || !strings.Contains(row, want[1]) {
				t.Errorf("row %d: want %q and %q in %q", i+1, want[0], want[1], row)
			}
		}
		if !strings.Contains(rows[2], "╌╌╌ reader ╌╌▶") {
			t.Errorf("verdict %d with a part open: arrow is not dashed and unanswered: %q", v, rows[2])
		}
		for _, want := range []string{
			Bold(style.TupleUser, "user:anne"), Bold(style.TupleRelation, "reader"),
			Fg(style.Faintc, "on what"), Fg(style.Faintc, "╎"), Fg(style.TupleUser, "│"),
			Fg(style.Faintc, "╌╌▶"),
		} {
			if !strings.Contains(out, want) {
				t.Errorf("no %q in\n%q", want, out)
			}
		}
		if strings.Contains(out, Bold(style.TupleObject, "on what")) {
			t.Error("an open part is bold")
		}
	}
	for i, parts := range [][3]Part{
		{open("who"), done("reader"), done("repo:x")},
		{done("user:anne"), open("can what"), done("repo:x")},
	} {
		if row := questionRows(t, parts[0], parts[1], parts[2], Yes, 70)[2]; !strings.Contains(row, "╌╌▶") {
			t.Errorf("case %d: arrow is not dashed: %q", i, row)
		}
	}
}

func TestQuestionColours(t *testing.T) {
	user, relation, object := done("user:anne"), done("reader"), done("repo:x")
	for _, want := range []string{
		Bold(style.TupleUser, "user:anne"), Bold(style.TupleRelation, "reader"), Bold(style.TupleObject, "repo:x"),
		Fg(style.TupleUser, "│"), Fg(style.TupleObject, "│"), Fg(style.Faintc, "──▶"),
	} {
		if out := Question(user, relation, object, Unanswered, 70); !strings.Contains(out, want) {
			t.Errorf("no %q in\n%q", want, out)
		}
	}
	if out := Question(user, relation, object, Yes, 70); !strings.Contains(out, Fg(style.Green, "━━▶")) {
		t.Errorf("yes is not green:\n%q", out)
	}
	if out := Question(user, relation, object, No, 70); !strings.Contains(out, Fg(style.Red, "╌╌✗")) {
		t.Errorf("no is not red:\n%q", out)
	}
}

func TestQuestionCentresATextInItsCard(t *testing.T) {
	for n := 1; n <= 30; n++ {
		text := strings.Repeat("a", n)
		row := questionRows(t, done(text), done("reader"), done(text), Unanswered, 200)[2]
		cards := 0
		for i, cell := range strings.Split(row, "│") {
			if !strings.Contains(cell, text) || strings.Contains(cell, "reader") {
				continue
			}
			cards++
			left := len(cell) - len(strings.TrimLeft(cell, " "))
			right := len(cell) - len(strings.TrimRight(cell, " "))
			if left != right || len(cell)-2 < 10 {
				t.Errorf("width %d, part %d: %d blanks left, %d right in %q", n, i, left, right, cell)
			}
		}
		if cards != 2 {
			t.Fatalf("width %d: %d cards in %q", n, cards, row)
		}
	}
}

func TestQuestionDropsPaddingBeforeCuttingText(t *testing.T) {
	for w := 39; w <= 50; w++ {
		rows := questionRows(t, done("user:anne"), done("reader"), done("repo:x"), Unanswered, w)
		if out := strings.Join(rows, "\n"); strings.Contains(out, "…") || lipgloss.Width(rows[1]) > w {
			t.Errorf("at %d columns:\n%s", w, out)
		}
	}
}

func TestQuestionStaysInsideItsWidth(t *testing.T) {
	long := strings.Repeat("a", 200)
	const wide = "repo:日本語日本語日本語"
	for _, q := range [][3]string{
		{"user:anne", "reader", "document:" + long},
		{"user:" + long, "reader", "repo:x"},
		{"user:anne", long, "repo:x"},
		{"user:anne", "reader", wide},
		{wide, long, "document:" + long},
	} {
		for w := 20; w <= 120; w++ {
			rows := questionRows(t, done(q[0]), done(q[1]), done(q[2]), Unanswered, w)
			out := strings.Join(rows, "\n")
			for _, row := range rows {
				if got := lipgloss.Width(row); got > w {
					t.Fatalf("%d wide at %d columns:\n%s", got, w, out)
				}
			}
			// The columns of a row's borders, short of where a row is cut.
			borders := func(row string) []int {
				var at []int
				for x, r := range cells(row) {
					if x < w-1 && strings.ContainsRune("╭╮│╰╯", r) {
						at = append(at, x)
					}
				}
				return at
			}
			if !slices.Equal(borders(rows[1]), borders(rows[2])) || !slices.Equal(borders(rows[1]), borders(rows[3])) {
				t.Fatalf("borders not aligned at %d columns:\n%s", w, out)
			}
			if w < 27 {
				continue
			}
			if len(borders(rows[1])) < 3 {
				t.Fatalf("cards missing at %d columns:\n%s", w, out)
			}
			for _, part := range q {
				if !strings.Contains(rows[2], part) && !strings.Contains(rows[2], "…") {
					t.Fatalf("%q is cut without … at %d columns:\n%s", part, w, out)
				}
			}
		}
	}
}

// The longer id gives all it can before the shorter one is cut.
func TestQuestionCutsTheLongerIDFirst(t *testing.T) {
	long := "document:" + strings.Repeat("a", 200)
	for w := 36; w <= 120; w++ {
		for _, q := range [][2]string{{"user:anne", long}, {long, "user:anne"}} {
			row := questionRows(t, done(q[0]), done("reader"), done(q[1]), Unanswered, w)[2]
			if !strings.Contains(row, "user:anne") || !strings.Contains(row, "reader") || strings.Count(row, "…") != 1 {
				t.Fatalf("at %d columns: %q", w, row)
			}
		}
	}
}

func TestQuestionDropsEscapeSequences(t *testing.T) {
	part := done("a\x1b[31mb\x1b]0;title\x07\nc")
	out := Question(part, part, part, Unanswered, 70)
	if strings.Contains(out, "\x1b[31m") || strings.Contains(out, "title") || strings.Count(out, "\n") != 3 {
		t.Errorf("a part kept what drives the terminal:\n%q", out)
	}
}

func TestQuestionWithIconsOff(t *testing.T) {
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
	for v, want := range map[Verdict]string{Unanswered: "──>", Yes: "━━>", No: "╌╌" + icons.I().Cross + " │"} {
		for _, w := range []int{70, 20} {
			out := strings.Join(questionRows(t, done("user:anne"), done("reader"), done("repo:"+strings.Repeat("x", 90)), v, w), "\n")
			if w == 70 && !strings.Contains(out, want) {
				t.Errorf("verdict %d: no %q in\n%s", v, want, out)
			}
			for _, r := range out {
				if r > 127 && (r < 0x2500 || r > 0x257f) && r != '…' {
					t.Errorf("verdict %d at %d columns: %q with icons off", v, w, r)
				}
			}
		}
	}
}
