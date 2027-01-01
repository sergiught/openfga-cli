package base

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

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
	kept                   int
	keepErr                error
	onSave                 func() error
}

func (f *fakeSession) Keep() (string, error) {
	f.kept++
	return "/data/playground-kept.db", f.keepErr
}

func (f *fakeSession) Stop() error {
	f.stopped++
	f.dirty = f.dirty || f.dirtyOnStop
	return nil
}
func (f *fakeSession) Dirty() bool { return f.dirty }
func (f *fakeSession) Save() error {
	f.saved++
	if f.onSave != nil {
		return f.onSave()
	}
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
	if strings.Contains(out.String(), "[Y/n]") || !strings.Contains(out.String(), "kept in /data/playground-kept.db") {
		t.Fatalf("out = %q, want no prompt and the kept copy's place", out.String())
	}
	if f.saved != 0 || f.kept != 1 || f.closed != 1 {
		t.Fatalf("saved=%d kept=%d closed=%d, want 0/1/1", f.saved, f.kept, f.closed)
	}
}

// hangup is a terminal that goes away while the question waits: the read ends
// and the signal follows.
type hangup struct{ cancel context.CancelFunc }

func (h hangup) Read([]byte) (int, error) {
	go func() {
		time.Sleep(10 * time.Millisecond)
		h.cancel()
	}()
	return 0, io.EOF
}

func TestPlaygroundQuit_TerminalClosedAtThePromptKeepsACopy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeSession{dirty: true}
	_ = finishSandbox(ctx, f, hangup{cancel}, &bytes.Buffer{}, nil)
	if f.saved != 0 || f.kept != 1 || f.closed != 1 {
		t.Fatalf("saved=%d kept=%d closed=%d, want 0/1/1", f.saved, f.kept, f.closed)
	}
}

func TestPlaygroundKeptNotice(t *testing.T) {
	for path, want := range map[string]string{
		"/d/p-kept.db":      "Your last playground was kept: OPENFGA_PLAYGROUND_DB=/d/p-kept.db ofga playground",
		"/a b/it's-kept.db": `Your last playground was kept: OPENFGA_PLAYGROUND_DB='/a b/it'\''s-kept.db' ofga playground`,
	} {
		if got := keptNotice("linux", path); got != want {
			t.Errorf("keptNotice(%q) = %q, want %q", path, got, want)
		}
	}
	if got := keptNotice("windows", `C:\d\p.db`); got != `Your last playground was kept: $env:OPENFGA_PLAYGROUND_DB='C:\d\p.db'; ofga playground` {
		t.Errorf("windows: %q", got)
	}
}

func TestTheNextPlaygroundSaysWhatWasKeptAndReopensTheStore(t *testing.T) {
	configtest.Isolate(t)
	t.Setenv("TMPDIR", t.TempDir())
	saved := filepath.Join(t.TempDir(), "playground.db")
	t.Setenv("OPENFGA_PLAYGROUND_DB", saved)
	kept := filepath.Join(filepath.Dir(saved), "playground-kept.db")
	if err := os.WriteFile(kept, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saved+".kept", []byte(kept+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []playground.SandboxOptions
	old := runSandboxPlayground
	t.Cleanup(func() { runSandboxPlayground = old })
	runSandboxPlayground = func(_ context.Context, _ *cli.CLI, o playground.SandboxOptions) error {
		got = append(got, o)
		o.StoreOpened("01X", "slack")
		return nil
	}
	c := &Command{cli: &cli.CLI{}}
	said, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = said
	t.Cleanup(func() { os.Stderr = stderr })
	for range 2 {
		if err := c.runSandbox(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	if got[0].Notice != keptToast || got[1].Notice != "" {
		t.Errorf("notices = %q, %q", got[0].Notice, got[1].Notice)
	}
	// Before the program takes the screen, and again once it gives it back.
	out, err := os.ReadFile(said.Name())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), keptNotice(runtime.GOOS, kept)); n != 2 {
		t.Errorf("command printed %d times, want 2:\n%s", n, out)
	}
	if got[0].StoreName != "" || got[1].StoreName != "slack" || got[1].StoreID != "01X" {
		t.Errorf("reopen = %q, then %q %q", got[0].StoreName, got[1].StoreID, got[1].StoreName)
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

// Of an ended run's error, only a partial result is shown beside "canceled".
func TestAnInterruptedPlaygroundSaysWhereChangesItCouldNotKeepAre(t *testing.T) {
	stuck := errors.New("your changes are kept in /tmp/scratch.db")
	for name, f := range map[string]*fakeSession{
		"before the question":  {dirty: true, keepErr: stuck},
		"while the save works": {dirty: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if f.keepErr != nil {
				cancel()
			}
			f.onSave = func() error { cancel(); return stuck }
			var out bytes.Buffer
			err := finishSandbox(ctx, f, strings.NewReader("y\n"), &out, nil)
			var partial *clierr.PartialResult
			if !errors.As(err, &partial) || partial.Error() != stuck.Error() {
				t.Fatalf("err = %v, want a partial result saying where the changes are", err)
			}
			if strings.Contains(out.String(), stuck.Error()) {
				t.Fatalf("out = %q, which says it a second time", out.String())
			}
		})
	}
}

// waitingReader is a terminal nobody types at; asked is closed at the first read.
type waitingReader struct {
	asked chan struct{}
	once  sync.Once
	done  <-chan struct{}
}

func (w *waitingReader) Read([]byte) (int, error) {
	w.once.Do(func() { close(w.asked) })
	<-w.done
	return 0, io.EOF
}

func TestPlaygroundQuit_CtrlCAtThePromptIsNo(t *testing.T) {
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	defer close(done)
	in := &waitingReader{asked: make(chan struct{}), done: done}
	res := make(chan keepChoice, 1)
	// The context does not carry the interrupt: askKeepCtx hears it itself.
	go func() { res <- askKeepCtx(context.Background(), in, io.Discard) }()
	<-in.asked
	if err := self.Signal(os.Interrupt); err != nil {
		t.Skipf("cannot send an interrupt here: %v", err)
	}
	select {
	case got := <-res:
		if got != discardChanges {
			t.Fatalf("choice = %v, want discard", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C did not end the question")
	}
}

func TestThePlaygroundNamesChangesItCouldNotKeep(t *testing.T) {
	configtest.Isolate(t)
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	t.Setenv("OPENFGA_PLAYGROUND_DB", filepath.Join(t.TempDir(), "p.db"))
	// A killed session's folder whose own save directory is gone.
	dir := filepath.Join(root, "ofga-playground-1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone", "a.db")
	seed := func(dir string, files map[string]string) {
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	seed(dir, map[string]string{"owner.lock": "", "dirty": gone + "\n", "playground.db": "x"})
	// And one whose write-ahead log cannot be folded into the database.
	broken := filepath.Join(root, "ofga-playground-2")
	if err := os.Mkdir(broken, 0o700); err != nil {
		t.Fatal(err)
	}
	seed(broken, map[string]string{"owner.lock": "", "dirty": gone + "\n", "playground.db": strings.Repeat("not a database ", 100), "playground.db-wal": "x"})
	old := runSandboxPlayground
	t.Cleanup(func() { runSandboxPlayground = old })
	runSandboxPlayground = func(context.Context, *cli.CLI, playground.SandboxOptions) error { return nil }
	said, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = said
	t.Cleanup(func() { os.Stderr = stderr })
	if err := (&Command{cli: &cli.CLI{}}).runSandbox(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(said.Name())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Could not keep the changes of an earlier playground. They are in\n" +
			filepath.Join(dir, "playground.db") + "\nDelete that folder to stop this message.\n",
		"Could not keep the changes of an earlier playground. Copy this whole folder:\n" +
			broken + "\nDelete that folder to stop this message.\n",
	} {
		if runtime.GOOS != "windows" && !strings.Contains(string(out), want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}
