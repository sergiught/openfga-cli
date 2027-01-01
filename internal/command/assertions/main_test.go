package assertions

import (
	"os"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// TestMain keeps the shell's OPENFGA_* settings and the real config out of the tests.
func TestMain(m *testing.M) { os.Exit(configtest.Main(m)) }
