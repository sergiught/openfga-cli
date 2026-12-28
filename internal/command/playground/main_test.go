package playground

import (
	"os"
	"testing"
	"time"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// TestMain shortens the playground benchmark: tests assert on answers and
// rendering, not on timings, and each bench otherwise dominates the package's
// runtime under -race.
func TestMain(m *testing.M) {
	benchIterations = 2
	// The zone is pinned here, before any test goroutine exists: a test may not
	// write time.Local while goroutines left behind by other tests (an abandoned
	// command doing an HTTP call) still read it through time.Now().
	time.Local = time.FixedZone("CET", 3600)
	os.Exit(configtest.Main(m))
}
