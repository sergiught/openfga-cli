package playground

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// The reason of a failed check says each answer the way the heading above it does.
func TestAFailedCheckSaysAllowedAndDeniedInItsReason(t *testing.T) {
	out := ansi.Strip(whyFailed(modeltest.AssertionResult{
		Kind: "check", Expected: true, Got: false,
		Explain: &modeltest.Explain{Tree: &modeltest.ExplainNode{
			Label: "repo:x#reader", Children: []*modeltest.ExplainNode{{Label: "team:a#member", Result: true}},
		}},
	}))
	assert.Equal(t, "expected allowed, got denied\nrepo:x#reader [denied]\n└─ team:a#member [allowed]", out)
}
