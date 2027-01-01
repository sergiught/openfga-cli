// Package racetest tells a test whether the race detector is on.
package racetest

import "testing"

// SkipSweep skips t under the race detector. It is for a sweep: a test that
// repeats the same work for every size, screen or random model. The detector
// makes one about ten times slower, and has nothing to find in it that the
// package's other tests do not show it. make test and CI also run every test
// without the detector, so a sweep always runs there.
func SkipSweep(t testing.TB) {
	t.Helper()
	if Enabled {
		t.Skip("a sweep runs without the race detector")
	}
}
