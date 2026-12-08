package mapping

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
)

// keptLine is the hint a failed run of command name ends with, for a run that
// was given args from stateArgs(..., "--force").
func keptLine(name string, args []string) string {
	state := args[4]
	return "work file kept at " + state + "; to continue: mappings " + name + " " + args[0] + " --force --provider fake --state " + state + " --resume"
}

// stateArgs is one command's arguments with its mapping file and a work file path.
func stateArgs(t *testing.T, mapping, state string, extra ...string) []string {
	t.Helper()
	args := []string{writeFile(t, t.TempDir(), "m.yaml", mapping), "--provider", "fake", "--state", state}
	return append(args, extra...)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestWorkFileDeletedAfterAForcedRun(t *testing.T) {
	for _, name := range []string{"backfill"} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			state := filepath.Join(t.TempDir(), "w.db")
			_, stderr, err := runSnapshotCmd(t, fs.cli(), nil, name, stateArgs(t, driftMapping, state, "--force")...)
			if err != nil {
				t.Fatalf("err = %v\n%s", err, stderr)
			}
			if fs.writeCount() == 0 {
				t.Fatal("nothing was written")
			}
			if exists(state) {
				t.Errorf("the work file is still there")
			}
			if strings.Contains(stderr, "work file kept") {
				t.Errorf("stderr:\n%s", stderr)
			}
		})
	}
}

func TestKeepStateKeepsIt(t *testing.T) {
	for _, name := range []string{"backfill"} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			state := filepath.Join(t.TempDir(), "w.db")
			_, stderr, err := runSnapshotCmd(t, fs.cli(), nil, name, stateArgs(t, driftMapping, state, "--force", "--keep-state")...)
			if err != nil {
				t.Fatalf("err = %v\n%s", err, stderr)
			}
			info, serr := os.Stat(state)
			if serr != nil {
				t.Fatalf("the work file is gone: %v", serr)
			}
			if info.Mode().Perm() != 0o600 {
				t.Errorf("mode = %v, want 0600", info.Mode().Perm())
			}
		})
	}
}

func TestFailureKeepsTheFileAndHints(t *testing.T) {
	for _, name := range []string{"backfill"} {
		t.Run(name+" write failure", func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			fs.failWrite = `{"code":"validation_error","message":"type not found"}`
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			state := filepath.Join(t.TempDir(), "w.db")
			args := stateArgs(t, driftMapping, state, "--force")
			_, stderr, err := runSnapshotCmd(t, fs.cli(), nil, name, args...)
			if err == nil {
				t.Fatal("want a write failure")
			}
			if !exists(state) {
				t.Fatal("the work file was deleted")
			}
			if strings.Count(stderr, keptLine(name, args)) != 1 {
				t.Errorf("want the hint once:\n%s", stderr)
			}
		})
		t.Run(name+" cancelled", func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1"),
				hook: func(snapshot.Request) error { cancel(); return ctx.Err() }})
			state := filepath.Join(t.TempDir(), "w.db")
			root := New(fs.cli()).Command()
			var out, errb bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&errb)
			args := stateArgs(t, driftMapping, state, "--force")
			root.SetArgs(append([]string{name}, args...))
			root.SilenceUsage, root.SilenceErrors = true, true
			if err := root.ExecuteContext(ctx); err == nil {
				t.Fatal("want an error")
			}
			if !exists(state) {
				t.Fatal("the work file was deleted")
			}
			if got := ansi.Strip(errb.String()); strings.Count(got, keptLine(name, args)) != 1 {
				t.Errorf("want the hint once:\n%s", got)
			}
		})
	}
}

func TestFailureUnderMachineOutputPutsTheHintInTheError(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	fs.failWrite = `{"code":"validation_error","message":"type not found"}`
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	state := filepath.Join(t.TempDir(), "w.db")
	c := fs.cli()
	c.JSON = true
	args := stateArgs(t, driftMapping, state, "--force")
	_, stderr, err := runBackfill(t, c, nil, args...)
	if err == nil || !exists(state) {
		t.Fatalf("err = %v, file exists = %v", err, exists(state))
	}
	if stderr != "" {
		t.Errorf("stderr is for the error envelope alone:\n%s", stderr)
	}
	if hint := clierr.NewEnvelope(err).Error.Hint; !strings.Contains(hint, keptLine("backfill", args)) {
		t.Errorf("hint = %q", hint)
	}
}

// A provider whose Save fails stands for a work file that cannot be written.
func TestUnwritableWorkFileFailsBeforeWriting(t *testing.T) {
	for _, name := range []string{"backfill"} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1"),
				hook: func(req snapshot.Request) error {
					return req.Save(snapshot.Unit{Key: "x"}, []map[string]any{{"type": "snapshot.not.a.type"}}, true)
				}})
			state := filepath.Join(t.TempDir(), "w.db")
			args := stateArgs(t, driftMapping, state, "--force")
			_, stderr, err := runSnapshotCmd(t, fs.cli(), nil, name, args...)
			if err == nil || !strings.Contains(err.Error(), state) {
				t.Fatalf("err = %v, want it to name %s", err, state)
			}
			if fs.writeCount() != 0 {
				t.Errorf("writes = %v", fs.writes)
			}
			if !strings.Contains(stderr, keptLine(name, args)) {
				t.Errorf("stderr:\n%s", stderr)
			}
		})
	}
}

// A report's list length is the count taken when the diff was made: a work file
// that fails afterwards must not turn into an empty list.
func TestCountedLenNeverAsksTheFile(t *testing.T) {
	f, err := workfile.Create(filepath.Join(t.TempDir(), "w.db"), workfile.Meta{Command: "backfill"})
	if err != nil {
		t.Fatal(err)
	}
	l := counted{f.Desired(), 3}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if l.Len() != 3 {
		t.Errorf("Len = %d, want 3", l.Len())
	}
	err = l.Each(func(language.Tuple) error { return nil })
	if err == nil || !strings.Contains(err.Error(), f.Path()) {
		t.Errorf("Each err = %v, want one naming %s", err, f.Path())
	}
}

func TestEndpointOf(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"http://localhost:8080/", "http://localhost:8080"},
		{"https://user:secret@example.com/fga", "https://example.com/fga"},
		{"https://example.com/fga/?key=secret#part", "https://example.com/fga"},
	} {
		if got := endpointOf(tt.in); got != tt.want {
			t.Errorf("endpointOf(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	got := endpointOf("://bad url")
	if len(got) != 64 || strings.Contains(got, "bad") {
		t.Errorf("endpointOf of an unparsable value = %q, want a 64-character hash", got)
	}
}
