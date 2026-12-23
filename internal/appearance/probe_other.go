//go:build !unix

package appearance

// probeTTY has no terminal query on this platform: the background is dark.
func probeTTY() bool { return false }
