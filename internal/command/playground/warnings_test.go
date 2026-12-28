package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestClientWarningIsDrawnAsAToast(t *testing.T) {
	configtest.Isolate(t)
	t.Cleanup(client.HoldWarnings())
	m := sizedModel(t, 120, 40)
	client.Warn("warning: sending credentials over plaintext http to fga.invalid")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view := ansi.Strip(next.(Model).View().Content)
	if !strings.Contains(view, "Sending credentials") || strings.Contains(view, "warning:") {
		t.Fatalf("no toast for the warning:\n%s", view)
	}
}
