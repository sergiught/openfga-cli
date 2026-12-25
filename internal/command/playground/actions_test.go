package playground

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// onSectionAt opens sec in a w by h window. It builds anew, as copies of a
// model share their lists.
func onSectionAt(t *testing.T, sec section, w, h int, keys ...string) Model {
	t.Helper()
	m := sized(t, playground(t, 150, 42), 150, 42)
	m = sized(t, clickID(t, m, nav(sec)), w, h)
	for _, k := range keys {
		m = press(t, m, k)
	}
	return m
}

// actionStates are the screens whose actions are tried.
func actionStates(t *testing.T, w, h int) map[string]func() Model {
	t.Helper()
	states := map[string]func() Model{}
	add := func(sec section, keys ...string) {
		states[fmt.Sprint(sectionNames[sec], " ", keys, " ", w, "x", h)] = func() Model {
			return withWork(t, onSectionAt(t, sec, w, h), keys...)
		}
	}
	for sec := range section(len(sectionNames)) {
		add(sec)
	}
	add(secModel, "e")
	add(secModel, "v")
	add(secTuples, "v")
	return states
}

// withWork gives the screen a model with its source and a logged request, so
// that every action has something to act on, then presses keys.
func withWork(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	m = feed(t, m, modelLoadedMsg{modelID: "model-1", graph: sampleModelGraph(t, "gdrive"), dsl: sampleDSL(t, "gdrive")})
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry())
	for _, k := range keys {
		m = press(t, m, k)
	}
	return m
}

func paletteRow(m Model, title string) (paletteCmd, bool) {
	for _, c := range m.paletteCommands() {
		if c.title == title {
			return c, true
		}
	}
	return paletteCmd{}, false
}

// inHelp is whether ? names key: on a row of the section's list, or among the
// keys of the optimizer and the editor.
func inHelp(m Model, key string) bool {
	if m.section == secModel && slices.Contains([]string{"ctrl+s", "esc", "space", "w"}, key) {
		return true
	}
	if key == "tab" && m.narrowList() {
		return true
	}
	help := ansi.Strip(m.helpBody())
	for _, a := range actionsOf(m.section) {
		if a.help[1] != "" && (a.key == key || slices.Contains(strings.Fields(a.help[0]), key)) {
			return strings.Contains(help, a.help[1][:min(12, len(a.help[1]))]) // long rows wrap
		}
	}
	return false
}

func TestEveryActionIsInThePaletteAndTheHelp(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for name, state := range actionStates(t, size[0], size[1]) {
			m := state()
			for _, a := range m.actions() {
				if a.key == "" {
					continue
				}
				assert.NotEmpty(t, a.name, "%s: %q has no palette name", name, a.key)
				_, ok := paletteRow(m, a.name)
				assert.True(t, ok, "%s: no palette row %q", name, a.name)
				assert.True(t, inHelp(m, a.key), "%s: ? does not name %q", name, a.key)
			}
		}
	}
}

func TestAnActionDoesTheSameFromItsButtonItsRowAndItsKey(t *testing.T) {
	buttons, rows := 0, 0
	visited := map[string]bool{}
	for name, state := range actionStates(t, 150, 42) {
		first := state()
		if view := seen(first); visited[view] {
			continue
		} else {
			visited[view] = true
		}
		for _, a := range first.actions() {
			if a.key == "" {
				continue
			}
			was := seen(state())
			byKey := state()
			seen(byKey)
			nm, cmd := byKey.Update(key(a.key))
			want := seen(nm.(Model))
			// Nothing to scroll in a short body, and the highlighted profile is
			// the one in use.
			if a.key != "J" && a.key != "K" && a.name != "Switch to the profile" {
				assert.True(t, want != was || cmd != nil, "%s: %q does nothing", name, a.key)
			}

			row, ok := paletteRow(state(), a.name)
			require.True(t, ok, "%s: no palette row %q", name, a.name)
			byRow := state()
			seen(byRow)
			nm, _ = row.run(byRow)
			if got := seen(nm.(Model)); got != want {
				t.Log("KEY\n" + want + "\nROW\n" + got)
			}
			assert.Equal(t, want, seen(nm.(Model)), "%s: the row %q", name, a.name)
			rows++

			byButton := state()
			id := a.button().ID
			if id == "" {
				id = "key:" + a.key
			}
			seen(byButton)
			if _, shown := byButton.sh.Regions().Find(id); !shown {
				continue
			}
			assert.Equal(t, want, seen(clickID(t, byButton, id)), "%s: the press on %q", name, id)
			buttons++
		}
	}
	assert.Greater(t, rows, 40)
	assert.Greater(t, buttons, 20)
}

// Every hint does what its key does, on every section and in the dialogs.
func TestEveryHintRegionSendsItsKey(t *testing.T) {
	var states []func() Model
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for sec := range section(len(sectionNames)) {
			// Built anew for every press: copies of a model share their lists.
			at := func() Model {
				m := sized(t, playground(t, 150, 42), 150, 42)
				return sized(t, clickID(t, m, nav(sec)), size[0], size[1])
			}
			states = append(states, at)
			for _, k := range []string{"a", "d", "/", "m", "H"} {
				states = append(states, func() Model { return press(t, at(), k) })
			}
		}
		for _, k := range []string{"?", "ctrl+k"} {
			states = append(states, func() Model { return press(t, playground(t, size[0], size[1]), k) })
		}
	}
	pressed, changed := 0, 0
	visited := map[string]bool{} // many keys leave the screen as it was
	for _, state := range states {
		first := state()
		if view := seen(first); visited[view] {
			continue
		} else {
			visited[view] = true
		}
		for _, id := range regionIDs(first) {
			tok, ok := strings.CutPrefix(id, "key:")
			if !ok {
				tok, ok = strings.CutPrefix(id, "type:")
			}
			if !ok {
				continue
			}
			before := state()
			shown := seen(before)
			// A hint leaves a query field or a filter before it acts.
			byKey := state()
			seen(byKey) // the frame the click has seen too
			if !strings.HasPrefix(id, "type:") {
				if tok == "/" && byKey.filterTyping() {
					tok = ""
				} else {
					byKey, _ = byKey.leaveTyping()
				}
			}
			if tok != "" {
				byKey = press(t, byKey, tok)
			}
			want := seen(byKey)
			require.Equal(t, want, seen(clickID(t, before, id)), "%s on\n%s", id, shown)
			pressed++
			if want != shown {
				changed++
			}
		}
	}
	assert.Greater(t, pressed, 100)
	assert.Greater(t, changed, 50)
}

func TestTheTitleRowHasItsSectionsButtons(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		for sec, id := range map[section]string{
			secProfiles: "key:a", secStores: "key:a", secModel: "key:e",
			secTuples: "key:a", secAssertions: "key:a", secTestResults: "key:a",
		} {
			m := onSectionAt(t, sec, size[0], size[1])
			wbSeedDocuments(&m)
			assert.Contains(t, regionIDs(m), id, "%s at %v\n%s", sectionNames[sec], size, seen(m))
		}
	}
}

func TestTheDetailCanBeBroughtBackFromACompactList(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {110, 32}} {
		m := onSectionAt(t, secTuples, size[0], size[1], "v")
		assert.Contains(t, seen(m), "v detail", "%v", size)
	}
}

func TestAnotherSectionsRunACheckIsInThePalette(t *testing.T) {
	m := onSectionAt(t, secStores, 110, 32)
	row, ok := paletteRow(m, "Run a check")
	require.True(t, ok)
	nm, _ := row.run(m)
	assert.Equal(t, secQuery, nm.(Model).section)
}

// The keys are the sidebar's while it lies over a form or a field, so only its
// own are named, and they work.
func TestASidebarLyingOverTypingShowsAndWorksItsOwnKeys(t *testing.T) {
	for _, what := range []string{"query", "filter", "editor insert", "editor normal"} {
		m := typing(t, playground(t, 90, 30), what)
		at := m.section
		m = clickID(t, m, "sidebar")
		require.Equal(t, shell.SidebarOver, m.sh.SidebarShown(), what)
		view := seen(m)
		for _, hint := range []string{"↑↓ choose", "↵ open", "esc close"} {
			assert.Contains(t, view, hint, what)
		}

		for _, id := range regionIDs(m) {
			assert.False(t, strings.HasPrefix(id, "type:"), "%s: %s", what, id)
		}

		opened := press(t, m, "enter")
		assert.Equal(t, shell.SidebarClosed, opened.sh.SidebarShown(), what)
		assert.Equal(t, shell.FocusPanel, opened.focus, what)
		assert.Equal(t, at, opened.section, what)

		m = typing(t, playground(t, 90, 30), what)
		m = press(t, clickID(t, m, "sidebar"), "down")
		if strings.HasPrefix(what, "editor") {
			assert.Contains(t, seen(m), "Discard unsaved model edits?", "%s: down must ask before the edit is lost", what)
		} else {
			assert.NotEqual(t, at, m.section, "%s: down", what)
		}
	}
}
