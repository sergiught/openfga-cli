//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package sandbox

// Here a dead session cannot be told from a running one for certain, so no
// scratch folder is ever claimed.
func holdScratch(string) (release func()) { return func() {} }

func shareScratch(string) (release func()) { return func() {} }

func claimScratch(string) (release func(), dead bool) { return nil, false }

func ownedByMe(string) bool { return false }
