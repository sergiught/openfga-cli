package playground

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"strings"
)

// themeState is one reproducible playground state, built under whatever theme
// is active when it is called.
type themeState struct {
	name  string
	build func(t *testing.T) Model
}

func themeStates() []themeState {
	var states []themeState
	for i := 1; i <= 9; i++ {
		k := string(rune('0' + i))
		states = append(states, themeState{"section " + k, func(t *testing.T) Model {
			m, _ := newTestModel().Update(key(k))
			return m.(Model)
		}})
	}
	states = append(states,
		themeState{"why tree", func(t *testing.T) Model {
			var m tea.Model
			m, _ = newTestModel().Update(key("6"))
			m, _ = m.Update(queryResultMsg{badge: true, ok: true, vals: [3]string{"user:anne", "viewer", "document:roadmap"}, mode: "check"})
			// "w" starts the expand request; deliver its answer directly.
			m, _ = m.Update(resolutionMsg{root: &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion, Children: []*fga.ResNode{
				{Name: "document:roadmap#owner", Op: fga.ResLeaf, Users: []string{"user:anne"}},
			}}})
			if !m.(Model).showRes {
				t.Fatal("setup: resolution tree is not open")
			}
			return m.(Model)
		}},
		themeState{"query form with values and focus", func(t *testing.T) Model {
			var m tea.Model
			m, _ = newTestModel().Update(key("6"))
			m, _ = m.Update(key("i"))
			for _, r := range "user:anne" {
				m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
			m, _ = m.Update(key("tab"))
			return m.(Model)
		}},
		themeState{"api log detail", func(t *testing.T) Model {
			m, _ := newTestModel().Update(key("9"))
			mm := m.(Model)
			mm.recorder = apilog.NewRecorder(apiLogHistory)
			mm.recorder.Add(sampleEntry())
			mm.refreshAPILogVP()
			return mm
		}},
	)
	return states
}

func TestThemeSwitchMatchesAFreshModel(t *testing.T) {
	configtest.Isolate(t)
	prevTheme := style.Active
	prevMotion := motion.Enable(false)
	t.Cleanup(func() {
		style.Apply(prevTheme)
		motion.Enable(prevMotion)
	})
	wasLight := style.IsLight()
	t.Cleanup(func() { style.SetLight(wasLight) })
	// light is whether the target resolves to its light variant.
	hops := []struct {
		from, to string
		light    bool
	}{
		{"catppuccin", "dracula", false},
		{"dracula", "mono", false},
		{"catppuccin", "catppuccin", true}, // dark to light
		{"catppuccin", "mono", true},
	}
	for _, st := range themeStates() {
		for _, hop := range hops {
			t.Run(fmt.Sprintf("%s %s->%s light=%v", st.name, hop.from, hop.to, hop.light), func(t *testing.T) {
				style.SetLight(false)
				style.SetTheme(hop.from)
				motion.Enable(false)
				m := st.build(t)
				style.SetLight(hop.light)
				m.applyTheme(hop.to)
				motion.Enable(false)
				got := m.sectionBody()

				style.SetTheme(hop.to)
				motion.Enable(false)
				want := st.build(t).sectionBody()
				if got != want {
					t.Errorf("after switching to %s the body differs from a fresh model\n got: %q\nwant: %q", hop.to, got, want)
				}
			})
		}
	}
}

func TestPaletteHidesColourThemesWithoutColour(t *testing.T) {
	themeRows := func(m Model) []string {
		var rows []string
		for _, c := range m.paletteCommands() {
			if strings.HasPrefix(c.title, "Theme: ") {
				rows = append(rows, c.title)
			}
		}
		return rows
	}
	check := func(t *testing.T, m Model) {
		t.Helper()
		for _, r := range themeRows(m) {
			if !strings.HasPrefix(r, "Theme: mono") {
				t.Errorf("colour-off palette offers %q", r)
			}
		}
	}
	t.Run("cli.NoColor", func(t *testing.T) {
		m, _ := themedModel(t)
		m.cli.NoColor = true
		check(t, m)
	})
	t.Run("NO_COLOR", func(t *testing.T) {
		m, _ := themedModel(t)
		t.Setenv("NO_COLOR", "1")
		check(t, m)
	})
	t.Run("TERM=dumb", func(t *testing.T) {
		m, _ := themedModel(t)
		t.Setenv("TERM", "dumb")
		check(t, m)
	})
	t.Run("colour on keeps the themes", func(t *testing.T) {
		m, _ := themedModel(t)
		t.Setenv("NO_COLOR", "")
		t.Setenv("TERM", "xterm-256color")
		if len(themeRows(m)) != len(theme.Names()) {
			t.Errorf("rows = %v", themeRows(m))
		}
	})
}
