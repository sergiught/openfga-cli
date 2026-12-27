package fga

import (
	"image/color"
	"strings"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// weightRecursive marks a relation whose resolution can re-enter itself: its
// cost is unbounded (∞).
const weightRecursive = -1

// Cost thresholds separating the display buckets: 1 is cheap, 2..3 moderate,
// 4+ expensive.
const (
	costModerateFloor  = 2
	costExpensiveFloor = 4
)

// computeWeights gives each "type#relation" the cost view's own number: the
// most tuple lookups in a row behind any type of user, or weightRecursive (∞).
// Taking it from there keeps a card and the cost view from disagreeing.
func computeWeights(m *openfga.AuthorizationModel) map[string]int {
	out := map[string]int{}
	for _, n := range buildWeightedGraph(m).nodes {
		if n.kind != wgRelation {
			continue
		}
		w := 1 // every relation costs at least one lookup
		for _, v := range n.weights {
			w = maxW(w, v)
		}
		out[n.id] = w
	}
	return out
}

type costBucket int

const (
	bucketCheap costBucket = iota
	bucketModerate
	bucketExpensive
	bucketRecursive
)

// bucket classifies a relation's resolution cost for the heatmap.
func (r Relation) bucket() costBucket {
	switch {
	case r.Recursive || r.Weight == weightRecursive:
		return bucketRecursive
	case r.Weight >= costExpensiveFloor:
		return bucketExpensive
	case r.Weight >= costModerateFloor:
		return bucketModerate
	default:
		return bucketCheap
	}
}

func bucketColor(b costBucket) color.Color {
	switch b {
	case bucketExpensive:
		return style.Red
	case bucketModerate:
		return style.Amber
	case bucketRecursive:
		return style.Magenta
	default:
		return style.Green
	}
}

func bucketGlyph(b costBucket) rune {
	switch b {
	case bucketRecursive:
		return '∞'
	case bucketExpensive:
		return '●'
	case bucketModerate:
		return '◉'
	default:
		return '◦'
	}
}

// heatGlyph returns the colored cost marker for a relation.
func (r Relation) heatGlyph() (rune, color.Color) {
	b := r.bucket()
	return bucketGlyph(b), bucketColor(b)
}

// CostMark is the mark a card puts before the relation and its colour, for
// views drawn outside this package.
func (r Relation) CostMark() (rune, color.Color) { return r.heatGlyph() }

// weightLegend labels the heat colors; shared by the tree and diagram headers so
// the two views describe the same buckets.
func weightLegend() string {
	return strings.Join([]string{
		colorRune(bucketGlyph(bucketCheap), style.Green) + " " + style.Faint.Render("cheap"),
		colorRune(bucketGlyph(bucketModerate), style.Amber) + " " + style.Faint.Render("moderate"),
		colorRune(bucketGlyph(bucketExpensive), style.Red) + " " + style.Faint.Render("costly"),
		colorRune('∞', style.Magenta) + " " + style.Faint.Render("grows with your data"),
	}, "  ")
}
