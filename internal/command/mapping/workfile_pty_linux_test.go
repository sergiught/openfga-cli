package mapping

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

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

// ctrl+c at the keep question answers nothing: the file stays and the command
// ends as interrupted, also over the exit code the run already had.
func TestInterruptedKeepPromptKeepsFile(t *testing.T) {
	// A drift dry run that finds differences ends with an error of its own.
	for _, name := range []string{"backfill", "drift"} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			state := filepath.Join(t.TempDir(), "w.db")
			master, tty := openPTY(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			errw := &cancelAt{text: "[y/N]: ", cancel: cancel}
			root := New(fs.cli()).Command()
			root.SetOut(io.Discard)
			root.SetErr(errw)
			root.SetIn(tty)
			root.SetArgs(append([]string{name}, stateArgs(t, driftMapping, state, "--dry-run")...))
			root.SilenceUsage, root.SilenceErrors = true, true
			done := make(chan error, 1)
			go func() { done <- root.ExecuteContext(ctx) }()
			var err error
			select {
			case err = <-done:
			case <-time.After(10 * time.Second):
				_, _ = master.WriteString("n\n") // let the read end
				t.Fatalf("still asking after the cancel; then returned %v", <-done)
			}
			if clierr.Code(err) != clierr.CodeCanceled {
				t.Errorf("err = %v (code %d), want code %d", err, clierr.Code(err), clierr.CodeCanceled)
			}
			if !exists(state) {
				t.Error("the work file was deleted")
			}
			if stderr := ansi.Strip(errw.buf.String()); !strings.Contains(stderr, "work file kept at "+state) {
				t.Errorf("no kept line:\n%s", stderr)
			}
		})
	}
}

// cancelAt is a command's stderr that cancels the run once text is written.
type cancelAt struct {
	buf    bytes.Buffer
	text   string
	cancel context.CancelFunc
}

func (c *cancelAt) Write(p []byte) (int, error) {
	n, err := c.buf.Write(p)
	if strings.Contains(c.buf.String(), c.text) {
		c.cancel()
	}
	return n, err
}
