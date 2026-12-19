//go:build !unix

package base

// probeTTY has no terminal query on this platform: the background is dark.
func probeTTY() bool { return false }
