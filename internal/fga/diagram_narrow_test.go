package fga

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
)

// A server can send a name that leaves nothing once it is safe to print.
func TestARelationNameWithNothingToPrintStillDraws(t *testing.T) {
	for _, name := range []string{"", "\x01\x02"} {
		g := ParseModel(&openfga.AuthorizationModel{TypeDefinitions: []openfga.TypeDefinition{
			{Type: "doc", Relations: map[string]openfga.Userset{name: openfga.This()}},
		}})
		for _, opts := range []DiagramOptions{{Width: 140}, {Width: 140, Plain: true}} {
			assert.NotPanics(t, func() { g.RenderDiagramWith(opts) }, "name %q, plain %t", name, opts.Plain)
		}
	}
}

// What is taken away can be a long rule; it is not worth a card as wide as it.
func TestALongExceptIsNotSpelledOutOnAnyCard(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1

type user

type folder
  relations
    define suspended_members: [user]

type document
  relations
    define parent: [folder]
    define blocked_users: [user]
    define banned: [user]
    define viewer: [user] but not banned
    define editor: [user] but not (blocked_users or banned or suspended_members from parent)
`)
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Width: 300}))
	assert.NotContains(t, out, "except banned")
	assert.NotContains(t, out, "suspended_members from")
	for _, row := range cardRows(t, out, "document") {
		assert.LessOrEqual(t, len([]rune(row)), cardMaxInner, "%q", row)
	}
}

// 109 cells is the pane of the usual recording, 141 columns by 38.
func TestTheDocsModelFitsItsPane(t *testing.T) {
	g := docsGraph(t)
	for _, width := range []int{109, 112} {
		out := g.RenderDiagramWith(DiagramOptions{Width: width, ViewportHeight: 31})
		_, drawing, _ := strings.Cut(ansi.Strip(out), "\n\n")
		for _, row := range strings.Split(drawing, "\n") {
			assert.LessOrEqual(t, ansi.StringWidth(strings.TrimRight(row, " ")), width, "%q", row)
		}
	}
}
