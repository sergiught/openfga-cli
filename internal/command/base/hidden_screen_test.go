package base

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
)

// --plain is for what is printed. A screen is read by a person, who has to tell
// two names apart and edit the one that is there.
func TestAScreenShowsHiddenCharactersUnderPlain(t *testing.T) {
	configtest.Isolate(t)
	const name = "user:anne\u200b"
	old := runRealPlayground
	t.Cleanup(func() { runRealPlayground, style.DropHidden = old, false })
	var drawn, sent string
	runRealPlayground = func(context.Context, *cli.CLI) error {
		drawn = style.SanitizeValue(name)
		f := field.NewForm(field.New("User", ""))
		f.SetValues([]string{name})
		sent = f.Values()[0]
		return nil
	}

	style.DropHidden = true // as --plain leaves it
	c := &Command{cli: &cli.CLI{Plain: true}}
	root := &cobra.Command{Use: "ofga"}
	root.SetContext(context.Background())
	assert.NoError(t, c.launchPlayground(root))

	assert.Equal(t, "user:anne<U+200B>", drawn)
	assert.Equal(t, name, sent)
	assert.True(t, style.DropHidden, "what is printed afterwards stays without marks")
}
