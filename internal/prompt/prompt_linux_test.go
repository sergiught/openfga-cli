package prompt

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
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

func TestAskReturnsAbortedOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd, _ := ttyCmd(t, ctx) // nothing is ever typed: the read stays open
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := Ask(cmd, "Store ID", "default")
	if !errors.Is(err, ErrAborted) {
		t.Fatalf("err = %v, want ErrAborted", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Ask took %v after cancel, want under 1s", d)
	}
}

func TestAskSecretReturnsAbortedOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd, _ := ttyCmd(t, ctx)
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := AskSecret(cmd, "API token")
	if !errors.Is(err, ErrAborted) {
		t.Fatalf("err = %v, want ErrAborted", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("AskSecret took %v after cancel, want under 1s", d)
	}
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
