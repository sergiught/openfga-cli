package base

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/command/playground"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestAskKeep(t *testing.T) {
	for in, want := range map[string]bool{
		"\n": true, "": false, "y\n": true, "Y\n": true, " yes \n": true, "YES\n": true,
		"n\n": false, "no\n": false, "maybe\ny\n": true, "maybe\nno\n": false,
		"a\nb\nc\ny\n": false, "maybe\n": false, "y": true,
	} {
		var out bytes.Buffer
		if got := askKeep(strings.NewReader(in), &out); got != want {
			t.Fatalf("askKeep(%q) = %v, want %v", in, got, want)
		}
		if !strings.Contains(out.String(), "Keep your playground changes? [Y/n]") {
			t.Fatalf("%q does not contain %q", out.String(), "Keep your playground changes? [Y/n]")
		}
	}
}

type fakeSession struct {
	dirty bool
	// dirtyOnStop simulates a write that commits while Stop drains requests.
	dirtyOnStop            bool
	stopped, saved, closed int
	path                   string
	closeErr               error
}

func (f *fakeSession) Stop() error {
	f.stopped++
	f.dirty = f.dirty || f.dirtyOnStop
	return nil
}
func (f *fakeSession) Dirty() bool { return f.dirty }
func (f *fakeSession) Save() error {
	f.saved++
	return os.WriteFile(f.path, []byte("new"), 0o600)
}
func (f *fakeSession) Close() error { f.closed++; return f.closeErr }

func TestPlaygroundQuit_NoPromptWhenClean(t *testing.T) {
	configtest.Isolate(t)
	f := &fakeSession{}
	var out bytes.Buffer
	if err := finishSandbox(context.Background(), f, strings.NewReader("y\n"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if len(out.String()) != 0 {
		t.Fatalf("got %v, want empty", out.String())
	}
	if f.saved != 0 {
		t.Fatalf("got %v, want 0", f.saved)
	}
	if f.closed != 1 {
		t.Fatalf("got %v, want %v", f.closed, 1)
	}
}

func TestPlaygroundQuit_NoKeepsOldSave(t *testing.T) {
	configtest.Isolate(t)
	path := filepath.Join(t.TempDir(), "playground.db")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"n\n", ""} {
		f := &fakeSession{dirty: true, path: path}
		if err := finishSandbox(context.Background(), f, strings.NewReader(in), &bytes.Buffer{}, nil); err != nil {
			t.Fatal(err)
		}
		if f.saved != 0 {
			t.Fatalf("got %v, want 0", f.saved)
		}
		if f.closed != 1 {
			t.Fatalf("got %v, want %v", f.closed, 1)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b); got != "old" {
			t.Fatalf("got %v, want %v", got, "old")
		}
	}
}

func TestPlaygroundQuit_YesSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	f := &fakeSession{dirty: true, path: path}
	if err := finishSandbox(context.Background(), f, strings.NewReader("\n"), &bytes.Buffer{}, nil); err != nil {
		t.Fatal(err)
	}
	if f.saved != 1 {
		t.Fatalf("got %v, want %v", f.saved, 1)
	}
	if f.closed != 1 {
		t.Fatalf("got %v, want %v", f.closed, 1)
	}
}

func TestRootStillOpensRealProfile(t *testing.T) {
	configtest.Isolate(t)
	// The sandbox branch starts a real session: keep its files in the test's own folders.
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("OPENFGA_PLAYGROUND_DB", filepath.Join(t.TempDir(), "playground.db"))
	var real, sb int
	oldR, oldS := runRealPlayground, runSandboxPlayground
	t.Cleanup(func() { runRealPlayground, runSandboxPlayground = oldR, oldS })
	runRealPlayground = func(context.Context, *cli.CLI) error { real++; return nil }
	runSandboxPlayground = func(context.Context, *cli.CLI, playground.SandboxOptions) error { sb++; return nil }

	c := &Command{cli: &cli.CLI{}}
	root := &cobra.Command{Use: "ofga"}
	root.SetContext(context.Background())
	if err := c.launchPlayground(root); err != nil {
		t.Fatal(err)
	}
	if real != 1 {
		t.Fatalf("got %v, want %v", real, 1)
	}
	if sb != 0 {
		t.Fatalf("got %v, want 0", sb)
	}

	pg := c.playgroundCmd()
	pg.SetContext(context.Background())
	if err := c.launchPlayground(pg); err != nil {
		t.Fatal(err)
	}
	if real != 1 {
		t.Fatalf("got %v, want %v", real, 1)
	}
	if sb != 1 {
		t.Fatalf("got %v, want %v", sb, 1)
	}
}

func TestPlaygroundQuit_TUIErrorStillPromptsAndCloses(t *testing.T) {
	configtest.Isolate(t)
	path := filepath.Join(t.TempDir(), "playground.db")
	f := &fakeSession{dirty: true, path: path}
	runErr := errors.New("tui crashed")
	var out bytes.Buffer
	err := finishSandbox(context.Background(), f, strings.NewReader("y\n"), &out, runErr)
	if !errors.Is(err, runErr) {
		t.Fatalf("error = %v, want %v", err, runErr)
	}
	if len(out.String()) == 0 {
		t.Fatal("dirty session must be prompted even when the TUI failed")
	}
	if f.saved != 1 {
		t.Fatalf("got %v, want %v", f.saved, 1)
	}
	if f.closed != 1 {
		t.Fatalf("got %v, want %v", f.closed, 1)
	}
}

func TestPlaygroundQuit_SaveErrorStillCloses(t *testing.T) {
	configtest.Isolate(t)
	f := &fakeSession{dirty: true, path: filepath.Join(t.TempDir(), "missing", "playground.db")}
	err := finishSandbox(context.Background(), f, strings.NewReader("y\n"), &bytes.Buffer{}, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if f.saved != 1 {
		t.Fatalf("got %v, want %v", f.saved, 1)
	}
	if f.closed != 1 {
		t.Fatalf("got %v, want %v", f.closed, 1)
	}
}

func TestPlaygroundQuit_WriteDrainedByStopIsPrompted(t *testing.T) {
	configtest.Isolate(t)
	f := &fakeSession{dirtyOnStop: true, path: filepath.Join(t.TempDir(), "p.db")}
	var out bytes.Buffer
	if err := finishSandbox(context.Background(), f, strings.NewReader("y\n"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if f.stopped != 1 || f.saved != 1 || f.closed != 1 {
		t.Fatalf("stopped=%d saved=%d closed=%d, want 1/1/1", f.stopped, f.saved, f.closed)
	}
	if !strings.Contains(out.String(), "Keep your playground changes?") {
		t.Fatalf("no prompt for a write that landed during Stop: %q", out.String())
	}
}

func TestPlaygroundQuit_CancelledContextSkipsPrompt(t *testing.T) {
	configtest.Isolate(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeSession{dirty: true, path: filepath.Join(t.TempDir(), "p.db")}
	var out bytes.Buffer
	// The reader would answer yes; a cancelled context must not read it.
	if err := finishSandbox(ctx, f, strings.NewReader("y\n"), &out, nil); clierr.Code(err) != 130 || err.Error() != "canceled" {
		t.Fatalf("err = %v, want canceled (130)", err)
	}
	if out.Len() != 0 {
		t.Fatalf("prompted after cancellation: %q", out.String())
	}
	if f.saved != 0 || f.closed != 1 {
		t.Fatalf("saved=%d closed=%d, want 0/1", f.saved, f.closed)
	}
}

func TestPlaygroundExitCodeBySignal(t *testing.T) {
	// SIGINT, SIGTERM and SIGHUP all cancel the same context, so they share
	// one exit path: 130 and the message "canceled".
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Whatever the TUI returned (library text, or nil) collapses to one error.
	for _, in := range []error{nil, errors.New("program was killed: context canceled")} {
		err := playgroundCanceled(ctx, in)
		if got := clierr.Code(err); got != 130 {
			t.Errorf("code = %d, want 130", got)
		}
		if err.Error() != "canceled" {
			t.Errorf("message = %q, want %q", err.Error(), "canceled")
		}
	}
	if err := playgroundCanceled(context.Background(), nil); err != nil {
		t.Errorf("uncancelled ctx: err = %v, want nil", err)
	}
}

func TestPlaygroundNonTTYMessageOmitsUnusedFlag(t *testing.T) {
	t.Setenv("CLAUDECODE", "")
	t.Setenv("OPENFGA_AGENT_MODE", "0")
	run := func(args ...string) string {
		t.Helper()
		root := New(cli.New(log.New(io.Discard), config.New(), "test")).Command()
		root.SetArgs(append([]string{"playground"}, args...))
		root.SetIn(strings.NewReader(""))
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		err := root.Execute()
		if err == nil {
			t.Fatal("playground ran without a terminal")
		}
		return err.Error()
	}
	if msg := run(); strings.Contains(msg, "--no-input") {
		t.Errorf("message names an unused flag: %q", msg)
	}
	if msg := run("--no-input"); !strings.Contains(msg, "--no-input") {
		t.Errorf("message omits the passed flag: %q", msg)
	}
}

func TestAnInterruptedPlaygroundStillReportsAFailedStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := finishSandbox(ctx, &fakeSession{closeErr: errors.New("disk full")}, strings.NewReader(""), &bytes.Buffer{}, errors.New("program was killed"))
	if got := clierr.Code(err); got != 130 {
		t.Errorf("code = %d, want 130", got)
	}
	if err == nil || !strings.Contains(err.Error(), "canceled") || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("err = %v, want both the interruption and the failure", err)
	}
}
