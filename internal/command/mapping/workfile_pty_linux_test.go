package mapping

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestInteractiveKeepPrompt(t *testing.T) {
	for _, tc := range []struct {
		name, answers string
		args          []string
		keep          bool
	}{
		{"keep after a dry run", "y\n", []string{"--dry-run"}, true},
		{"empty answer deletes", "\n", []string{"--dry-run"}, false},
		{"ctrl+d deletes", "\x04", []string{"--dry-run"}, false},
		{"declined write then keep", "n\ny\n", nil, true},
		{"declined write then delete", "n\n\n", nil, false},
	} {
		for _, name := range []string{"backfill", "drift"} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				configtest.Isolate(t)
				fs := newFakeStore(t)
				useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
				state := filepath.Join(t.TempDir(), "w.db")
				master, tty := openPTY(t)
				if _, err := master.WriteString(tc.answers + "\n"); err != nil {
					t.Fatal(err)
				}
				_, stderr, _ := runSnapshotCmd(t, fs.cli(), tty, name, stateArgs(t, driftMapping, state, tc.args...)...)
				question := fmt.Sprintf("Keep the work file at %s to reuse? [y/N]: ", state)
				if name == "drift" {
					question = fmt.Sprintf("Keep the work file at %s so the next drift check reads only what changed? [y/N]: ", state)
				}
				if strings.Count(stderr, question) != 1 {
					t.Errorf("want the keep question once:\n%s", stderr)
				}
				if tc.args == nil && strings.Index(stderr, question) < strings.Index(stderr, "[y/N]") {
					t.Errorf("the keep question came before the write question:\n%s", stderr)
				}
				if exists(state) != tc.keep {
					t.Errorf("file exists = %v, want %v", exists(state), tc.keep)
				}
				if fs.writeCount() != 0 {
					t.Errorf("writes = %v", fs.writes)
				}
			})
		}
	}
}

// Ctrl-C at the keep question is not a "no": the run ends as canceled, and its
// file stays, as one of a finished run.
func TestInterruptAtKeepPromptKeepsTheFile(t *testing.T) {
	for _, name := range []string{"backfill", "drift"} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			state := filepath.Join(t.TempDir(), "w.db")
			args := stateArgs(t, driftMapping, state, "--dry-run")
			master, tty := openPTY(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			root := New(fs.cli()).Command()
			errb := &syncBuffer{}
			root.SetOut(io.Discard)
			root.SetErr(errb)
			root.SetIn(tty)
			root.SetArgs(append([]string{name}, args...))
			root.SilenceUsage, root.SilenceErrors = true, true
			go func() {
				for ctx.Err() == nil && !strings.Contains(errb.String(), "Keep the work file") {
					time.Sleep(time.Millisecond)
				}
				cancel()
				// Lets the read that the cancel leaves behind end.
				_, _ = master.WriteString("\n")
			}()
			if err := root.ExecuteContext(ctx); clierr.Code(err) != clierr.CodeCanceled {
				t.Errorf("code = %d err = %v, want %d", clierr.Code(err), err, clierr.CodeCanceled)
			}
			if !exists(state) || !strings.Contains(errb.String(), "work file kept at "+state) {
				t.Fatalf("file exists = %v, want it kept and named:\n%s", exists(state), errb.String())
			}
			if name == "drift" {
				if _, stderr, err := jsonDrift(t, fs.cli(), args...); strings.Contains(stderr, "unfinished") {
					t.Errorf("the next run takes the file for an unfinished run's: %v\n%s", err, stderr)
				}
			}
		})
	}
}
