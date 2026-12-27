package playground

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// How well one typed word finds a row, best first. A piece of the text beats
// letters scattered through the name.
const (
	matchPrefix    = 600 // the name starts with it
	matchWordStart = 500 // a word of the name does
	matchInName    = 400
	matchInWords   = 300
	matchScattered = 100 // its letters in order; adjusted by less than 100

	matchWholeName = 10000 // the name starts with everything typed
)

// wordScore is how well word finds a row named title with other words more,
// 0 for not at all. All are lower case. Letters in order count only with
// scattered, which data such as tuples goes without.
func wordScore(word, title, more string, scattered bool) int {
	switch at := strings.Index(title, word); {
	case at == 0:
		return matchPrefix
	case at > 0 && (strings.Contains(title, " "+word) || scattered && strings.Contains(title, "#"+word)):
		return matchWordStart
	case at > 0:
		return matchInName
	case strings.Contains(more, word):
		return matchInWords
	case scattered:
		return inOrder([]rune(word), []rune(title))
	}
	return 0
}

// inOrder scores word's letters found in order in title, the first one starting
// a word so that a few letters do not find everything. 0 is not found.
func inOrder(word, title []rune) int {
	wordStart := func(i int) bool {
		return i == 0 || !unicode.IsLetter(title[i-1]) && !unicode.IsDigit(title[i-1])
	}
	best := 0
	for from := range title {
		if len(word) == 0 || title[from] != word[0] || !wordStart(from) {
			continue
		}
		score, last, n := matchScattered, from, 1
		for i := from + 1; i < len(title) && n < len(word); i++ {
			if title[i] != word[n] {
				continue
			}
			switch {
			case i == last+1:
				score += 8
			case wordStart(i):
				score += 10 - min(i-last, 8)
			default:
				score -= min(i-last, 20)
			}
			last, n = i, n+1
		}
		if n == len(word) {
			best = max(best, max(min(score, matchScattered+99), 1))
		}
	}
	return best
}

// matchRows keeps the rows every typed word finds. Groups stay in one piece:
// the one with the best row leads, and the best row leads its group.
func matchRows(cmds []paletteCmd, words []string) []paletteCmd {
	type scored struct {
		cmd   paletteCmd
		score int
	}
	var found []scored
	best := map[string]int{}
	typed := strings.Join(words, " ")
rows:
	for _, c := range cmds {
		// The mark of the current row is not part of its name.
		title, more := strings.ToLower(strings.TrimSuffix(c.title, currentMark())), strings.ToLower(c.words)
		score := 0
		if strings.HasPrefix(title, typed) {
			score = matchWholeName
		}
		for _, w := range words {
			s := wordScore(w, title, more, c.group != tupleGroup)
			if s == 0 {
				continue rows
			}
			score += s
		}
		found = append(found, scored{c, score})
		best[c.group] = max(best[c.group], score)
	}
	// Equal rows keep the order they came in: the most used first.
	order := map[string]int{}
	for i, f := range found {
		if _, ok := order[f.cmd.group]; !ok {
			order[f.cmd.group] = i
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int {
		ga, gb := a.cmd.group, b.cmd.group
		return cmp.Or(
			cmp.Compare(best[gb], best[ga]),
			cmp.Compare(order[ga], order[gb]),
			cmp.Compare(b.score, a.score),
		)
	})
	out := make([]paletteCmd, len(found))
	for i, f := range found {
		out[i] = f.cmd
	}
	return out
}
