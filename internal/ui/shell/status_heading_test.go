package shell

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// A key whose button stands in the heading is not said again below; once a
// narrow heading drops the button, the status row says it.
func TestTheStatusRowLeavesOutWhatTheHeadingShows(t *testing.T) {
	s := headedShell(120)
	s.SetMainActions([]widget.Button{{Label: "Add", Key: "a"}, {Label: "Server filter", Key: "f"}})
	s.SetActions([]Action{{Key: "a", Label: "add"}, {Key: "f", Label: "server"}, {Key: "r", Label: "reload"}})
	s.SetStatus(Status{Keys: []string{"? help"}})
	row := func() string { f := frame(s); return f[len(f)-1] }

	assert.NotContains(t, row(), "a add")
	assert.NotContains(t, row(), "f server")
	assert.Contains(t, row(), "r reload")
	assert.Contains(t, row(), "? help", "nothing is missing, so not \"more\"")

	s.SetSize(32, 30)
	head := pane(s, 2)
	assert.Contains(t, head, "Add")
	assert.NotContains(t, head, "Server filter")
	assert.NotContains(t, row(), "a add")
	assert.Contains(t, row(), "f server")

	// A dialog's keys are its own, whatever the heading behind it offers.
	s.SetSize(120, 30)
	s.SetDialog("Sure?", "body")
	assert.True(t, strings.Contains(row(), "a add"), row())
}

// From the sidebar "↵" opens the section, whatever the heading's button does.
func TestEnterStaysFromTheSidebar(t *testing.T) {
	s := headedShell(120)
	s.SetFocus(FocusSidebar)
	s.SetMainActions([]widget.Button{{Label: "Open", Key: "enter"}})
	s.SetActions([]Action{{Key: "↵", Label: "open"}})
	s.SetStatus(Status{})
	f := frame(s)
	assert.Contains(t, f[len(f)-1], "↵ open")
}

// A menu takes the keys: what the heading behind it offers says nothing about
// them.
func TestAMenusKeysAreItsOwn(t *testing.T) {
	s := headedShell(120)
	s.SetMainActions([]widget.Button{{Label: "Open", Key: "enter"}})
	s.SetActions([]Action{{Key: "↵", Label: "choose"}})
	s.SetStatus(Status{})
	s.SetMenu("menu")
	f := frame(s)
	assert.Contains(t, f[len(f)-1], "↵ choose")
}
