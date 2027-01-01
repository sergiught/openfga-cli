//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package sandbox

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// holdScratch marks dir as in use until release is called or the process ends.
// The file is locked before it gets its name, so it is never seen unlocked. If
// any step fails there is no lock file, and the folder is never cleaned up.
func holdScratch(dir string) (release func()) {
	tmp := filepath.Join(dir, ownerFile+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil || os.Rename(tmp, filepath.Join(dir, ownerFile)) != nil {
		_ = os.Remove(tmp)
		_ = f.Close()
		return func() {}
	}
	return func() { _ = f.Close() }
}

// shareScratch holds dir's lock, if it has one, together with whoever else has
// dir's database open: claimScratch fails until the last of them lets go. The
// lock of a running session cannot be shared, and needs no help.
func shareScratch(dir string) (release func()) {
	f, err := os.OpenFile(filepath.Join(dir, ownerFile), os.O_RDWR|unix.O_NOFOLLOW, 0)
	if err != nil {
		return func() {}
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB) != nil {
		_ = f.Close()
		return func() {}
	}
	return func() { _ = f.Close() }
}

// claimScratch takes dir's lock if the session that made it is gone.
func claimScratch(dir string) (release func(), dead bool) {
	f, err := os.OpenFile(filepath.Join(dir, ownerFile), os.O_RDWR|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		_ = f.Close()
		return nil, false
	}
	return func() { _ = f.Close() }, true
}

func ownedByMe(dir string) bool {
	fi, err := os.Lstat(dir)
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
