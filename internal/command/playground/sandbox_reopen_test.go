package playground

import (
	"context"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func reopenModel(t *testing.T, o SandboxOptions) Model {
	t.Helper()
	configtest.Isolate(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cl, _ := openfga.NewClient(sandboxEndpoint)
	o.Endpoint = sandboxEndpoint
	return newSandboxModel(context.Background(), cli.New(log.New(io.Discard), cfg, "test"), cl, o)
}

func TestSandboxReopensTheStoreThatWasOpen(t *testing.T) {
	stores := []openfga.Store{{ID: "a", Name: "github"}, {ID: "b", Name: "slack"}, {ID: "c", Name: "slack"}}
	for _, c := range []struct{ id, name, want string }{
		{"c", "slack", "c"}, // the saved playground keeps its IDs
		{"old", "slack", "b"},
		{"old", "gone", "a"},
		{"", "", "a"},
	} {
		var opened []string
		m := reopenModel(t, SandboxOptions{
			StoreID: c.id, StoreName: c.name,
			StoreOpened: func(id, name string) { opened = append(opened, id+" "+name) },
		})
		nm, _ := m.Update(storesLoadedMsg{gen: m.storesGen, stores: stores})
		if got := nm.(Model); got.storeID != c.want {
			t.Errorf("%q %q: open = %q, want %q", c.id, c.name, got.storeID, c.want)
		}
		// Enter in Stores, and its detail panel, act on the row of the cursor.
		if it, ok := nm.(Model).storesList.Selected(); !ok || stores[it.Index].ID != c.want {
			t.Errorf("%q %q: the cursor is on %+v, want the open store %q", c.id, c.name, it, c.want)
		}
		if len(opened) != 1 || !strings.HasPrefix(opened[0], c.want+" ") {
			t.Errorf("%q %q: StoreOpened = %q", c.id, c.name, opened)
		}
	}
}

func TestSandboxShowsTheKeptNotice(t *testing.T) {
	const notice = "Your last playground was kept: OPENFGA_PLAYGROUND_DB=/d/k.db ofga playground"
	m := reopenModel(t, SandboxOptions{Notice: notice})
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
	tm, _ = tm.Update(bootNoticeMsg{text: m.bootNotice})
	// The toast wraps: read what stands right of its bar.
	var said []string
	for _, line := range strings.Split(ansi.Strip(tm.(Model).View().Content), "\n") {
		if _, text, ok := strings.Cut(line, "▎"); ok {
			said = append(said, strings.Fields(text)...)
		}
	}
	view := strings.Join(said, " ")
	for _, want := range []string{"Your last playground was kept:", "OPENFGA_PLAYGROUND_DB=/d/k.db", "ofga playground"} {
		if !strings.Contains(view, want) {
			t.Fatalf("no %q on screen:\n%s", want, ansi.Strip(tm.(Model).View().Content))
		}
	}
}
