//go:build race

package playground

// The race detector makes the walk some ten times slower and has nothing to
// find in it, so under it one size is walked.
const walkThin = true
