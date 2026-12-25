package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestARunDroppedForAChangedListIsSaid(t *testing.T) {
	configtest.Isolate(t)
	m := sectionOf(sizedModel(t, 150, 42), secAssertions)
	one := []openfga.Assertion{assertionOf("user:anne")}
	two := append([]openfga.Assertion{assertionOf("user:bob")}, one...)
	loaded := func(m Model, set []openfga.Assertion) Model {
		return feed(t, m, assertionsLoadedMsg{storeID: m.storeID, modelID: m.modelID, gen: m.assertLoadGen, assertions: set})
	}

	m = loaded(m, one)
	m = loaded(m, two)
	assert.NotContains(t, seen(m), "run dropped", "nothing was running")

	m.beginAssertRun(-1)
	m = loaded(m, two)
	assert.NotContains(t, seen(m), "run dropped", "the list is the same")

	m = loaded(m, one)
	assert.Contains(t, seen(m), "run dropped")
	assert.NotContains(t, seen(m), "running")
}
