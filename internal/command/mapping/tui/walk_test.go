package tui

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// walked is one screen, Mappings' or its start screen's, as the walk sees it.
type walked struct {
	render func() string
	gone   func() bool // the screen has been left for another
	// mode is all that the frame's own regions, the rail, the header and
	// the command bar, go by.
	mode    func() string
	regions func() hit.Map
	click   func(x, y int) tea.Cmd
	key     func(id, k string) tea.Cmd // what the key behind region id does
}

func walkedWs(h *wsHarness) walked {
	return walked{
		render: h.w.View,
		gone:   func() bool { return false },
		mode: func() string {
			_, st := h.w.dialog()
			typing, filtering := false, false
			if _, top := h.w.shown(); top != nil {
				typing, filtering = top.Typing(), top.FilterTyping()
			}
			return fmt.Sprint(h.w.active, h.w.focus, h.w.help, h.w.pal != nil, h.w.over, h.w.covered(), st != nil,
				typing, filtering)
		},
		regions: func() hit.Map { return h.w.sh.Regions() },
		click: func(x, y int) tea.Cmd {
			h.w.guard = hit.Repeat{}
			return h.w.Update(leftClick(x, y))
		},
		key: func(id, k string) tea.Cmd {
			var kept tea.Cmd
			// A button of the heading is for the pane, wherever the keys were.
			if strings.HasPrefix(id, titleRegion) {
				h.w.focus = shell.FocusPanel
			}
			// A press keeps what is typed in a filter before it acts.
			if _, st := h.w.shown(); h.w.pal == nil && st.FilterTyping() && leavesFilter(strings.Replace(id, titleRegion, "key:", 1)) {
				kept = h.w.Update(wsKey("enter"))
			}
			// Typed into a field, ? would be a letter of it.
			if k == "?" && !h.w.help {
				h.w.openHelp()
				return kept
			}
			return tea.Batch(kept, h.w.Update(hintKey(k)))
		},
	}
}

func walkedStart(h *startHarness) walked {
	return walked{
		render:  h.s.View,
		gone:    func() bool { return h.s.chosen != nil },
		mode:    func() string { return "start" },
		regions: func() hit.Map { return h.s.sh.Regions() },
		click: func(x, y int) tea.Cmd {
			h.s.guard = hit.Repeat{}
			return h.s.Update(leftClick(x, y))
		},
		key: func(_, k string) tea.Cmd {
			if k == "?" && !h.s.help {
				h.s.help = true
				return nil
			}
			return h.s.Update(hintKey(k))
		},
	}
}

var (
	// A build of its own has a folder of its own, and a test run its own time.
	walkEntry  = regexp.MustCompile(`(?m)(^|[\s│┃])\d{3}/`)
	walkDir    = regexp.MustCompile(`\b\d{3,}(/|\b)`)
	walkMarker = regexp.MustCompile(`\x1b\[\d{4,}`)
)

// seen is a frame as a person reads it, less what differs between two runs.
func seen(view string) string {
	// The browser lists the test's own folders, more of them for each build.
	v := walkEntry.ReplaceAllString(plain(view), "$1    ")
	return tookRe.ReplaceAllString(walkDir.ReplaceAllString(v, "N$1"), "(T)$2 ")
}

// look draws the screen, checks that it has no marker, the window's rows and
// none wider than it, and returns what a person reads.
func (s walked) look(t *testing.T, size [2]int, name string) string {
	t.Helper()
	view := s.render()
	assert.NotRegexp(t, walkMarker, view, "%s at %v: a marker is left", name, size)
	lines := strings.Split(view, "\n")
	assert.Len(t, lines, size[1], "%s at %v:\n%s", name, size, plain(view))
	for i, l := range lines {
		assert.LessOrEqualf(t, ansi.StringWidth(l), size[0], "%s at %v: row %d", name, size, i)
	}
	return seen(view)
}

// inert are the regions that rightly do nothing, by state and ID; "*" is every
// state.
var inert = func() map[string]string {
	why := map[string]string{}
	add := func(reason, id string, states ...string) {
		for _, state := range states {
			why[state+" "+id] = reason
		}
	}
	why["* crumb:file"] = "it names the open file, and no section is about that"
	const shown = "its section is the one shown"
	add(shown, "nav:0", "rules", "rule", "tuples", "tuple", "trigger", "filtered", "deleted", "preview toggled",
		"pushed path picker", "pushed empty tuple list", "pushed variable list", "pushed empty variable list",
		"pushed variable form", "pushed filter list", "pushed filter form",
		"pushed iterator hub", "pushed iterator hub without an iterator", "pushed iterator form", "pushed event pick", "pushed event paste",
		"pushed event file", "pushed rule spoke", "pushed action pick", "pushed empty rules hub")
	add(shown, "nav:1", "check")
	add(shown, "nav:2", "tests", "pushed empty test list", "pushed test editor", "pushed test name form",
		"pushed expected tuple form")
	add(shown, "nav:3", "apply", "apply paste", "apply events", "apply planned")
	add("the cursor is on it, and an event has nothing to open", "row:apply:0", "apply", "apply events", "apply planned")
	add("the filter is being typed already", "key:/", "filtering", "filter open", "picker filter open", "start filtering")
	add("a heading is no choice", "row:start:0", "start start", "start filtering")
	// The blank row before a group, and the group's name.
	add("a heading is no choice", "row:start:3", "start start", "start filtering")
	add("a heading is no choice", "row:start:4", "start start", "start filtering")
	return why
}()

// walk presses every region of the screen open builds, each on a fresh one. A
// press must show or send something, and a region that stands for a key must do
// what the key does.
func walk(t *testing.T, done *sync.Map, size [2]int, name string, open func(t *testing.T) walked) {
	t.Helper()
	first := open(t)
	before := first.look(t, size, name)
	m := first.regions()
	for _, id := range m.IDs() {
		of := name
		if id == "sidebar" || id == "bar" || strings.HasPrefix(id, "nav:") || strings.HasPrefix(id, "crumb:") {
			of = first.mode()
		}
		if _, ok := done.LoadOrStore(of+" "+id, true); ok {
			continue
		}
		r, ok := m.Find(id)
		if !ok {
			continue
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		// What lies over a region takes its middle.
		if at, _ := m.Press(x, y); at.ID != id {
			x, y = r.X, r.Y
		}
		pressed := open(t)
		pressed.render()
		cmd := pressed.click(x, y)
		after := pressed.look(t, size, name+" after "+id)
		if _, ok := inert[name+" "+id]; !ok {
			if _, ok = inert["* "+id]; !ok {
				assert.Falsef(t, cmd == nil && after == before && !pressed.gone(), "%s at %v: a press on %q does nothing\n%s", name, size, id, before)
			}
		}
		k, ok := strings.CutPrefix(id, "key:")
		if !ok {
			k, ok = strings.CutPrefix(id, "type:")
		}
		if !ok {
			k, ok = strings.CutPrefix(id, titleRegion)
		}
		// The filter's field is no hint: it only starts the typing.
		if !ok || k == "/" {
			continue
		}
		typed := open(t)
		typed.render()
		cmd2 := typed.key(id, k)
		assert.Equalf(t, seen(typed.render()), after, "%s at %v: %q and its key differ", name, size, id)
		assert.Equalf(t, cmd2 == nil, cmd == nil, "%s at %v: %q and its key send differently", name, size, id)
	}
}

var walkSizes = [][2]int{{80, 24}, {150, 42}, {60, 16}, {110, 30}, {70, 24}}

// kinds runs walkAll at every size in colour, then at 80×24 in mono and with
// glyphs off, which change no region. One size after another: what is pressed
// at one is not pressed again at the next.
func kinds(t *testing.T, walkAll func(t *testing.T, size [2]int)) {
	t.Helper()
	configtest.Isolate(t)
	run := func(kind string, sizes [][2]int) {
		for _, size := range sizes {
			t.Run(fmt.Sprintf("%s %dx%d", kind, size[0], size[1]), func(t *testing.T) { walkAll(t, size) })
		}
	}
	run("colour", walkSizes)
	prev, mode := style.Active, icons.Current()
	t.Cleanup(func() { style.Apply(prev); icons.Apply(mode) })
	style.Apply(theme.Mono())
	run("mono", walkSizes[:1])
	style.Apply(prev)
	icons.Apply(icons.ModeOff)
	run("glyphs off", walkSizes[:1])
}

// walkStates are the workspace's screens, each brought up at a size.
func walkStates(t *testing.T) map[string]func(t *testing.T, size [2]int) *wsHarness {
	t.Helper()
	states := map[string]func(t *testing.T, size [2]int) *wsHarness{}
	loaded := func(name, src string, open func(*wsHarness)) {
		states[name] = func(t *testing.T, size [2]int) *wsHarness {
			h := applyWs(t, src, &fakeStore{})
			h.resize(size[0], size[1])
			open(h)
			h.cmds = nil
			return h
		}
	}
	for name, open := range places {
		loaded(name, twoRules, open)
	}
	for name, open := range forms {
		loaded(name, twoRules, open)
	}
	for name, open := range map[string]func(*wsHarness){
		"help":            func(h *wsHarness) { h.press("?") },
		"palette":         func(h *wsHarness) { h.press("ctrl+k") },
		"sidebar":         func(h *wsHarness) { h.press("esc") },
		"preview toggled": func(h *wsHarness) { h.press("v") },
		"filtering":       func(h *wsHarness) { h.press("/"); h.typeText("removed") },
		"filter open":     func(h *wsHarness) { h.press("/") },
		"filtered":        func(h *wsHarness) { h.press("/"); h.typeText("removed"); h.press("enter") },
		"delete":          func(h *wsHarness) { h.press("d") },
		"deleted":         func(h *wsHarness) { h.press("d", "y") },
		"quit unsaved":    func(h *wsHarness) { h.press("d", "y", "q", "q") },
		"model dialog":    func(h *wsHarness) { h.press("m") },
	} {
		loaded(name, twoRules, open)
	}
	events := added(1) + added(2)
	loaded("apply paste", teamRules, func(h *wsHarness) { h.press("4", "v") })
	loaded("apply events", teamRules, func(h *wsHarness) { h.press("4"); h.pasteEvents(events) })
	loaded("apply planned", teamRules, func(h *wsHarness) { h.press("4"); h.pasteEvents(events); h.planned() })
	loaded("apply question", teamRules, func(h *wsHarness) {
		h.press("4")
		h.pasteEvents(events)
		h.planned()
		h.press("a")
		h.run()
	})

	// Every component, pushed on the pane it belongs to.
	for _, c := range componentCases(t) {
		// The states above are these, and the recipes are the forms again.
		// Nor the ones with the regions of another in this list.
		if strings.HasPrefix(c.name, "recipe ") || strings.HasSuffix(c.name, "confirmation") ||
			slices.Contains([]string{"tuple list", "tuple form", "trigger form", "rules hub", "test list",
				"empty variable list", "empty filter list", "fork event pick",
				"iterator hub with a long source"}, c.name) {
			continue
		}
		states["pushed "+c.name] = func(t *testing.T, size [2]int) *wsHarness {
			h := newWsHarness(t, opened{path: filepath.Join(t.TempDir(), "mapping.yaml"), doc: c.doc()}, Options{})
			h.resize(size[0], size[1])
			h.w.sess.Index = c.ix
			p := paneRules
			if strings.Contains(c.name, "test") || strings.Contains(c.name, "expected") {
				h.press("3")
				p = paneTests
			}
			h.w.pushOn(p, c.open(h.w.sess))
			h.cmds = nil
			return h
		}
	}
	picker := states["pushed path picker"]
	states["picker filter open"] = func(t *testing.T, size [2]int) *wsHarness {
		h := picker(t, size)
		h.press("/")
		h.cmds = nil
		return h
	}
	for name, open := range map[string]func(*wsHarness) component{
		"quit prompt":   func(h *wsHarness) component { return newQuitPrompt(h.w.sess, "mapping.yaml") },
		"save conflict": func(h *wsHarness) component { return newSaveConflict(h.w.sess, "mapping.yaml", false) },
		"name file":     func(h *wsHarness) component { return newNameFile(h.w.sess, h.t.TempDir()) },
		"file browser": func(h *wsHarness) component {
			dir := h.t.TempDir()
			writeFile(h.t, filepath.Join(dir, "a.fga"), "model\n")
			writeFile(h.t, filepath.Join(dir, "b.fga"), "model\n")
			return newFileBrowse(h.w.sess, "Choose a model file", dir, []string{".fga"})
		},
	} {
		loaded("overlay "+name, twoRules, func(h *wsHarness) {
			h.w.openOverlay(newStack(h.w.sess, open(h)), nil)
		})
	}
	return states
}

func TestEveryRegionOfMappingsAnswers(t *testing.T) {
	racetest.SkipSweep(t)
	states := walkStates(t)
	var done sync.Map
	kinds(t, func(t *testing.T, size [2]int) {
		for name, open := range states {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				walk(t, &done, size, name, func(t *testing.T) walked { return walkedWs(open(t, size)) })
			})
		}
	})
}

func TestEveryRegionOfTheStartScreenAnswers(t *testing.T) {
	files := map[string]string{"a.yaml": twoRules, "b.yaml": twoRules}
	states := map[string]func(*startHarness){
		"start":     func(*startHarness) {},
		"help":      func(h *startHarness) { h.press("?") },
		"filtering": func(h *startHarness) { h.press("/") },
		"filtered":  func(h *startHarness) { h.press("/", "a", "enter") },
		"browse":    func(h *startHarness) { h.press("o") },
		"new name":  func(h *startHarness) { h.press("end", "enter") },
	}
	var done sync.Map
	kinds(t, func(t *testing.T, size [2]int) {
		for name, drive := range states {
			t.Run("start "+name, func(t *testing.T) {
				t.Parallel()
				walk(t, &done, size, "start "+name, func(t *testing.T) walked {
					h := newStartHarness(t, files)
					h.s.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					drive(h)
					return walkedStart(h)
				})
			})
		}
	})
}

// What a key on screen does, the palette offers too, and ? explains.
func TestEveryActionOfEveryStateIsInThePaletteAndHelp(t *testing.T) {
	configtest.Isolate(t)
	for name, open := range walkStates(t) {
		h := open(t, [2]int{150, 42})
		h.w.View()
		if !h.w.canOpenPalette() {
			continue
		}
		onScreen := h.w.sh.Regions().IDs()
		// esc to the sidebar has its row in "open or close the sidebar".
		toSidebar := slices.Contains(h.w.keys(), "esc sidebar")
		h.w.openHelp()
		help := plain(h.w.helpBody(200, 1000))
		h.press("esc")
		h.w.View()
		h.press("ctrl+k")
		values := h.paletteValues()
		for _, id := range onScreen {
			k, ok := strings.CutPrefix(strings.Replace(id, titleRegion, "key:", 1), "key:")
			if ok && k != "tab" && k != "/" && k != "?" && (k != "esc" || !toSidebar) && k != "q" { // q is ctrl+c's row
				assert.Contains(t, values, "key:"+k, "%s: on screen and not in the palette", name)
			}
		}
		for _, v := range values {
			if k, ok := strings.CutPrefix(v, "key:"); ok {
				assert.True(t, strings.Contains(help, k) || strings.Contains(help, shortcut(k)), "%s: %s is in the palette and not in ?", name, k)
			}
		}
	}
}
