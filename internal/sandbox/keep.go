package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The playground's small notes live beside its saved database.
func keptNote(savedPath string) string      { return savedPath + ".kept" }
func lastStoreNote(savedPath string) string { return savedPath + ".store" }

// Keep copies the working database beside SavedPath, for a run that ends with
// nobody to ask, and notes it for TakeKept. SavedPath is not touched. On failure
// the scratch copy stays and the error says where.
func (s *Session) Keep() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errors.New("playground session already closed")
	}
	path, err := s.keep()
	if err != nil {
		// The terminal may be gone: the next start says where they are, from the
		// note, or else as a dead session's. Without its marker the folder would
		// pass for one with nothing in it.
		_, unmarked := os.Stat(s.ds.marker)
		if noteKept(s.savedPath, s.scratchDB) || unmarked != nil {
			s.keepScratch()
		}
		s.saveFailed = true
		return "", fmt.Errorf("%w\nyour changes are kept in %s", err, s.scratchDB)
	}
	s.closed = true
	// Removed before unlocked: a start in between would keep the work again.
	_ = os.RemoveAll(s.scratch)
	s.release()
	return path, nil
}

func (s *Session) keep() (string, error) {
	if err := s.shutdown(); err != nil {
		return "", err
	}
	return keepDatabase(s.scratchDB, s.savedPath)
}

// keepDatabase copies db, its write-ahead log folded in, under a new name beside
// savedPath and notes it for TakeKept. db stays.
func keepDatabase(db, savedPath string) (string, error) {
	if err := checkpointWAL(db); err != nil {
		return "", err
	}
	saved, err := filepath.Abs(savedPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(saved), 0o700); err != nil { //nolint:gosec // the path is from our own marker, in our own folder
		return "", fmt.Errorf("create playground data dir: %w", err)
	}
	// A new name each time: an earlier kept copy is never written over.
	stem := strings.TrimSuffix(saved, filepath.Ext(saved)) + "-kept-" + time.Now().Format("20060102-150405")
	path := stem + ".db"
	for i := 2; ; i++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // the path is from our own marker, in our own folder
		if err == nil {
			_ = f.Close()
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("keep playground database: %w", err)
		}
		path = fmt.Sprintf("%s-%d.db", stem, i)
	}
	if err := copyAtomic(db, path); err != nil {
		_ = os.Remove(path) //nolint:gosec // the path is from our own marker, in our own folder
		return "", err
	}
	// A note that cannot be written only costs the reminder.
	_ = noteKept(savedPath, path)
	return path, nil
}

// noteKept adds path to what TakeKept reports, and returns whether it could.
func noteKept(savedPath, path string) bool {
	f, err := os.OpenFile(keptNote(savedPath), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the path is from our own marker, in our own folder
	if err != nil {
		return false
	}
	_, err = fmt.Fprintln(f, path)
	return errors.Join(err, f.Close()) == nil
}

// TakeKept returns the databases kept since the last call, oldest first, that
// are still there. Each is reported once.
func TakeKept(savedPath string) []string {
	b, err := os.ReadFile(keptNote(savedPath))
	if err != nil {
		return nil
	}
	_ = os.Remove(keptNote(savedPath))
	var paths []string
	for _, p := range strings.Split(string(b), "\n") {
		if _, err := os.Stat(p); p != "" && err == nil { //nolint:gosec // our own note beside the save; only stats it
			paths = append(paths, p)
		}
	}
	return paths
}

// LastStore is the store that was open when the last playground ended.
func LastStore(savedPath string) (id, name string) {
	b, err := os.ReadFile(lastStoreNote(savedPath))
	if err != nil {
		return "", ""
	}
	id, name, _ = strings.Cut(strings.TrimSuffix(string(b), "\n"), "\n")
	return id, name
}

// SetLastStore notes the open store. The name is what finds it again when the
// sample stores are built anew and get new IDs.
func SetLastStore(savedPath, id, name string) error {
	if err := os.MkdirAll(filepath.Dir(savedPath), 0o700); err != nil {
		return err
	}
	return os.WriteFile(lastStoreNote(savedPath), []byte(id+"\n"+name+"\n"), 0o600)
}
