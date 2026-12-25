package playground

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

// onSectionAt opens sec in a w by h window. It builds anew, as copies of a
// model share their lists. The caller isolates the config.
func onSectionAt(t *testing.T, sec section, w, h int, keys ...string) Model {
	t.Helper()
	m := clickID(t, sized(t, newTestModel().(Model), 150, 42), nav(sec))
	if w != 150 || h != 42 {
		m = sized(t, m, w, h)
	}
	for _, k := range keys {
		m = press(t, m, k)
	}
	return m
}

// actionStates are the screens whose actions are tried.
func actionStates(w, h int) map[string]func(*testing.T) Model {
	states := map[string]func(*testing.T) Model{}
	add := func(sec section, keys ...string) {
		states[fmt.Sprint(sectionNames[sec], " ", keys, " ", w, "x", h)] = func(t *testing.T) Model {
			return withWork(t, onSectionAt(t, sec, w, h), keys...)
		}
	}
	for sec := range section(len(sectionNames)) {
		add(sec)
	}
	add(secModel, "e")
	add(secModel, "e", "i")
	add(secModel, "v")
	add(secTuples, "v")
	at := fmt.Sprint(" ", w, "x", h)
	rewritable := func(keys ...string) func(*testing.T) Model {
		return func(t *testing.T) Model {
			m := onSectionAt(t, secModel, w, h)
			m.modelDSL = referenceDSL(t)
			for _, k := range keys {
				m = press(t, m, k)
			}
			return m
		}
	}
	states["review"+at] = rewritable("o")
	states["review with one accepted"+at] = rewritable("o", "space")
	states["benchmark"+at] = rewritable("B")
	states["resolution tree"+at] = func(t *testing.T) Model {
		return feed(t, withWork(t, onSectionAt(t, secQuery, w, h)), resolutionMsg{})
	}
	for sec := range section(len(sectionNames)) {
		states["empty "+sectionNames[sec]+at] = func(t *testing.T) Model {
			m := onSectionAt(t, sec, w, h)
			for _, msg := range []tea.Msg{storesLoadedMsg{}, modelLoadedMsg{}, tuplesLoadedMsg{}, assertionsLoadedMsg{modelID: "model-1"}} {
				m = feed(t, m, msg)
			}
			return m
		}
		states["loading "+sectionNames[sec]+at] = func(t *testing.T) Model {
			m := withWork(t, onSectionAt(t, sec, w, h))
			m.beginLoad()
			m.markLoading(sec)
			return m
		}
	}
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

// inHelp is whether ? names key on a row of the section's list.
func inHelp(m Model, key string) bool {
	help := ansi.Strip(m.helpBody())
	for _, a := range actionsOf(m.section) {
		if a.help[1] != "" && (a.key == key || slices.Contains(strings.Fields(a.help[0]), key)) {
			words := strings.ReplaceAll(a.help[1], "→", icons.Arrow())
			if strings.Contains(help, words[:min(12, len(words))]) { // long rows wrap
				return true
			}
		}
	}
	return false
}

// palettable is whether a has its own palette row: a second key for the same
// deed leaves the row to the first.
func palettable(m Model, a action) bool {
	return a.name != "" || !slices.ContainsFunc(m.actions(), func(b action) bool { return b.label == a.label && b.name != "" })
}

func TestEveryActionIsInThePaletteAndTheHelp(t *testing.T) {
	configtest.Isolate(t)
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for name, state := range actionStates(size[0], size[1]) {
			m := state(t)
			for _, a := range m.actions() {
				if a.key == "" {
					continue
				}
				assert.True(t, inHelp(m, a.key), "%s: ? does not name %q", name, a.key)
				if !palettable(m, a) {
					continue
				}
				assert.NotEmpty(t, a.name, "%s: %q has no palette name", name, a.key)
				_, ok := paletteRow(m, a.name)
				assert.True(t, ok, "%s: no palette row %q", name, a.name)
			}
		}
	}
}

func TestAnActionDoesTheSameFromItsButtonItsRowAndItsKey(t *testing.T) {
	configtest.Isolate(t)
	var buttons, rows atomic.Int32
	var visited sync.Map
	t.Run("on", func(t *testing.T) {
		for name, state := range actionStates(150, 42) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				first := state(t)
				was := seen(first)
				if _, again := visited.LoadOrStore(was, true); again {
					return
				}
				for _, a := range first.actions() {
					if a.key == "" || !palettable(first, a) {
						continue
					}
					// Its key only leaves insert mode first; the button and the row close.
					if a.name == "Close the editor" && first.editor.Mode() != vimedit.Normal {
						continue
					}
					byKey := state(t)
					seen(byKey)
					nm, cmd := byKey.Update(key(a.key))
					want := seen(nm.(Model))
					// Nothing to scroll in a short body, and the highlighted profile is
					// the one in use.
					if a.key != "J" && a.key != "K" && a.name != "Switch to the profile" {
						assert.True(t, want != was || cmd != nil, "%q does nothing", a.key)
					}

					byRow := state(t)
					seen(byRow)
					row, ok := paletteRow(byRow, a.name)
					require.True(t, ok, "no palette row %q", a.name)
					nm, _ = row.run(byRow)
					assert.Equal(t, want, seen(nm.(Model)), "the row %q", a.name)
					rows.Add(1)

					id := a.button().ID
					if id == "" {
						id = "key:" + a.key
					}
					if _, shown := first.sh.Regions().Find(id); !shown {
						continue
					}
					assert.Equal(t, want, seen(clickID(t, state(t), id)), "the press on %q", id)
					buttons.Add(1)
				}
			})
		}
	})
	assert.Greater(t, rows.Load(), int32(40))
	assert.Greater(t, buttons.Load(), int32(20))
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
	configtest.Isolate(t)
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
	configtest.Isolate(t)
	for _, size := range [][2]int{{150, 42}, {110, 32}} {
		m := onSectionAt(t, secTuples, size[0], size[1], "v")
		assert.Contains(t, seen(m), "v show panel", "%v", size)
	}
}

func TestAnotherSectionsRunACheckIsInThePalette(t *testing.T) {
	configtest.Isolate(t)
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

// writesSent are the requests that would change the server, as they arrive.
func writesSent(t *testing.T) (*openfga.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			mu.Lock()
			got = append(got, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)
	return cl, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

func TestNoWriteRunsWithoutItsQuestion(t *testing.T) {
	configtest.Isolate(t)
	cl, writes := writesSent(t)
	run := func(cmd tea.Cmd) {
		var queue []tea.Msg
		collectCmd(cmd, &queue)
	}
	// What the lists hold, so a writing action has something to act on.
	ready := func(m Model, sec section) Model {
		m.client = cl
		switch sec {
		case secProfiles:
			m.cli.Config.Set("alpha", config.Profile{APIURL: "https://alpha.example"})
			m.populateProfiles()
			m.profilesList.SelectID("alpha")
		case secTestResults:
			wbSeedDocuments(&m)
		}
		return m
	}
	asking := map[string]bool{}
	for sec := range section(len(sectionNames)) {
		for _, a := range actionsOf(sec) {
			if a.danger || a.asks {
				asking[a.name] = true
			}
		}
	}
	require.NotEmpty(t, asking)

	tried := map[string]bool{}
	sent := 0
	for _, state := range actionStates(150, 42) {
		own := state(t).section
		base := func() Model { return ready(state(t), own) }
		for _, a := range base().actions() {
			if !a.danger && !a.asks {
				continue
			}
			tried[a.name] = true
			ways := map[string]func() (tea.Model, tea.Cmd){
				"key": func() (tea.Model, tea.Cmd) { m := base(); seen(m); return m.Update(key(a.key)) },
				"row": func() (tea.Model, tea.Cmd) {
					m := base()
					row, ok := paletteRow(m, a.name)
					require.True(t, ok, a.name)
					return row.run(m)
				},
			}
			m := base()
			seen(m)
			if _, shown := m.sh.Regions().Find(a.button().ID); shown || a.button().ID == "" {
				ways["button"] = func() (tea.Model, tea.Cmd) {
					m := base()
					seen(m)
					if a.button().ID == "" {
						return m.runAction(a)
					}
					return clickID(t, m, a.button().ID), nil
				}
			}
			other := ready(onSectionAt(t, (own+1)%section(len(sectionNames)), 150, 42), own)
			if _, ok := paletteRow(other, a.name); ok {
				ways["row from elsewhere"] = func() (tea.Model, tea.Cmd) {
					row, _ := paletteRow(other, a.name)
					return row.run(other)
				}
			}
			for way, do := range ways {
				before := len(writes())
				nm, cmd := do()
				run(cmd)
				after := nm.(Model)
				assert.True(t, after.confirm != nil || after.opt.dialog, "%s: the %s of %q asks nothing", sectionNames[own], way, a.name)
				require.Len(t, writes(), before, "%s: the %s of %q wrote: %v", sectionNames[own], way, a.name, writes())
				if after.confirm != nil && after.confirm.require == "" {
					_, cmd = after.Update(key("y"))
					run(cmd)
					sent += len(writes()) - before
				}
			}
		}
	}
	assert.Equal(t, asking, tried, "an action that asks was never tried")
	assert.Positive(t, sent, "no yes reached the server, so none sent shows nothing")
}

func TestClosingTheEditorFromInsertModeAsksFirst(t *testing.T) {
	configtest.Isolate(t)
	m := withWork(t, onSectionAt(t, secModel, 150, 42), "e", "i", "z")
	m = clickID(t, m, "do:action:Close the editor")
	assert.Contains(t, seen(m), "Discard unsaved model edits?")
}

func TestOptimizeAndBenchmarkNeedAModel(t *testing.T) {
	configtest.Isolate(t)
	m := onSectionAt(t, secModel, 150, 42)
	m = feed(t, m, modelLoadedMsg{})
	for _, name := range []string{"Optimize model", "Benchmark model"} {
		_, ok := paletteRow(m, name)
		assert.False(t, ok, name)
	}
	view := seen(m)
	assert.NotContains(t, view, "o optimize")
	assert.NotContains(t, view, "B benchmark")
}
