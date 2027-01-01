package fga

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

// Without a check of the groups a direct box lists, nobody knows whether the
// user is in one, so the picture must not say what decided.
func TestAGroupNotLookedIntoIsNotCalledMissing(t *testing.T) {
	r := GrantResolver{Check: func(string, string, string) bool { return true }}
	render := func(viewers ...string) string {
		root := &ResNode{Name: "document:1#viewer", Op: ResExclusion, Children: []*ResNode{
			{Name: "document:1#viewer", Users: viewers},
			{Name: "document:1#viewer", Computed: "document:1#banned"},
		}}
		assert.False(t, MarkGranted(root, "user:anne", r))
		return ansi.Strip(RenderResolution(root, "user:anne", "document:1", "viewer"))
	}
	assert.NotContains(t, render("team:x#member"), "missing")
	assert.Contains(t, render("user:bob"), "missing")
	assert.Contains(t, render("user:anne", "team:x#member"), "blocked by")
}
