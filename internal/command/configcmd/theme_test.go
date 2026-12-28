package configcmd

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"charm.land/log/v2"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

// With no usable theme in the config, mono can be in use in place of the
// default, such as on a 16-colour terminal.
func TestThemeSaysWhatIsInUse(t *testing.T) {
	configtest.Isolate(t)
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Mono())
	for _, set := range []string{"", "drakula"} {
		c := cli.New(log.New(io.Discard), &config.Config{Theme: set}, "test")
		c.JSON = true
		var out bytes.Buffer
		cmd := NewTheme(c)
		cmd.SetOut(&out)
		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), `"current": "mono"`) && !strings.Contains(out.String(), `"current":"mono"`) {
			t.Errorf("theme %q: %s", set, out.String())
		}
	}
}
