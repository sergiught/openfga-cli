package modeldiff_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/modeldiff"
)

func TestDiffShapeFindsWhatDiffFindsWithoutWeighing(t *testing.T) {
	old, nw := mustModel(t, costBase), mustModel(t, costWider)
	full, shape := modeldiff.Diff(old, nw), modeldiff.DiffShape(old, nw)

	require.NotEmpty(t, full.Cost)
	assert.Empty(t, shape.Cost)
	assert.Equal(t, full.Breaking, shape.Breaking)
	assert.Equal(t, full.Changed, shape.Changed)
	assert.Equal(t, full.Added, shape.Added)
}

func TestARemovedDirectTypeNamesItsUser(t *testing.T) {
	const head = "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: "
	r := modeldiff.DiffShape(mustModel(t, head+"[user, user:*]\n"), mustModel(t, head+"[user]\n"))

	require.Len(t, r.Breaking, 1)
	assert.Equal(t, "user:*", r.Breaking[0].User)

	b, err := json.Marshal(r.Breaking[0])
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"User"`)
	assert.NotContains(t, string(b), `"user"`)
}
