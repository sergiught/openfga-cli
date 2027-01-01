package playground

import (
	"strings"
	"testing"

	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// The count and the words after it read as one phrase.
func TestTheAssertionsHeadingAgreesWithItsCount(t *testing.T) {
	m := threeAssertions(t, 150, 42)
	assert.Contains(t, seen(m), "3  checks with their expected answers")
	m.assertions = m.assertions[:1]
	m.populateAssertions()
	assert.Contains(t, seen(m), "1  check with its expected answer")
}

// The side panel draws the tuple as Tuples does, one part under the other.
func TestTheAssertionPanelDrawsTheTupleAsTuplesDoes(t *testing.T) {
	m := threeAssertions(t, 141, 38)
	object := "repo:openfga/a-very-long-repository-name-that-does-not-fit/openfga-cli"
	m.assertions[0].TupleKey.Object = object
	m.populateAssertions()
	_, card := m.assertionPreview()
	card = stripANSIView(card)
	assert.Contains(t, card, "User")
	assert.Contains(t, card, "Object")
	for _, line := range strings.Split(card, "\n") {
		assert.False(t, strings.Contains(line, "user:anne") && strings.Contains(line, "viewer"), "one row each: %q", line)
	}
	// A long id keeps both of its ends.
	assert.Regexp(t, `repo:openfga/a[^ ]*…[^ ]*/openfga-cli`, card)
	assert.Contains(t, card, "allowed")
}

// An empty section offers to add one once, and shows what one looks like.
func TestAssertionsEmptyStateOffersOneAddAndAnExample(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		m := sizedModel(t, size[0], size[1])
		m.section, m.storeID, m.modelID, m.assertModelID, m.loading = secAssertions, "s", "m", "m", false
		m.assertions, m.assertionsLoaded = []openfga.Assertion{}, true

		body := stripANSIView(m.assertionsBody())
		assert.Contains(t, body, "user:anne  viewer  document:1  should be allowed", "%v", size)
		assert.NotContains(t, strings.ToLower(body), "add an assertion", "%v", size)
		assert.NotContains(t, body, "…", "%v", size)
		regionAt(t, m, "key:a") // the Add button stays
	}
}

// A new assertion ends at the answer to expect: the context is extra, so ↵
// there saves, as it does on the last field of a tuple.
func TestEnterOnExpectSavesTheAssertion(t *testing.T) {
	m := assertionForm(t, "e", plainAssertion)
	m = focusLabel(t, m, "Expect")
	m = press(t, m, "enter")
	assert.Equal(t, formNone, m.formKind, "status %q", m.status)
	assert.True(t, m.assertionsWriting)
}

// With the context asked for, ↵ goes on into its fields.
func TestEnterOnExpectGoesOnIntoTheContext(t *testing.T) {
	a := plainAssertion
	a.Context = map[string]any{"ip": "10.0.0.1"}
	m := assertionForm(t, "e", a)
	m = focusLabel(t, m, "Expect")
	m = press(t, m, "enter")
	assert.Equal(t, formWriteAssertion, m.formKind)
	assert.Equal(t, contextToggle, m.form.FocusedLabel())
}

// In Model itself "3, then e" leads nowhere: it offers to write one.
func TestModelOffersToWriteTheFirstModel(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}, {60, 16}} {
		m := playground(t, size[0], size[1])
		m.section, m.storeID, m.modelID, m.loading, m.modelLoaded = secModel, "s", "", false, true
		m.modelDSL, m.graph = "", fga.Graph{}

		view := seen(m)
		assert.Contains(t, view, "This store has no model yet.", "%v", size)
		assert.NotContains(t, view, "3, then e", "%v", size)
		assert.NotContains(t, view, "Edit", "%v", size)
		assert.Contains(t, view, "Write a model", "%v", size)
		x, y := regionAt(t, m, "key:e")
		require.True(t, clickAt(m, x, y).editorOpen, "%v\n%s", size, view)
		assert.True(t, press(t, m, "e").editorOpen, "%v", size)

		// Elsewhere the way there is still named.
		m.section = secTuples
		m.tuples, m.tuplesLoaded = nil, true
		assert.Contains(t, bodyText(m), "3, then e", "%v", size)
	}
}
