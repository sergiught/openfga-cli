//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package sandbox

import "context"

// Here a dead session cannot be told from a running one for certain, so no
// scratch folder is ever claimed.
func holdScratch(string) (release func()) { return func() {} }

func shareScratch(context.Context, string) (release func(), err error) { return func() {}, nil }

func claimScratch(string) (release func(), dead bool) { return nil, false }

func ownedByMe(string) bool { return false }
