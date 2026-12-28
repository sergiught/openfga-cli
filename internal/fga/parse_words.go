package fga

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	transformer "github.com/openfga/language/pkg/go/transformer"

	"github.com/sergiught/openfga-cli/internal/dsl"
)

// ModelDiagnostics is what is wrong with the text of a model: the parser's
// errors, in plain words where they are recognised for certain, or else the
// types and relations the text names and does not declare.
func ModelDiagnostics(model string) []dsl.Diagnostic {
	lines := codeLines(model)
	code := strings.Join(lines, "\n")
	if diags := dsl.Diagnostics(code); len(diags) > 0 {
		// What follows a recognised error is the parser losing its way on it.
		if d, ok := plainWords(model, lines, diags[0]); ok {
			return []dsl.Diagnostic{d}
		}
		return diags
	}
	// Names need a reliable token stream, so only a text that parses has them.
	if diags := dsl.UndefinedTypeDiagnostics(code); len(diags) > 0 {
		if isModule(lines) {
			// The type may well be in another file, which only fga.mod names.
			for i, d := range diags {
				if name, ok := strings.CutPrefix(d.Msg, "undefined type "); ok {
					diags[i].Msg = "Type " + name + " is not declared here. The editor reads this module file alone."
				}
			}
		}
		return diags
	}
	return relationDiagnostics(lines)
}

// codeLines is the model without its comments, cut as the parser cuts them, so
// that lines and columns stay where they were.
func codeLines(model string) []string {
	lines := strings.Split(strings.ReplaceAll(model, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, " "), "#") {
			lines[i] = ""
			continue
		}
		line, _, _ = strings.Cut(line, " #")
		lines[i] = strings.TrimRight(line, " ")
	}
	return lines
}

// plainWords rewords a parser error; false for one it does not know. lines are
// the code of model.
func plainWords(model string, lines []string, d dsl.Diagnostic) (dsl.Diagnostic, bool) {
	ends := func(want ...string) bool {
		return slices.ContainsFunc(want, func(w string) bool { return strings.HasSuffix(d.Msg, "expecting "+w) })
	}
	switch {
	case ends("{WHITESPACE, '#', 'module', 'model', NEWLINE}", "{'#', 'module', 'model'}", "'schema'"):
		d.Msg = `A model starts with "model", then "schema 1.1".`
		return d, true
	case ends("{',', WHITESPACE, ']'}", "{',', ']'}"):
		// The parser expects "]" after any item it cannot follow, closed or not.
		if line, col, ok := openBracket(lines, d.Line, d.Col); ok && !closed(lines, line, col) {
			// A "]" the user can see may sit in what " #" made a comment.
			if at, ok := usersetCutShort(model, line, col, d.Line); ok {
				return at, true
			}
			return dsl.Diagnostic{Line: line, Col: col, Msg: `"[" is not closed.`}, true
		}
		if name, ok := beforeAMissingComma(lines, d.Line, d.Col); ok {
			d.Msg = fmt.Sprintf("A comma is missing after %q.", name)
			return d, true
		}
	case wantsAType.MatchString(d.Msg):
		// The next line, or the end, stands where a list half typed wants a type.
		if line, col, ok := openBracket(lines, d.Line, d.Col); ok && !closed(lines, line, col) {
			return dsl.Diagnostic{Line: line, Col: col, Msg: `"[" is not closed.`}, true
		}
	case ends("WHITESPACE") && d.Line < len(lines):
		f := strings.Fields(lines[d.Line])
		if len(f) < 3 || f[0] != "define" {
			break
		}
		last := f[len(f)-1]
		if last == "not" && f[len(f)-2] == "but" {
			last = "but not"
		}
		if last == "or" || last == "and" || last == "from" || last == "but not" {
			d.Msg = fmt.Sprintf("A relation is missing after %q.", last)
			return d, true
		}
	}
	return d, false
}

// openBracket is the "[" still open at line and col, if any.
func openBracket(lines []string, line, col int) (int, int, bool) {
	var open [][2]int
	for i := 0; i <= line && i < len(lines); i++ {
		for j, r := range []rune(lines[i]) {
			if i == line && j >= col {
				break
			}
			switch {
			case r == '[':
				open = append(open, [2]int{i, j})
			case r == ']' && len(open) > 0:
				open = open[:len(open)-1]
			}
		}
	}
	if len(open) == 0 {
		return 0, 0, false
	}
	last := open[len(open)-1]
	return last[0], last[1], true
}

// usersetCutShort is the "team #member" in the "[" at line and col that made a
// comment of the rest of its line. It reads to last, where the parser stopped,
// which is a later line when more follows the rule.
func usersetCutShort(model string, line, col, last int) (dsl.Diagnostic, bool) {
	raw := strings.Split(strings.ReplaceAll(model, "\r\n", "\n"), "\n")
	raw = raw[:min(last+1, len(raw))]
	from := string([]rune(raw[line])[col:])
	text := strings.Join(append([]string{from}, raw[line+1:]...), "\n")
	m := spacedUserset.FindStringSubmatchIndex(text)
	if m == nil {
		return dsl.Diagnostic{}, false
	}
	before := strings.Split(text[:m[2]], "\n")
	at := len([]rune(before[len(before)-1]))
	if len(before) == 1 {
		at += col
	}
	msg := fmt.Sprintf(`" #" starts a comment. Write "%s#%s" with no space.`, text[m[2]:m[3]], text[m[4]:m[5]])
	return dsl.Diagnostic{Line: line + len(before) - 1, Col: at, Msg: msg}, true
}

// bracketEnd is what closes a "[", or shows that nothing will.
var bracketEnd = regexp.MustCompile(`[\]\[]|(?:^|\s)(?:define|type|condition)(?:\s|$)`)

// closed reports whether the "[" at line and col has its "]".
func closed(lines []string, line, col int) bool {
	rest := string([]rune(lines[line])[col+1:]) + "\n" + strings.Join(lines[line+1:], "\n")
	return bracketEnd.FindString(rest) == "]"
}

var (
	// wantsAType is the parser finding another thing where a type's name goes.
	wantsAType = regexp.MustCompile(`^mismatched input '(?:define|condition|<EOF>)' expecting \{(?:WHITESPACE, )?IDENTIFIER,`)
	// spacedUserset is "team #member" where "team#member" was meant.
	spacedUserset = regexp.MustCompile(`^\[[^\[\]]*?([^\s\[\],:#]+)[ \t]+#([\w-]+)\s*[\],]`)
	// itemThenSpace ends in a whole item of a "[ ]" list and the space after it.
	itemThenSpace = regexp.MustCompile(`[\[,]\s*([^\s\[\],:#]+(?:#[^\s\[\],:#]+|:\*)?)\s+$`)
	leadingName   = regexp.MustCompile(`^[^\s\[\],:#*]+`)
)

// beforeAMissingComma is the item of a list that a declared type, at line and
// col, follows with nothing but space between them. Before any other word, a
// comma would not help.
func beforeAMissingComma(lines []string, line, col int) (string, bool) {
	if line >= len(lines) || col > len([]rune(lines[line])) {
		return "", false
	}
	runes := []rune(lines[line])
	next := leadingName.FindString(string(runes[col:]))
	m := itemThenSpace.FindStringSubmatch(string(runes[:col]))
	if m == nil || !declaresType(lines, next) {
		return "", false
	}
	return m[1], true
}

func declaresType(lines []string, name string) bool {
	return slices.ContainsFunc(lines, func(line string) bool {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "extend" {
			f = f[1:]
		}
		return len(f) > 1 && f[0] == "type" && f[1] == name
	})
}

// word is a name or keyword of a relation's rule, and where it stands.
type word struct {
	text      string
	line, col int
	bracketed bool // inside [ ]
	hashed    bool // after "#"
}

// ruleWords is the words of each "define" of each type, keyed "type#relation",
// and each type's relations in the order written.
func ruleWords(lines []string) (map[string][]word, map[string][]string) {
	rules, order := map[string][]word{}, map[string][]string{}
	typ, key, depth := "", "", 0
	for i, line := range lines {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "extend" {
			f = f[1:]
		}
		switch {
		case len(f) > 1 && f[0] == "type":
			typ, key = f[1], ""
			continue
		case len(f) > 0 && f[0] == "condition":
			typ, key = "", ""
		case len(f) > 1 && f[0] == "define":
			name, _, _ := strings.Cut(f[1], ":")
			key, depth = typ+"#"+name, 0
			order[typ] = append(order[typ], name)
		}
		if key == "" {
			continue
		}
		runes := []rune(line)
		from := 0
		if _, rest, found := strings.Cut(line, ":"); found && len(f) > 1 && f[0] == "define" {
			from = len(runes) - len([]rune(rest))
		}
		hashed := false
		for j := from; j < len(runes); j++ {
			switch r := runes[j]; {
			case r == '[':
				depth++
			case r == ']':
				depth--
			case r == '#':
				hashed = true
			case !delimiter(r):
				end := j
				for end < len(runes) && !delimiter(runes[end]) {
					end++
				}
				rules[key] = append(rules[key], word{string(runes[j:end]), i, j, depth > 0, hashed})
				hashed = false
				j = end - 1
			}
		}
	}
	return rules, order
}

func delimiter(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("[](),:#*", r) }

// isModule reports whether the text is one file of a modular model.
func isModule(lines []string) bool {
	i := slices.IndexFunc(lines, func(l string) bool { return l != "" })
	return i >= 0 && strings.HasPrefix(lines[i], "module")
}

const noRelationWords = " has no relation "

// listSoundRelations ends each "has no relation" with what the type does have.
// It waits for every rule to be read: a relation that is itself in error is not
// one to offer.
func listSoundRelations(out []dsl.Diagnostic, order map[string][]string, broken map[string]bool) {
	for i := range out {
		typ, _, found := strings.Cut(out[i].Msg, noRelationWords)
		if !found {
			continue
		}
		sound := slices.DeleteFunc(slices.Clone(order[typ]), func(rel string) bool { return broken[typ+"#"+rel] })
		switch {
		case len(sound) > 0:
			out[i].Msg += ", it has: " + strings.Join(sound, ", ")
		case len(order[typ]) == 0:
			out[i].Msg += ", it has: none"
		}
	}
}

// relationDiagnostics names the relations the rules ask for that their type does
// not have, and a relation defined as nothing but itself.
func relationDiagnostics(lines []string) []dsl.Diagnostic {
	// A module's file alone may lean on relations another file declares.
	if isModule(lines) || !slices.ContainsFunc(lines, func(l string) bool { return l != "" }) {
		return nil
	}
	model, err := transformer.TransformDSLToProto(strings.Join(lines, "\n"))
	if err != nil {
		return nil
	}
	types := map[string]*openfgav1.TypeDefinition{}
	for _, td := range model.GetTypeDefinitions() {
		types[td.GetType()] = td
	}
	rules, order := ruleWords(lines)
	var out []dsl.Diagnostic
	broken := map[string]bool{} // "type#relation" of every rule in error
	for _, td := range model.GetTypeDefinitions() {
		typ := td.GetType()
		for _, rel := range order[typ] {
			words := rules[typ+"#"+rel]
			// report puts msg on the first word of the rule that match accepts.
			report := func(match func(i int, w word) bool, msg string) {
				for i, w := range words {
					if match(i, w) {
						broken[typ+"#"+rel] = true
						out = append(out, dsl.Diagnostic{Line: w.line, Col: w.col, Word: len([]rune(w.text)), Msg: msg})
						return
					}
				}
			}
			at := func(i int) string {
				if i < 0 || i >= len(words) {
					return ""
				}
				return words[i].text
			}
			missing := func(typ, name string) (string, bool) {
				t, declared := types[typ]
				if _, has := t.GetRelations()[name]; !declared || has {
					return "", false
				}
				return typ + noRelationWords + name, true
			}
			direct := td.GetMetadata().GetRelations()[rel].GetDirectlyRelatedUserTypes()
			for _, ref := range direct {
				if msg, ok := missing(ref.GetType(), ref.GetRelation()); ok && ref.GetRelation() != "" {
					report(func(i int, w word) bool {
						return w.bracketed && w.hashed && w.text == ref.GetRelation() && at(i-1) == ref.GetType()
					}, msg)
				}
			}
			rule := td.GetRelations()[rel]
			if rule.GetComputedUserset().GetRelation() == rel {
				report(func(_ int, w word) bool { return !w.bracketed && w.text == rel },
					rel+" is defined as itself. Add [user] or another relation.")
				continue
			}
			var walk func(u *openfgav1.Userset)
			walk = func(u *openfgav1.Userset) {
				switch v := u.GetUserset().(type) {
				case *openfgav1.Userset_ComputedUserset:
					name := v.ComputedUserset.GetRelation()
					if msg, ok := missing(typ, name); ok {
						report(func(i int, w word) bool {
							return !w.bracketed && w.text == name && at(i+1) != "from" && at(i-1) != "from"
						}, msg)
					}
				case *openfgav1.Userset_TupleToUserset:
					via := v.TupleToUserset.GetTupleset().GetRelation()
					name := v.TupleToUserset.GetComputedUserset().GetRelation()
					if msg, ok := missing(typ, via); ok {
						report(func(i int, w word) bool { return !w.bracketed && w.text == via && at(i-1) == "from" }, msg)
						return
					}
					// One of the types "via" leads to has to have it.
					first := ""
					for _, ref := range td.GetMetadata().GetRelations()[via].GetDirectlyRelatedUserTypes() {
						msg, ok := missing(ref.GetType(), name)
						if !ok {
							return
						}
						if first == "" {
							first = msg
						}
					}
					if first != "" {
						report(func(i int, w word) bool {
							return !w.bracketed && w.text == name && at(i+1) == "from" && at(i+2) == via
						}, first)
					}
				case *openfgav1.Userset_Union:
					for _, c := range v.Union.GetChild() {
						walk(c)
					}
				case *openfgav1.Userset_Intersection:
					for _, c := range v.Intersection.GetChild() {
						walk(c)
					}
				case *openfgav1.Userset_Difference:
					walk(v.Difference.GetBase())
					walk(v.Difference.GetSubtract())
				}
			}
			walk(rule)
		}
	}
	listSoundRelations(out, order, broken)
	slices.SortFunc(out, func(a, b dsl.Diagnostic) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Col - b.Col
	})
	return out
}
