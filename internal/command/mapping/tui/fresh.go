package tui

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// freshItem is an item just added, over which nothing has been typed: what
// mapper has against it is held back until it is edited or left.
type freshItem struct {
	rule      int
	part      string // its field under the rule, such as "tuples[1]."
	say       string // what to type first
	untouched func() bool
}

// startFresh holds back the complaints about items[i], just added under the
// rule at at.
func startFresh[T any](s *Session, at Focus, list, say string, items func() []T, i int) {
	blank := items()[i]
	if at.InIter {
		list = "iterator." + list
	}
	s.fresh = &freshItem{rule: at.Rule, part: fmt.Sprintf("%s[%d].", list, i), say: say, untouched: func() bool {
		now := items()
		return i < len(now) && reflect.DeepEqual(now[i], blank)
	}}
}

// held is the sentence to show instead of d, "" when d is not held back.
func (s *Session) held(field, message string) string {
	f := s.fresh
	if f == nil {
		return ""
	}
	r := s.rule(f.rule)
	if r == nil || !f.untouched() {
		s.fresh = nil
		return ""
	}
	ref := fmt.Sprintf("rules[%d].", f.rule)
	if r.Name != "" {
		ref = fmt.Sprintf("rules[%q].", r.Name)
	}
	// An empty variable also fails to evaluate, under no rule's name.
	emptyExpr := strings.HasPrefix(f.part, "variables[") && field == "variables." && strings.Contains(message, `expression ""`)
	if strings.HasPrefix(field, ref+f.part) || emptyExpr {
		return f.say
	}
	return ""
}

func varsOf(s *Session, i int) func() []mapping.Variable {
	return func() []mapping.Variable {
		if r := s.rule(i); r != nil {
			return r.Variables
		}
		return nil
	}
}
