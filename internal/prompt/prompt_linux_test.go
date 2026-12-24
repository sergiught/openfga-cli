package prompt

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	"github.com/sergiught/openfga-cli/internal/clierr"
)

// openPTY returns a pseudo-terminal pair so a test can give a command a real
// terminal on stdin, the one case the strings.Reader helper cannot cover.
func openPTY(t *testing.T) (master, tty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Skipf("unlockpt: %v", err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Skipf("ptsname: %v", err)
	}
	tty, err = os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("open pts: %v", err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	return master, tty
}

// --no-input (which agent mode sets) must stop the secret prompt even when
// stdin is a terminal, as it does for every other prompt.
func TestNoInputDisablesSecretPromptOnTerminal(t *testing.T) {
	master, tty := openPTY(t)
	if _, err := master.WriteString("s3cret\n"); err != nil {
		t.Fatal(err)
	}
	cmd, errBuf := newCmd("")
	cmd.SetIn(tty)
	cmd.Flags().Bool("no-input", false, "")
	if err := cmd.Flags().Set("no-input", "true"); err != nil {
		t.Fatal(err)
	}
	if got, err := AskSecret(cmd, "API token"); got != "" || err != nil {
		t.Fatalf("AskSecret() = %q, %v, want no prompt under --no-input", got, err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("prompted under --no-input: %q", errBuf.String())
	}
}

func ttyCmd(t *testing.T, ctx context.Context) (*cobra.Command, *os.File) {
	t.Helper()
	master, tty := openPTY(t)
	cmd, _ := newCmd("")
	cmd.SetIn(tty)
	cmd.SetContext(ctx)
	return cmd, master
}

func TestAskReturnsAbortedOnEOF(t *testing.T) {
	cmd, master := ttyCmd(t, context.Background())
	if _, err := master.WriteString("\x04"); err != nil { // ctrl+d on an empty line
		t.Fatal(err)
	}
	got, err := Ask(cmd, "Store ID", "default")
	if !errors.Is(err, ErrAborted) || got != "" {
		t.Fatalf("Ask() = %q, %v; want \"\", ErrAborted (not the default)", got, err)
	}
}

// cancelled prompts stop at once with the interrupted code, and an answer typed
// afterwards, or together with the cancel, does not count.
func TestConfirmStopsWhenCancelled(t *testing.T) {
	assertStopsWhenCancelled(t, "y\n", func(cmd *cobra.Command) error {
		return Confirm(cmd, "delete tuple?", false)
	})
}

func TestConfirmNameStopsWhenCancelled(t *testing.T) {
	assertStopsWhenCancelled(t, "prod\n", func(cmd *cobra.Command) error {
		return ConfirmName(cmd, "delete store prod", "prod", false)
	})
}

func TestAskStopsWhenCancelled(t *testing.T) {
	assertStopsWhenCancelled(t, "y\n", func(cmd *cobra.Command) error {
		got, err := Ask(cmd, "Store ID", "default")
		if got != "" {
			t.Errorf("Ask() = %q, want no value", got)
		}
		return err
	})
}

func TestAskSecretStopsWhenCancelled(t *testing.T) {
	assertStopsWhenCancelled(t, "y\r", func(cmd *cobra.Command) error {
		_, err := AskSecret(cmd, "API token")
		return err
	})
}

func assertStopsWhenCancelled(t *testing.T, answer string, ask func(*cobra.Command) error) {
	t.Helper()
	check := func(t *testing.T, err error, errOut string) {
		t.Helper()
		if clierr.Code(err) != clierr.CodeCanceled {
			t.Errorf("err = %v (code %d), want code %d", err, clierr.Code(err), clierr.CodeCanceled)
		}
		if !strings.HasSuffix(errOut, "\n") {
			t.Errorf("stderr = %q, want it to end on a new line", errOut)
		}
	}
	run := func(t *testing.T, ctx context.Context, typed string) {
		t.Helper()
		master, tty := openPTY(t)
		cmd, errBuf := newCmd("")
		cmd.SetIn(tty)
		cmd.SetContext(ctx)
		if _, err := master.WriteString(typed); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- ask(cmd) }()
		select {
		case err := <-done:
			check(t, err, errBuf.String())
		case <-time.After(time.Second):
			_, _ = master.WriteString(answer) // let the read end
			t.Fatalf("still waiting a second after the cancel; then returned %v", <-done)
		}
		if _, err := master.WriteString(answer); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("while waiting", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(50*time.Millisecond, cancel)
		run(t, ctx, "")
	})
	t.Run("answer already typed", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		run(t, ctx, answer)
	})
}

func TestAskSecretReadsLineAndAbortsOnCtrlD(t *testing.T) {
	cmd, master := ttyCmd(t, context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = master.WriteString("s3cret\r")
	}()
	got, err := AskSecret(cmd, "API token")
	if err != nil || got != "s3cret" {
		t.Fatalf("AskSecret() = %q, %v; want s3cret", got, err)
	}

	cmd, master = ttyCmd(t, context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		_, _ = master.WriteString("\x04")
	}()
	if _, err := AskSecret(cmd, "API token"); !errors.Is(err, ErrAborted) {
		t.Fatalf("ctrl+d: err = %v, want ErrAborted", err)
	}
}
