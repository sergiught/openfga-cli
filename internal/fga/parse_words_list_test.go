package fga

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The names offered in place of a missing one are those that can be used: not a
// relation that is in error itself.
func TestMissingRelationListsOnlySoundOnes(t *testing.T) {
	messages := func(relations string) (out []string) {
		for _, d := range relationDiagnostics(strings.Split("model\n  schema 1.1\ntype user\ntype document\n  relations\n"+relations, "\n")) {
			out = append(out, d.Msg)
		}
		return out
	}
	assert.Equal(t, []string{"document has no relation boss, it has: owner"},
		messages("    define viewer: [user] or boss\n    define owner: [user]"))
	// A later relation in error is left out of an earlier one's list too.
	assert.Equal(t, []string{
		"document has no relation boss, it has: owner",
		"document has no relation chief, it has: owner",
	}, messages("    define viewer: [user] or boss\n    define editor: [user] or chief\n    define owner: [user]"))
	assert.Equal(t, []string{"document has no relation boss"}, messages("    define viewer: [user] or boss"))
}
