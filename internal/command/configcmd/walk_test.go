package configcmd

import (
	"fmt"
	"regexp"
	"strings"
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
)

// inertRegions are the regions that rightly do nothing, by step and ID.
var inertRegions = map[string]string{
	// Next, on a form that was refused: its errors are on screen already.
	"oauth errors key:ctrl+s": "the fields are still empty, and say so",
	"oauth errors key:enter":  "the field is still empty, and says so",
	"server error key:enter":  "the URL is still wrong, and says so",
}

// The test's folders are numbered anew for each model.
var walkFolder = regexp.MustCompile(`/\d{3}\b`)

// Every region of every step answers a press, and one that stands for a key
// does what the key does. It is pressed at the first size that has it; every
// size is checked for markers, rows and width.
func TestEveryRegionOfTheWizardAnswers(t *testing.T) {
	racetest.SkipSweep(t)
	steps := lookSteps()
	steps = append(steps, lookStep{"asking", func(t *testing.T, w, h int) *wizardModel {
		m := changedReview(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		send(m, key("esc"))
		return m
	}})
	steps = append(steps, lookStep{"asking on welcome", func(t *testing.T, w, h int) *wizardModel {
		m := typedURL(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		send(m, key("esc"))
		return m
	}})

	done := map[string]bool{}
	walk := func(t *testing.T, kind string, w, h int) {
		for _, s := range steps {
			name := fmt.Sprintf("%s %s %dx%d", s.name, kind, w, h)
			configtest.Isolate(t)
			fits := func(m *wizardModel) string {
				view := m.viewString()
				assert.NotRegexp(t, markerRe, view, "%s: a marker is left", name)
				lines := strings.Split(view, "\n")
				assert.Len(t, lines, h, "%s:\n%s", name, ansi.Strip(view))
				for i, l := range lines {
					assert.LessOrEqualf(t, ansi.StringWidth(l), w, "%s: row %d", name, i)
				}
				return walkFolder.ReplaceAllString(ansi.Strip(view), "/N")
			}
			first := s.open(t, w, h)
			before := fits(first)
			regions := first.hits
			for _, id := range regions.IDs() {
				r, ok := regions.Find(id)
				if !ok || done[s.name+" "+id] {
					continue
				}
				done[s.name+" "+id] = true
				x, y := r.X+r.W/2, r.Y+r.H/2
				pressed := s.open(t, w, h)
				pressed.viewString()
				pressed.guard = hit.Repeat{}
				cmd := clickAt(pressed, x, y)
				after := fits(pressed)
				if _, ok := inertRegions[s.name+" "+id]; !ok {
					assert.Falsef(t, cmd == nil && after == before, "%s: a press on %q does nothing\n%s", name, id, before)
				}
				if k, ok := strings.CutPrefix(id, "key:"); ok {
					typed := s.open(t, w, h)
					typed.viewString()
					_, cmd2 := typed.Update(pressKeys[k])
					assert.Equalf(t, fits(typed), after, "%s: %q and its key differ", name, id)
					assert.Equalf(t, cmd2 == nil, cmd == nil, "%s: %q and its key send differently", name, id)
				}
			}
		}
	}

	walk(t, "colour", 80, 24)
	for _, size := range [][2]int{{150, 42}, {110, 30}, {70, 24}, {44, 16}} {
		walk(t, "colour", size[0], size[1])
	}
	prev, mode := style.Active, icons.Current()
	t.Cleanup(func() { style.Apply(prev); icons.Apply(mode) })
	style.Apply(theme.Mono())
	walk(t, "mono", 80, 24)
	style.Apply(prev)
	icons.Apply(icons.ModeOff)
	walk(t, "glyphs off", 80, 24)
}
