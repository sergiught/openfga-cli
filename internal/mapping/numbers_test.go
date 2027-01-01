package mapping

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// yaml.v3 writes a float this large or small as "1e+21", which mapper reads as
// text: the file must not be taken for one the editor cannot hold.
func TestAContextNumberStaysAsItIsWritten(t *testing.T) {
	for _, n := range []string{"1e21", "1.0e21", "1000000000000000000000.0", "1000000.0", "1.0e-7", "-1000000000000000000000.0"} {
		src := `version: "1"
rules:
  - name: r
    when: "true"
    tuples:
      - user: "user:1"
        relation: "member"
        object: "org:1"
tests:
  - name: t
    input:
      a: ` + n + `
    expect_tuples:
      - user: "user:1"
        relation: "member"
        object: "org:1"
        condition: c
        context:
          n: ` + n + `
`
		f, err := LoadDraftBytes("mapping.yaml", []byte(src))
		require.NoError(t, err, n)
		require.True(t, f.Editable, "%s: %s", n, f.Reason)
		f.Doc.Rules[0].Name = "renamed"
		out, _, err := f.Render(f.Doc)
		require.NoError(t, err, n)
		assert.Contains(t, string(out), "a: "+n+"\n", n)
		assert.Contains(t, string(out), "n: "+n+"\n", n)
	}
}
