package sandbox

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	sqlitedriver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// realFile is the file a symbolic link at path points at, or path itself.
// SQLite keeps a database's log beside that file, and a rename onto the link
// would replace the link and leave the file as it was.
func realFile(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	} else if !errors.Is(err, fs.ErrNotExist) {
		return path
	}
	// A link whose target is not there yet is followed by hand.
	for range 40 {
		dest, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(path), dest)
		}
		path = dest
	}
	return path
}

var errInUse = errors.New("is open in another program, so it was not replaced")

var errFolder = errors.New("the folder can't be written to")

// folderError is errFolder naming the folder.
type folderError struct{ dir string }

func (e *folderError) Error() string { return "the folder " + e.dir + " can't be written to" }

func (e *folderError) Unwrap() error { return errFolder }

// takesFiles reports whether a file can be made in dir, as a save has to.
func takesFiles(dir string) bool {
	f, err := os.CreateTemp(dir, ".ofga-*")
	if err != nil {
		return !errors.Is(err, fs.ErrPermission) && !errors.Is(err, syscall.EROFS)
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return true
}

// checkFree fails unless no other connection holds a lock on the database at
// path: in WAL mode one that is merely open, otherwise one that is reading or
// writing. Replacing the file or removing its log would pull them from under it.
//
// A damaged or read-only save can't be locked and can still be replaced. When
// nobody else is there, closing folds the log into the database, which keeps
// what both hold. It is a variable so that the tests can step around it.
var checkFree = func(path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	dsn := path
	if strings.Contains(path, "?") {
		// The driver would take the rest of the name for its settings.
		dsn = "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	for _, stmt := range []string{"PRAGMA busy_timeout=0", "PRAGMA locking_mode=EXCLUSIVE", "BEGIN EXCLUSIVE", "ROLLBACK"} {
		_, err := db.Exec(stmt)
		if err == nil {
			continue
		}
		var se *sqlitedriver.Error
		if errors.As(err, &se) {
			switch se.Code() & 0xff {
			case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
				return errInUse
			}
		}
		if damaged(err) || readOnly(path) {
			return nil
		}
		return fmt.Errorf("could not tell whether another program has it open, so it was not replaced: %w", err)
	}
	return nil
}

// readOnly reports that the database or a file SQLite keeps beside it can't be
// written, which is why locking it fails.
func readOnly(path string) bool {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().Perm()&0o200 == 0 {
			return true
		}
	}
	return false
}
