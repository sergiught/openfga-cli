package base

import (
	"io"
	"strings"
	"testing"

	"charm.land/log/v2"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/config"
)

func TestUnknownConfigThemeIsHeldForFullScreenPrograms(t *testing.T) {
	colorEnv(t)
	a := cli.New(log.New(io.Discard), config.New(), "test")
	a.Config.Theme = "drakula"
	if err := New(a).applyEnvironment(); err != nil {
		t.Fatal(err)
	}
	defer a.HoldWarnings()()
	got := client.TakeWarnings()
	if len(got) != 1 || !strings.HasPrefix(got[0], `unknown theme "drakula" in the config (available: `) ||
		!strings.Contains(got[0], "nord") {
		t.Fatalf("held = %q", got)
	}
}
