package fga

import (
	"strings"
	"testing"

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
		"computed":          {with("or owner", "or boss"), "doc has no relation boss, it has: parent, owner, viewer", 15},
		"from, target":      {with("or owner", "or boss from parent"), "team has no relation boss, it has: member, admin", 15},
		"from, via":         {with("or owner", "or member from folder"), "doc has no relation folder, it has: parent, owner, viewer", 15},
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
