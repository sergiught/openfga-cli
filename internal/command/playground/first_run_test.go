package playground

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

const wantHint = "Sandbox with 7 sample stores. Press 3 to see the model, 6 to ask a question, ? for help."

// hinted is a sandbox of the given size whose stores have just been listed.
func hinted(t *testing.T, w, h int, o SandboxOptions, msg func(Model) tea.Msg) Model {
	t.Helper()
	configtest.Isolate(t)
	cl, _ := openfga.NewClient(sandboxEndpoint)
	o.Endpoint = sandboxEndpoint
	o.Workspaces = map[string]*modeltest.Workspace{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		o.Workspaces[n] = sandboxWS()
	}
	m := newSandboxModel(context.Background(), cli.New(log.New(io.Discard), config.New(), "test"), cl, o)
	require.Empty(t, bootNoticeTexts(m.Init()), "the hint waits for the stores, to count them")
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	tm, _ = tm.Update(msg(tm.(Model)))
	return tm.(Model)
}

func storesCalled(names ...string) func(Model) tea.Msg {
	return func(m Model) tea.Msg {
		msg := storesLoadedMsg{gen: m.storesGen}
		for i, n := range names {
			msg.stores = append(msg.stores, openfga.Store{ID: "s" + itoa(i), Name: n})
		}
		return msg
	}
}

var samples = storesCalled("a", "b", "c", "d", "e", "f", "g")

// chipWords is what the toast chips say, checking that every row of them is on
// the drawn view.
func chipWords(t *testing.T, m Model) string {
	t.Helper()
	view := plainView(m)
	var said []string
	for _, row := range strings.Split(ansi.Strip(m.toasts.View()), "\n") {
		assert.Contains(t, view, strings.TrimRight(row, " "))
		if _, text, ok := strings.Cut(row, "▎"); ok {
			// The icon takes the three columns after the bar.
			said = append(said, strings.Fields(string([]rune(text)[3:]))...)
		}
	}
	return strings.Join(said, " ")
}

func TestFirstRunHintIsSeen(t *testing.T) {
	for _, w := range []int{80, 120, 160, 220} {
		m := hinted(t, w, 40, SandboxOptions{}, samples)
		assert.Len(t, m.toasts.Levels(), 1, "%d columns: one notice", w)
		assert.Equal(t, wantHint, chipWords(t, m), "%d columns", w)

		// Only a key or a click takes it away.
		tm, _ := m.Update(samples(m))
		assert.Len(t, tm.(Model).toasts.Levels(), 1)
		tm, _ = tm.Update(key("down"))
		assert.False(t, tm.(Model).toasts.Active(), "%d columns: a key takes it away, left %q", w, tm.(Model).toasts.View())
		tm, _ = tm.Update(samples(tm.(Model)))
		assert.False(t, tm.(Model).toasts.Active(), "it is said once")
		// Dropping changes the slice the copies share, so this one starts over.
		m = hinted(t, w, 40, SandboxOptions{}, samples)
		tm, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft})
		assert.False(t, tm.(Model).toasts.Active(), "%d columns: a click takes it away, left %q", w, tm.(Model).toasts.View())
	}
}

func TestFirstRunHintCountsTheStoresThereAre(t *testing.T) {
	for want, names := range map[string][]string{
		"Sandbox with 8 stores. Press 3":        {"a", "b", "c", "d", "e", "f", "g", "mine"},
		"Sandbox with 2 sample stores. Press 3": {"a", "b"},
		"Sandbox with 1 store. Press 3":         {"mine"},
		"Sandbox with no stores. Press 3":       {},
	} {
		assert.Contains(t, chipWords(t, hinted(t, 120, 40, SandboxOptions{}, storesCalled(names...))), want)
	}
}

// A kept copy or a damaged database is said with the hint, ahead of it, and
// still said when the stores can't be listed.
func TestFirstRunHintKeepsTheNotice(t *testing.T) {
	o := SandboxOptions{Notice: "Your last playground was kept. Quit to see how to open it."}
	m := hinted(t, 80, 24, o, samples)
	assert.Len(t, m.toasts.Levels(), 1)
	assert.Equal(t, o.Notice+" "+wantHint, chipWords(t, m))

	m = hinted(t, 120, 40, o, func(m Model) tea.Msg { return storesLoadedMsg{gen: m.storesGen, err: errors.New("boom")} })
	assert.Contains(t, spaced(plainView(m)), "Your last playground")
}

// Where the screen is too small to spare the rows, the hint leaves on its own.
func TestFirstRunHintLeavesASmallScreen(t *testing.T) {
	m := hinted(t, 120, 40, SandboxOptions{}, samples)
	assert.Nil(t, m.pushHint("x"), "kept until a key")
	m = hinted(t, 40, 12, SandboxOptions{}, samples)
	assert.NotNil(t, m.pushHint("x"), "expires")
}
