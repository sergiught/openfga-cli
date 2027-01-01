package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// The drawing and the column it opens on come from one layout of the tree.
func TestARefreshLaysTheTreeOutOnce(t *testing.T) {
	m := newTestModel().(Model)
	m.resVP.SetWidth(80)
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"user:anne"}, Via: "user:anne", Granted: true}
	laid := 0
	fga.ResolutionLaidOut = func() { laid++ }
	t.Cleanup(func() { fga.ResolutionLaidOut = nil })

	m.refreshResVP()

	assert.Equal(t, 1, laid)
	assert.NotZero(t, m.resFocus[1], "no box to open on")
}
