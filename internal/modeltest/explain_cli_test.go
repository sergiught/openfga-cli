package modeltest

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

// What `ofga model test` prints under a failed check keeps true and false.
func TestRenderExplainOfTheCommandSaysTrueAndFalse(t *testing.T) {
	var b strings.Builder
	RenderExplain(&b, AssertionResult{
		Kind: kindCheck, Expected: true, Got: false,
		Explain: &Explain{Tree: &ExplainNode{
			Label: "repo:x#reader", Children: []*ExplainNode{{Label: "team:a#member", Result: true}},
		}},
	})
	assert.Equal(t, "expected: true    got: false\nrepo:x#reader [false]\n└─ team:a#member [true]\n", ansi.Strip(b.String()))
}
