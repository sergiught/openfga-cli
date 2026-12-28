package prompt

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/spf13/cobra"
)

// newCmd returns a cobra command whose stdin is the given text and whose
// stderr is captured. Because the stdin is not an *os.File, interactive()
// reports false — exercising the non-TTY path.
func newCmd(stdin string) (*cobra.Command, *bytes.Buffer) {
	cmd := &cobra.Command{}
	cmd.SetIn(strings.NewReader(stdin))
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)
	cmd.SetOut(&errBuf)
	return cmd, &errBuf
}

func TestConfirmForceSkips(t *testing.T) {
	cmd, _ := newCmd("")
	if err := Confirm(cmd, "delete it", true); err != nil {
		t.Errorf("Confirm(force) = %v, want nil", err)
	}
}

func TestConfirmNonInteractiveRefuses(t *testing.T) {
	cmd, _ := newCmd("y\n") // stdin is not a TTY
	err := Confirm(cmd, "delete it", false)
	if err == nil || errors.Is(err, ErrAborted) {
		t.Fatalf("Confirm(non-tty) = %v, want a refuse-without-force error", err)
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("refuse error should mention --force: %v", err)
	}
}

func TestConfirmNameForceSkips(t *testing.T) {
	cmd, _ := newCmd("")
	if err := ConfirmName(cmd, "delete store X", "X", true); err != nil {
		t.Errorf("ConfirmName(force) = %v, want nil", err)
	}
}

func TestConfirmNameNonInteractiveRefuses(t *testing.T) {
	cmd, _ := newCmd("X\n")
	if err := ConfirmName(cmd, "delete store X", "X", false); err == nil {
		t.Error("ConfirmName(non-tty) should refuse without --force")
	}
}

func TestNoInputDisablesPrompts(t *testing.T) {
	cmd, _ := newCmd("")
	cmd.Flags().Bool("no-input", false, "")
	if err := cmd.Flags().Set("no-input", "true"); err != nil {
		t.Fatal(err)
	}
	if interactive(cmd) {
		t.Fatal("--no-input must disable prompting")
	}
	if got, err := Ask(cmd, "value", "default"); got != "default" || err != nil {
		t.Fatalf("Ask() = %q, %v, want default under --no-input", got, err)
	}
}

func TestNeedsForceEnvelope(t *testing.T) {
	env := clierr.NewEnvelope(ErrNeedsForce).Error
	if env.Code != clierr.KindConfirmationRequired || !strings.Contains(env.Hint, "--force") {
		t.Errorf("envelope = %+v", env)
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", ErrNeedsForce), ErrNeedsForce) {
		t.Error("errors.Is identity lost")
	}
	if clierr.Code(ErrNeedsForce) != 1 {
		t.Errorf("Code = %d, want 1", clierr.Code(ErrNeedsForce))
	}
}

func TestReadSecretCtrlCExits130(t *testing.T) {
	_, err := readSecret(strings.NewReader("ab\x03"))
	if clierr.Code(err) != clierr.CodeCanceled || err.Error() != "canceled" {
		t.Fatalf("err = %v code %d, want canceled/%d", err, clierr.Code(err), clierr.CodeCanceled)
	}
}

func TestReadSecret(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
		err            error
	}{
		{"enter CR", "abc\r", "abc", nil},
		{"enter LF", "abc\n", "abc", nil},
		{"backspace over multibyte rune", "a\u00e9\x7f\r", "a", nil},
		{"backspace 0x08", "ab\b\r", "a", nil},
		{"backspace on empty", "\x7f\x7fa\r", "a", nil},
		{"ctrl+u clears all", "abc def\x15x\r", "x", nil},
		{"ctrl+w deletes last word", "abc def\x17x\r", "abc x", nil},
		{"ctrl+w without space clears", "abc\x17x\r", "x", nil},
		{"arrow key skipped", "ab\x1b[Acd\r", "abcd", nil},
		{"SS3 arrow skipped", "ab\x1bOBcd\r", "abcd", nil},
		{"parameterised sequence skipped", "a\x1b[1;5Cb\r", "ab", nil},
		{"ctrl+c cancels", "ab\x03", "", errInterrupted},
		{"ctrl+c after esc cancels", "ab\x1b\x03\r", "", errInterrupted},
		{"ctrl+c inside a sequence cancels", "ab\x1b[1;\x03A\r", "", errInterrupted},
		{"lone esc keeps next byte", "a\x1bxb\r", "axb", nil},
		{"ctrl+d on empty aborts", "\x04", "", ErrAborted},
		{"ctrl+d after input ignored", "ab\x04\r", "ab", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readSecret(strings.NewReader(tc.in))
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("readSecret(%q) = %q, %v; want %q, %v", tc.in, got, err, tc.want, tc.err)
			}
		})
	}
}

// Esc, or a sequence that is cut short, must not swallow the control key after it.
func TestReadSecretControlKeysWorkAfterEsc(t *testing.T) {
	for c := range byte(0x80) {
		if c >= 0x20 && c != 0x7f {
			continue
		}
		for _, typed := range []string{"", "ab cd"} {
			rest := string(rune(c)) + "x\r"
			want, wantErr := readSecret(strings.NewReader(typed + rest))
			for _, esc := range []string{"\x1b", "\x1b[", "\x1bO", "\x1b[1;5"} {
				got, err := readSecret(strings.NewReader(typed + esc + rest))
				if got != want || !errors.Is(err, wantErr) {
					t.Errorf("%q then key %#02x: got %q, %v; want %q, %v", typed+esc, c, got, err, want, wantErr)
				}
			}
		}
	}
}
