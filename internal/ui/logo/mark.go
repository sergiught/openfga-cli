package logo

import (
	"math"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// The OpenFGA mark: a ring of 18 dots on a half-step grid, some joined into
// dumbbells. Each half-step is two and a half terminal columns, rounded, so
// dots in alternate rows sit half a column off centre; each grid row is two
// terminal rows. Each dot is a round Nerd Font glyph two cells wide. It is 22
// cells wide and 9 rows tall (O stands for the two-cell dot):
//
//	     O━━━O   O
//
//	   O   O━━━O   O
//
//	O   O        O   O
//
//	   O━━━O━━━O   O
//
//	     O   O━━━O
const (
	MarkWidth  = 8*markHalfCols/2 + dotWidth
	MarkHeight = 4*markRowStep + 1
)

const (
	markHalfCols = 5 // half-columns per grid half-step: 2.5 columns
	markRowStep  = 2 // rows per grid row
	dotWidth     = 2
	// markDotGlyph is the powerline left and right half circles, which
	// together draw one round dot.
	markDotGlyph = "\ue0b6\ue0b4"
)

// dotGlyph is the dot's glyph: the powerline caps, or plain "()" (the same two
// cells) when glyphs are off.
func dotGlyph() string {
	if icons.Current() == icons.ModeOff {
		return "()"
	}
	return markDotGlyph
}

// markCol is the first column of the dot in grid column c.
func markCol(c int) int { return (c*markHalfCols + 1) / 2 }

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
		cells[r] = strings.Split(strings.Repeat(" ", MarkWidth), "")
	}
	mono := style.Active.Name == "mono"
	paint := func(col, row int, glyph string, t float64, linked bool) {
		if mono {
			cells[row][col] = glyph
			return
		}
		c := style.Muted
		if style.IsLight() {
			// The light muted tone is dark enough for text, which makes
			// these filled dots heavy; soften them toward the background.
			c = style.Blend(style.Muted, style.BgBase, 0.45)
		}
		if linked {
			c = style.Blend(style.Primary, style.Secondary, t)
		}
		cells[row][col] = lipgloss.NewStyle().Foreground(c).Render(glyph)
	}

	d := progress / dotsPhase
	for _, dot := range markDots {
		t := gradT(float64(dot.col), float64(dot.row))
		if d >= t*0.75 && progress > 0 {
			// The whole two-cell glyph goes in the first cell; the second
			// cell is emptied so the row stays MarkWidth wide.
			x, y := markCol(dot.col), dot.row*markRowStep
			paint(x, y, dotGlyph(), t, dot.linked)
			cells[y][x+1] = ""
		}
	}
	span := (1 - dotsPhase) / float64(len(markLinks))
	for i, l := range markLinks {
		f := math.Min(math.Max((progress-dotsPhase-span*float64(i))/span, 0), 1)
		first := markCol(l.from) + dotWidth
		n := markCol(l.to) - first
		t := gradT(float64(l.from+l.to)/2, float64(l.row))
		for k := 0; k < n; k++ {
			if f*float64(n) >= float64(k)+0.5 {
				paint(first+k, l.row*markRowStep, "━", t, true)
			}
		}
	}

	rows := make([]string, MarkHeight)
	for r := range rows {
		rows[r] = strings.Join(cells[r], "")
	}
	return rows
}
