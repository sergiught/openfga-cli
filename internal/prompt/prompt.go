// Package prompt provides consistent confirmation gates for destructive
// commands: interactive y/N (or type-to-confirm) on a terminal, and a required
// --force flag when running non-interactively so scripts fail safe.
package prompt

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/spf13/cobra"
)

// ErrAborted is returned when the user declines a confirmation.
var ErrAborted = errors.New("aborted")

// errInterrupted is ctrl+c typed at a raw-mode prompt. Raw mode clears ISIG, so
// no SIGINT arrives; it carries the same exit code as a signal cancel.
var errInterrupted = clierr.WithCode(clierr.CodeCanceled, errors.New("canceled"))

// ErrNeedsForce is returned when a confirmation cannot be asked (no TTY) and
// --force was not given.
var ErrNeedsForce = clierr.WithKind(clierr.KindConfirmationRequired,
	clierr.WithHint("pass --force to skip the prompt",
		errors.New("refusing to proceed without confirmation; pass --force to skip the prompt")))

// interactive reports whether cmd's stdin is a terminal we can prompt on.
func interactive(cmd *cobra.Command) bool {
	if noInput, err := cmd.Flags().GetBool("no-input"); err == nil && noInput {
		return false
	}
	f, ok := cmd.InOrStdin().(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

// Confirm gates a destructive action with a y/N question. force (from --force)
// approves it unconditionally. Otherwise it prompts on a TTY (defaulting to
// no); with no TTY and no --force it refuses so piped/CI runs fail safe.
func Confirm(cmd *cobra.Command, question string, force bool) error {
	if force {
		return nil
	}
	if !interactive(cmd) {
		return ErrNeedsForce
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s [y/N]: ", question)
	switch readLine(cmd) {
	case "y", "yes":
		return nil
	default:
		return ErrAborted
	}
}

// ConfirmName gates a severe action (e.g. deleting a store and all its data)
// behind typing the resource's exact name. force skips it; a non-TTY without
// --force refuses.
func ConfirmName(cmd *cobra.Command, action, expected string, force bool) error {
	if force {
		return nil
	}
	if !interactive(cmd) {
		return ErrNeedsForce
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s\n  type %q to confirm: ", action, expected)
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if strings.TrimSpace(line) == expected {
		return nil
	}
	return ErrAborted
}

func readLine(cmd *cobra.Command) string {
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line))
}

// readCtx runs read in a goroutine and returns its result, or ErrAborted as
// soon as ctx is cancelled (ctrl+c, SIGINT, SIGTERM, SIGHUP). The read
// goroutine is left behind on cancel, which is fine: the process is exiting.
func readCtx(ctx context.Context, read func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	res := make(chan result, 1)
	go func() {
		s, err := read()
		res <- result{s, err}
	}()
	select {
	case r := <-res:
		return r.s, r.err
	case <-ctx.Done():
		return "", ErrAborted
	}
}

// ctxOf returns cmd's context, never nil.
func ctxOf(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// Ask prompts on a TTY for a line of text, showing def as the default. It
// returns def when the user presses enter on an empty line, or immediately (no
// prompt) when stdin is not a terminal — so non-interactive runs use defaults.
// It returns ErrAborted when cmd's context is cancelled or input ends (ctrl+d)
// before a line is read, so the caller stops instead of taking the default.
func Ask(cmd *cobra.Command, question, def string) (string, error) {
	if !interactive(cmd) {
		return def, nil
	}
	if def != "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s [%s]: ", question, def)
	} else {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s: ", question)
	}
	in := bufio.NewReader(cmd.InOrStdin())
	line, err := readCtx(ctxOf(cmd), func() (string, error) { return in.ReadString('\n') })
	if err != nil && line == "" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr())
		return "", ErrAborted
	}
	if v := strings.TrimSpace(line); v != "" {
		return v, nil
	}
	return def, nil
}

// AskSecret prompts on a TTY for a secret without echoing it (via
// raw-mode read), so tokens never appear on screen or in scrollback. It
// returns "" when stdin is not a terminal or under --no-input — non-interactive
// runs should supply secrets via flags or stdin, not this prompt. It returns
// ErrAborted when cmd's context is cancelled or the read fails (ctrl+c, ctrl+d).
func AskSecret(cmd *cobra.Command, question string) (string, error) {
	if !interactive(cmd) {
		return "", nil
	}
	f := cmd.InOrStdin().(*os.File)
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s: ", question)
	// term.ReadPassword spins forever on ctrl+d and cannot be interrupted, so
	// read in raw mode (no echo) ourselves and restore the terminal state here,
	// even when the read goroutine is abandoned on cancel.
	state, err := term.MakeRaw(f.Fd())
	if err != nil {
		return "", ErrAborted
	}
	s, err := readCtx(ctxOf(cmd), func() (string, error) { return readSecret(f) })
	_ = term.Restore(f.Fd(), state)
	_, _ = fmt.Fprintln(cmd.ErrOrStderr())
	if errors.Is(err, errInterrupted) {
		return "", errInterrupted
	}
	if err != nil {
		return "", ErrAborted
	}
	return strings.TrimSpace(s), nil
}

// readSecret reads a line from r (a raw-mode terminal) without echo. Ctrl+c
// and ctrl+d on an empty line, or any read failure, end it with an error.
func readSecret(r io.Reader) (string, error) {
	var buf [1]byte
	var out []byte
	next := func() (byte, error) {
		n, err := r.Read(buf[:])
		if n == 0 {
			if err == nil {
				err = io.EOF
			}
			return 0, err
		}
		return buf[0], nil
	}
	for {
		c, err := next()
		if err != nil {
			return "", err
		}
		switch {
		case c == '\r' || c == '\n':
			return string(out), nil
		case c == 3:
			return "", errInterrupted
		case c == 4 && len(out) == 0:
			return "", ErrAborted
		case c == 0x7f || c == '\b':
			_, size := utf8.DecodeLastRune(out)
			out = out[:len(out)-size]
		case c == 0x15: // ctrl+u
			out = out[:0]
		case c == 0x17: // ctrl+w
			out = bytes.TrimRight(out, " ")
			if i := bytes.LastIndexByte(out, ' '); i >= 0 {
				out = out[:i+1]
			} else {
				out = out[:0]
			}
		case c == 0x1b: // escape sequence: skip it whole
			b, err := next()
			if err != nil {
				return "", err
			}
			if b != '[' && b != 'O' {
				if b >= 0x20 {
					out = append(out, b)
				}
				continue
			}
			for {
				b, err = next()
				if err != nil {
					return "", err
				}
				if b >= 0x40 && b <= 0x7e { // final byte
					break
				}
			}
		case c >= 0x20:
			out = append(out, c)
		}
	}
}
