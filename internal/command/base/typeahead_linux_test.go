package base

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A command that is not a full-screen app must leave the terminal's input
// alone: what is typed or pasted while it runs is the shell's next command.
func TestCommandsLeaveTypeAheadToTheShell(t *testing.T) {
	bin := ofgaBin(t)
	for _, args := range [][]string{{"profiles", "list"}, {"--help"}, {"version"}} {
		t.Run(args[0], func(t *testing.T) {
			screen, tty := openPTY(t)
			const next = "echo next command\n"
			if _, err := screen.WriteString(next); err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(bin, args...)
			cmd.Env = []string{
				"OPENFGA_CONFIG=" + filepath.Join(t.TempDir(), "config.toml"),
				"OPENFGA_AGENT_MODE=0", "TERM=xterm-256color", "HOME=" + t.TempDir(),
			}
			cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}

			if left, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCINQ); err != nil || left != len(next) {
				t.Errorf("%d bytes of the next command are left (err %v), want %d", left, err, len(next))
			}
			if out := readScreen(t, screen); bytes.Contains(out, []byte("\x1b]11;?")) {
				t.Errorf("the command asked the terminal for its background: %q", out)
			}
		})
	}
}

// openPTY returns the two ends of a new pseudo terminal.
func openPTY(t *testing.T) (screen, tty *os.File) {
	t.Helper()
	screen, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo terminals here: %v", err)
	}
	t.Cleanup(func() { _ = screen.Close() })
	fd := int(screen.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	return screen, tty
}

// readScreen returns what was drawn on the terminal so far.
func readScreen(t *testing.T, screen *os.File) []byte {
	t.Helper()
	var out []byte
	buf := make([]byte, 4096)
	for {
		fds := []unix.PollFd{{Fd: int32(screen.Fd()), Events: unix.POLLIN}} //nolint:gosec // a descriptor fits
		if n, err := unix.Poll(fds, int((50 * time.Millisecond).Milliseconds())); err != nil || n == 0 {
			return out
		}
		n, err := screen.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			return out
		}
	}
}
