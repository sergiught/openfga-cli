package modeltest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// unreadName names the result that stands for a file Reload could not read.
const unreadName = "could not read the file"

// Reload reads ws's files from disk again, so that a long-lived caller tests
// what is there now. Unlike LoadWorkspace, a test file that cannot be read does
// not fail the load: it is kept with its Err, and the other files still run.
func Reload(ws *Workspace) (*Workspace, error) {
	out := *ws
	m := ws.Manifest
	if m != nil && m.path != "" {
		fresh, err := parseManifest(m.path)
		if errors.Is(err, fs.ErrNotExist) && ws.flags.complete() {
			fresh, err = &Manifest{Version: 1, path: m.path}, nil
		}
		if err != nil {
			return nil, err
		}
		ws.flags.over(fresh)
		m, out.Manifest = fresh, fresh
	}

	var paths []string
	switch {
	case ws.only != "":
		paths = []string{ws.only}
	case m == nil:
		for _, tf := range ws.TestFiles {
			paths = append(paths, tf.Path)
		}
	default:
		dir := filepath.Dir(m.path)
		seen := map[string]bool{}
		for _, pattern := range m.Tests {
			matches, err := doublestar.Glob(os.DirFS(dir), pattern)
			if err != nil {
				return nil, err
			}
			for _, rel := range matches {
				if full := filepath.Join(dir, rel); !seen[full] {
					seen[full] = true
					paths = append(paths, full)
				}
			}
		}
	}
	if m != nil {
		fixtures, err := expandFixtures(filepath.Dir(m.path), m.Fixtures)
		if err != nil {
			return nil, err
		}
		out.Fixtures = fixtures
	}

	out.TestFiles = nil
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var tf *TestFile
		if err == nil {
			tf, err = decodeTestFile(path, raw)
		}
		if err != nil {
			tf = &TestFile{Path: path, Err: err}
		}
		out.TestFiles = append(out.TestFiles, tf)
	}
	return &out, checkDuplicateTestIDs(&out)
}

// HasTests reports whether Run would find a test matching pattern.
func (ws *Workspace) HasTests(pattern string) bool {
	tasks, _ := matchTasks(ws, pattern)
	return len(tasks) > 0
}

// Unread is a failed result for each file matching pattern that Reload could
// not read.
func (ws *Workspace) Unread(pattern string) []TestResult {
	var out []TestResult
	for _, tf := range ws.TestFiles {
		stem := ws.TestFileID(tf)
		if tf.Err == nil || !matchRun(pattern, stem, unreadName) {
			continue
		}
		file, _, _, sourcePath := taskSource(ws, runTask{tf: tf})
		out = append(out, TestResult{
			Name: stem + "/" + unreadName, File: file, sourcePath: sourcePath,
			Error: strings.ReplaceAll(tf.Err.Error(), tf.Path, file),
		})
	}
	return out
}
