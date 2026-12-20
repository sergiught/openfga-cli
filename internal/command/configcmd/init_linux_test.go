package configcmd

import (
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"charm.land/log/v2"
	"golang.org/x/sys/unix"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// With stdin a terminal but stdout not, init asks plain line prompts. Ctrl+d
// at one of them must stop init without writing a profile.
func TestInitLinePromptEOFWritesNothing(t *testing.T) {
	configtest.Isolate(t)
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
	tty, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("open pts: %v", err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	// One answer for the URL prompt, then ctrl+d at the token prompt.
	if _, err := master.WriteString("https://api.example\n"); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(500*time.Millisecond, func() { _, _ = master.WriteString("\x04") })

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := cli.New(log.New(io.Discard), cfg, "test")
	cmd := NewInit(c)
	cmd.SetArgs([]string{"prod"})
	cmd.SetIn(tty)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err == nil {
		t.Fatal("init succeeded after ctrl+d, want an error")
	}
	if _, err := os.Stat(cfg.Path()); !os.IsNotExist(err) {
		t.Fatalf("config written after an aborted prompt: stat err = %v", err)
	}
}
