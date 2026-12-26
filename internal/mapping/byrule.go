package mapping

import (
	"context"
	"slices"

	"github.com/openfga/mapper"
	"github.com/openfga/mapper/language"
)

// RuleOutput is the part of a preview that one rule produced.
type RuleOutput struct {
	Rule   int // index into the document's rules
	Tuples []language.Tuple
	// Also holds, for each of Tuples, the later rules that produce it too.
	// mapper keeps a tuple once, under the first.
	Also    [][]int
	Filters []mapper.TupleFilterOperation
}

// ByRule splits what p holds, which d made of event, by the rule that produced
// it, in the rules' order. A rule with nothing of its own is left out. rest is
// any tuple of p that no rule produced on its own, so that none is lost.
func ByRule(ctx context.Context, d *Document, event map[string]any, p Preview) (groups []RuleOutput, rest []language.Tuple) {
	var matched []int
	for i, r := range p.Rules {
		if r.Status == "matched" && i < len(d.Rules) {
			matched = append(matched, i)
		}
	}
	// The one rule that matched made all of it.
	if len(matched) == 1 {
		return []RuleOutput{{
			Rule: matched[0], Tuples: p.Tuples, Also: make([][]int, len(p.Tuples)), Filters: p.Filters,
		}}, nil
	}
	kept := map[string]bool{}
	for _, t := range p.Tuples {
		kept[t.Key()] = true
	}
	type place struct{ group, tuple int }
	claimed := map[string]place{}
	filters := p.Filters
	for _, i := range matched {
		// mapper does not say which rule a tuple came from, so each rule that
		// matched is run by itself.
		one := *d
		one.Rules, one.Tests = d.Rules[i:i+1], nil
		alone := Evaluate(ctx, &one, event)
		g := RuleOutput{Rule: i}
		for _, t := range alone.Tuples {
			key := t.Key()
			if at, ok := claimed[key]; ok {
				if !slices.Contains(groups[at.group].Also[at.tuple], i) {
					groups[at.group].Also[at.tuple] = append(groups[at.group].Also[at.tuple], i)
				}
				continue
			}
			if !kept[key] {
				continue
			}
			claimed[key] = place{len(groups), len(g.Tuples)}
			g.Tuples = append(g.Tuples, t)
			g.Also = append(g.Also, nil)
		}
		// Filter operations are not merged across rules and come in their order.
		n := min(len(alone.Filters), len(filters))
		g.Filters, filters = filters[:n], filters[n:]
		if len(g.Tuples)+len(g.Filters) > 0 {
			groups = append(groups, g)
		}
	}
	for _, t := range p.Tuples {
		if _, ok := claimed[t.Key()]; !ok {
			rest = append(rest, t)
		}
	}
	return groups, rest
}
