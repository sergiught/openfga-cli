package sandbox

import (
	"fmt"
	"os"
	"testing"
)

// TestMain gives the sessions a temporary folder of their own: some tests clean
// up after dead ones, which must not reach a real playground's.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ofga-sandbox-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} { // Windows reads the last two
		_ = os.Setenv(name, dir)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
