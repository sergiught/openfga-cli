package logo

import (
	"math"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
)

// The OpenFGA mark: a ring of 18 dots on a half-step grid, some joined into
// dumbbells. One terminal column is one half-step, so it is 9 cells wide and
// 5 rows tall:
//
//	  ●━● ●
//	 ● ●━● ●
//	● ●   ● ●
//	 ●━●━● ●
//	  ● ●━●
const (
	MarkWidth  = 9
	MarkHeight = 5
)

type markDot struct {
	col, row int
	linked   bool
}

type markLink struct{ row, from, to int }

var (
	markDots = []markDot{
		{2, 0, true}, {4, 0, true}, {6, 0, false},
		{1, 1, false}, {3, 1, true}, {5, 1, true}, {7, 1, false},
		{0, 2, false}, {2, 2, true}, {6, 2, false}, {8, 2, true},
		{1, 3, true}, {3, 3, true}, {5, 3, true}, {7, 3, false},
		{2, 4, false}, {4, 4, true}, {6, 4, true},
	}
	// markLinks connect in this order during the entrance.
	markLinks = []markLink{{0, 2, 4}, {1, 3, 5}, {3, 1, 3}, {3, 3, 5}, {4, 4, 6}}
)

// dotsPhase is the share of the entrance spent raising the dots; the links
// connect during the rest.
const dotsPhase = 0.35

// gradT is a cell's position along the cyan-to-mint diagonal.
func gradT(col, row float64) float64 {
	return math.Min(math.Max(col/8*0.6+row/4*0.4, 0), 1)
}

// Mark returns the logo mark as MarkHeight rows, each exactly MarkWidth cells
// wide. progress >= 1 is the finished, static mark; below that it is the
// entrance: the dots appear first, staggered by grid position, then the links
// connect one by one, each drawing from its left dot to its right. Progress 0
// is blank. Under the mono theme the glyphs are plain.
func Mark(progress float64) []string {
	cells := make([][]string, MarkHeight)
	for r := range cells {
		cells[r] = []string{" ", " ", " ", " ", " ", " ", " ", " ", " "}
	}
	mono := style.Active.Name == "mono"
	paint := func(col, row int, glyph string, t float64, linked bool) {
		if mono {
			cells[row][col] = glyph
			return
		}
		c := style.Fg
		if linked {
			c = style.Blend(style.Primary, style.Secondary, t)
		}
		cells[row][col] = lipgloss.NewStyle().Foreground(c).Render(glyph)
	}

	d := progress / dotsPhase
	for _, dot := range markDots {
		if d >= gradT(float64(dot.col), float64(dot.row))*0.75 && progress > 0 {
			paint(dot.col, dot.row, "●", gradT(float64(dot.col), float64(dot.row)), dot.linked)
		}
	}
	span := (1 - dotsPhase) / float64(len(markLinks))
	for i, l := range markLinks {
		f := math.Min(math.Max((progress-dotsPhase-span*float64(i))/span, 0), 1)
		n := l.to - l.from - 1
		t := gradT(float64(l.from+l.to)/2, float64(l.row))
		for k := 0; k < n; k++ {
			if f*float64(n) >= float64(k)+0.5 {
				paint(l.from+1+k, l.row, "━", t, true)
			}
		}
	}

	rows := make([]string, MarkHeight)
	for r := range rows {
		rows[r] = strings.Join(cells[r], "")
	}
	return rows
}
