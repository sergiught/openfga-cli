package shell

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A description too long for its column goes on beside its key, not under it.
func TestKeyTableWrapsBesideTheKey(t *testing.T) {
	rows := [][2]string{{"ctrl+k", "command palette"}, {"?", "toggle this help and go on"}}
	for _, tc := range []struct {
		name  string
		width int
		want  string
	}{
		{"room", 60, "ctrl+k  command palette\n?       toggle this help and go on"},
		{"wrapped", 24, "ctrl+k  command palette\n?       toggle this help\n        and go on"},
		{"no room for a second column", 16, "ctrl+k  command palette\n?       toggle this help and go on"},
		{"no width yet", 0, "ctrl+k  command palette\n?       toggle this help and go on"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ansi.Strip(KeyTable(rows, tc.width)); got != tc.want {
				t.Errorf("KeyTable(%d):\n%s\nwant:\n%s", tc.width, got, tc.want)
			}
		})
	}
}
