package tui

import (
	"context"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestCtrlZSuspendsMappings(t *testing.T) {
	configtest.Isolate(t)
	dir := t.TempDir()
	for name, path := range map[string]string{"start screen": "", "workspace": filepath.Join(dir, "m.fga.yaml")} {
		a, err := NewApp(context.Background(), Options{Path: path, RecentFile: filepath.Join(dir, "recent")})
		if err != nil {
			t.Fatal(err)
		}
		_, cmd := a.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
		if cmd == nil {
			t.Fatalf("%s: nothing happens", name)
		}
		if _, ok := cmd().(tea.SuspendMsg); !ok {
			t.Errorf("%s: no suspend", name)
		}
	}
}
