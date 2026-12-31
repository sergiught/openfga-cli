package base

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/command/playground"
	"github.com/sergiught/openfga-cli/internal/sandbox"
	"github.com/sergiught/openfga-cli/internal/style"
)

// Seams so tests can tell which TUI a command launches without starting one.
var (
	runRealPlayground    = playground.Run
	runSandboxPlayground = playground.RunSandbox
)

// launchPlayground opens the sandbox for `ofga playground` and the real-profile
// TUI for bare `ofga`.
func (c *Command) launchPlayground(cmd *cobra.Command) error {
	defer style.ShowHidden()()
	if cmd.Name() != "playground" {
		return playgroundCanceled(cmd.Context(), runRealPlayground(cmd.Context(), c.cli))
	}
	reset, _ := cmd.Flags().GetBool("reset")
	return c.runSandbox(cmd.Context(), reset)
}

func (c *Command) runSandbox(ctx context.Context, reset bool) error {
	path, err := sandbox.DefaultPath()
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(os.Stderr, "Starting playground…")
	for _, left := range sandbox.RemoveDead(os.TempDir()) {
		where := "They are in"
		if left.Folder {
			where = "Copy this whole folder:"
		}
		_, _ = fmt.Fprintf(os.Stderr, "Could not keep the changes of an earlier playground. %s\n%s\nDelete that folder to stop this message.\n", where, left.Path)
	}
	sess, err := sandbox.Start(ctx, sandbox.Options{SavedPath: path, Reset: reset})
	if err != nil {
		return err
	}
	opts := playground.SandboxOptions{Endpoint: sess.Endpoint(), Workspaces: sess.Workspaces()}
	kept := sandbox.TakeKept(path)
	sayKept := func() {
		for _, p := range kept {
			_, _ = fmt.Fprintln(os.Stderr, keptNotice(runtime.GOOS, p))
		}
	}
	sayKept()
	if len(kept) > 0 {
		opts.Notice = keptToast
	}
	if !reset {
		opts.StoreID, opts.StoreName = sandbox.LastStore(path)
	}
	var openID, openName string
	opts.StoreOpened = func(id, name string) { openID, openName = id, name }
	// A signal (SIGHUP included, handled in main) cancels ctx and stops the
	// TUI, so finishSandbox still runs and removes the scratch copy.
	runErr := runSandboxPlayground(ctx, c.cli, opts)
	sayKept()
	if openName != "" {
		// Only a convenience: a note that cannot be written costs nothing else.
		_ = sandbox.SetLastStore(path, openID, openName)
	}
	return finishSandbox(ctx, sess, os.Stdin, os.Stderr, runErr)
}

// errCanceled is the whole message of an interrupted playground.
var errCanceled = errors.New("canceled")

// playgroundCanceled maps a cancelled ctx to one exit error: 130 and the message
// "canceled", whatever the TUI returned (the library's "program was killed" text, or nil when it quit cleanly).
func playgroundCanceled(ctx context.Context, err error) error {
	if ctx.Err() == nil {
		return err
	}
	return clierr.WithCode(clierr.CodeCanceled, errCanceled)
}

// sandboxSession is the part of sandbox.Session the quit step needs.
type sandboxSession interface {
	Stop() error
	Dirty() bool
	Save() error
	Keep() (string, error)
	Close() error
}

// keptToast is the notice inside the program: a toast cuts a long path short,
// so the command itself is printed around the program.
const keptToast = "Your last playground was kept. Quit to see how to open it."

// keptNotice tells how to open a copy that was kept with nobody to ask.
func keptNotice(goos, path string) string {
	open := "OPENFGA_PLAYGROUND_DB=" + shellQuote(path) + " ofga playground"
	if goos == "windows" {
		open = "$env:OPENFGA_PLAYGROUND_DB='" + strings.ReplaceAll(path, "'", "''") + "'; ofga playground"
	}
	return "Your last playground was kept: " + open
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

func shellQuote(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// finishSandbox runs after the TUI returns: stop the server, prompt when the
// session changed, save or discard, and always Close. A run ended by a signal
// has nobody to ask (a closed terminal, a kill), so its changes are kept as a
// copy instead. It returns runErr joined with any stop/save/close failure.
func finishSandbox(ctx context.Context, s sandboxSession, in io.Reader, out io.Writer, runErr error) error {
	// Drain in-flight requests first, so a write the TUI fired just before
	// quitting is counted by Dirty instead of landing after it.
	stopErr := s.Stop()
	var saveErr error
	if s.Dirty() {
		choice := keepCopy
		if ctx.Err() == nil {
			choice = askKeepCtx(ctx, in, out)
		}
		switch choice {
		case saveChanges:
			saveErr = s.Save()
		case keepCopy:
			var path string
			if path, saveErr = s.Keep(); saveErr == nil {
				// The terminal may be gone; the next start says it again.
				_, _ = fmt.Fprintln(out, "Your playground changes were kept in "+path)
			}
		}
		if saveErr != nil && ctx.Err() != nil {
			// After a signal the program itself only says "canceled".
			_, _ = fmt.Fprintln(out, saveErr)
		}
	}
	return errors.Join(playgroundCanceled(ctx, runErr), stopErr, saveErr, s.Close())
}

type keepChoice int

const (
	discardChanges keepChoice = iota
	saveChanges
	keepCopy
)

// hangupGrace is how long an ended input waits for the signal that explains it:
// closing a terminal can end the read before the signal arrives.
const hangupGrace = 200 * time.Millisecond

// askKeepCtx asks, and gives up when ctx is cancelled. Ctrl+C means "no", even
// when ctx does not carry SIGINT; any other cancellation keeps a copy.
func askKeepCtx(ctx context.Context, in io.Reader, out io.Writer) keepChoice {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	r := &endReader{r: in}
	res := make(chan bool, 1)
	go func() { res <- askKeep(r, out) }()
	select {
	case yes := <-res:
		if yes {
			return saveChanges
		}
		if !r.ended.Load() {
			return discardChanges
		}
		select {
		case <-ctx.Done():
		case <-time.After(hangupGrace):
			return discardChanges
		}
	case <-interrupt:
		_, _ = fmt.Fprintln(out)
		return discardChanges
	case <-ctx.Done():
		_, _ = fmt.Fprintln(out)
	}
	// Ctrl+C cancels ctx too, and either may be seen first.
	select {
	case <-interrupt:
		return discardChanges
	case <-time.After(50 * time.Millisecond):
		return keepCopy
	}
}

// endReader records that its input ended or failed.
type endReader struct {
	r     io.Reader
	ended atomic.Bool
}

func (e *endReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil {
		e.ended.Store(true)
	}
	return n, err
}

// askKeep asks whether to keep the playground changes. Enter, y and yes mean
// yes; n, no and EOF mean no. An unrecognised answer is asked again, so a typo
// never discards work; after three in a row it counts as no (the previous save
// stays untouched).
func askKeep(in io.Reader, out io.Writer) bool {
	r := bufio.NewReader(in)
	for range 3 {
		_, _ = fmt.Fprint(out, "Keep your playground changes? [Y/n] ")
		line, err := r.ReadString('\n')
		if err != nil && line == "" {
			_, _ = fmt.Fprintln(out)
			return false
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "", "y", "yes":
			return true
		case "n", "no":
			return false
		}
		_, _ = fmt.Fprintln(out, "Please answer y or n.")
	}
	return false
}
