package fga

import (
	"fmt"
	"strings"
	"testing"

	transformer "github.com/openfga/language/pkg/go/transformer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const wordsModel = `model
  schema 1.1

type user

type team
  relations
    define member: [user]
    define admin: [user]

type doc
  relations
    define parent: [team]
    define owner: [user]
    define viewer: [user] or owner
`

func TestModelDiagnosticsSayItPlainlyOnTheRightLine(t *testing.T) {
	with := func(old, repl string) string { return strings.Replace(wordsModel, old, repl, 1) }
	for name, tc := range map[string]struct {
		model, msg string
		line       int
	}{
		"text before model": {"xyz" + wordsModel, `A model starts with "model", then "schema 1.1".`, 1},
		"no schema":         {with("  schema 1.1\n", ""), `A model starts with "model", then "schema 1.1".`, 3},
		"or at the end":     {with("or owner", "or"), `A relation is missing after "or".`, 15},
		"or in the middle":  {with("define owner: [user]", "define owner: [user] or"), `A relation is missing after "or".`, 14},
		"but not":           {with("or owner", "but not"), `A relation is missing after "but not".`, 15},
		"bracket":           {with("member: [user]", "member: [user"), `"[" is not closed.`, 8},
		"bracket at end":    {with("viewer: [user] or owner", "viewer: [user"), `"[" is not closed.`, 15},
		"bracket, comments": {"# a [\n\n" + with("member: [user]", "member: [user # ]"), `"[" is not closed.`, 10},
		"bracket, CRLF":     {strings.ReplaceAll(with("member: [user]", "member: [user"), "\n", "\r\n"), `"[" is not closed.`, 8},
		"bracket, module":   {"module a\n\nextend type doc\n  relations\n    define x: [user\n", `"[" is not closed.`, 5},
		"two names":         {with("viewer: [user]", "viewer: [user team]"), `A comma is missing after "user".`, 15},
		"two names, later":  {with("viewer: [user]", "viewer: [user, team#member user]"), `A comma is missing after "team#member".`, 15},
		"spaced userset":    {with("viewer: [user]", "viewer: [team #member]"), `" #" starts a comment. Write "team#member" with no space.`, 15},
		"spaced wildcard":   {with("viewer: [user]", "viewer: [user :*]"), "mismatched input ':' expecting {',', ']'}", 15},
		"after a condition": {with("viewer: [user]", "viewer: [user with c d]"), "extraneous input 'd' expecting {',', ']'}", 15},
		"itself":            {with("member: [user]", "member: member"), "member is defined as itself. Add [user] or another relation.", 8},
		"computed":          {with("or owner", "or boss"), "doc has no relation boss, it has: parent, owner", 15},
		"from, target":      {with("or owner", "or boss from parent"), "team has no relation boss, it has: member, admin", 15},
		"from, via":         {with("or owner", "or member from folder"), "doc has no relation folder, it has: parent, owner", 15},
		"userset":           {with("viewer: [user]", "viewer: [team#boss]"), "team has no relation boss, it has: member, admin", 15},
		"no relations":      {with("viewer: [user]", "viewer: [user#boss]"), "user has no relation boss, it has: none", 15},
		"unknown is kept":   {with("define owner: [user]", "define owner [user]"), "missing ':' at '['", 14},
	} {
		t.Run(name, func(t *testing.T) {
			d := ModelDiagnostics(tc.model)
			require.NotEmpty(t, d)
			assert.Equal(t, tc.msg, d[0].Msg)
			assert.Equal(t, tc.line, d[0].Line+1)
		})
	}
}

func TestModelDiagnosticsLeaveAGoodModelAlone(t *testing.T) {
	for name, model := range map[string]string{
		"plain":      wordsModel,
		"comments":   "# see [doc] or boss\n" + strings.Replace(wordsModel, "or owner", "or owner # or [boss]", 1),
		"from":       strings.Replace(wordsModel, "or owner", "or admin from parent or owner", 1),
		"userset":    strings.Replace(wordsModel, "viewer: [user]", "viewer: [user:*, team#member with c]", 1) + "\ncondition c(a: int) {\n  a > 0\n}\n",
		"one of two": strings.Replace(wordsModel, "parent: [team]", "parent: [user, team]", 1) + "    define x: member from parent\n",
	} {
		assert.Empty(t, ModelDiagnostics(model), name)
	}
}

// The parser stops a line late when more follows the rule, so the userset has
// to be found between the bracket and there.
func TestModelDiagnosticsPointAtASpacedUsersetWhereverItStands(t *testing.T) {
	for rule, at := range map[string]int{
		"[team #member]":       1,
		"[user, team #member]": 7,
		"[team #member, user]": 1,
		"[team #member] or v2": 1,
	} {
		for name, tc := range map[string]struct {
			old, define string
			line        int
		}{
			"middle": {"owner: [user]", "owner: ", 14},
			"end":    {"viewer: [user] or owner", "viewer: ", 15},
		} {
			for eol, sep := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
				t.Run(rule+" "+name+" "+eol, func(t *testing.T) {
					model := strings.Replace(wordsModel, tc.old, tc.define+rule, 1)
					d := ModelDiagnostics(strings.ReplaceAll(model, "\n", sep))
					require.NotEmpty(t, d)
					assert.Equal(t, `" #" starts a comment. Write "team#member" with no space.`, d[0].Msg)
					assert.Equal(t, tc.line, d[0].Line+1)
					assert.Equal(t, len("    define "+tc.define)+at, d[0].Col)
				})
			}
		}
	}
}

// A comma helps only between two types, so any other word keeps the parser's
// text, which names it.
func TestModelDiagnosticsAskForACommaOnlyBeforeAType(t *testing.T) {
	for _, rule := range []string{"[user or team]", "[user but not team]", "[user from team]", "[user wth c]", "[user type]"} {
		d := ModelDiagnostics(strings.Replace(wordsModel, "viewer: [user]", "viewer: "+rule, 1))
		require.NotEmpty(t, d, rule)
		assert.NotContains(t, d[0].Msg, "comma", rule)
		assert.Contains(t, d[0].Msg, "'", rule)
	}
	d := ModelDiagnostics("module a\n\nextend type team\n  relations\n    define x: [user team]\n\ntype user\n")
	require.NotEmpty(t, d)
	assert.Equal(t, `A comma is missing after "user".`, d[0].Msg)
}

// A list half typed above other lines makes the parser stop on one of those.
func TestModelDiagnosticsFindAnOpenBracketAboveOtherLines(t *testing.T) {
	for _, rule := range []string{"[", "[user,"} {
		for name, tail := range map[string]string{
			"a define":    "\n    define w: [user]\n",
			"a condition": "\ncondition c(a: int) {\n  a > 0\n}\n",
			"a type":      "\ntype z\n",
			"the end":     "\n",
		} {
			d := ModelDiagnostics(strings.Replace(wordsModel, "[user] or owner\n", rule+tail, 1))
			require.NotEmpty(t, d, "%s %s", rule, name)
			assert.Equal(t, `"[" is not closed.`, d[0].Msg, "%s %s", rule, name)
			assert.Equal(t, []int{15, len("    define viewer: ")}, []int{d[0].Line + 1, d[0].Col}, "%s %s", rule, name)
		}
	}
}

// A module's file may name a type that another file declares: say so, and not
// that the type is undefined.
func TestATypeOfAnotherModuleIsSaidPlainly(t *testing.T) {
	got := ModelDiagnostics("# files\nmodule files\n\ntype doc\n  relations\n    define parent: [folder]\n")
	want := `Type "folder" is not declared here. The editor reads this module file alone.`
	if len(got) != 1 || got[0].Msg != want || got[0].Line != 5 || got[0].Word != len("folder") {
		t.Fatalf("got %+v", got)
	}
}

// The parser cuts a line at " #" inside a quoted text too, so such a model does
// not load and the editor must say so.
func TestModelDiagnosticsReadAHashInQuotesAsTheParserDoes(t *testing.T) {
	const model = "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: [user with tagged]\ncondition tagged(tag: string) {\n  tag == %q\n}\n"
	for text, loads := range map[string]bool{"#important": true, " #important": false} {
		dsl := fmt.Sprintf(model, text)
		_, err := transformer.TransformDSLToProto(dsl)
		require.Equal(t, loads, err == nil, "%q: %v", text, err)
		require.Equal(t, loads, len(ModelDiagnostics(dsl)) == 0, "%q", text)
	}
}
