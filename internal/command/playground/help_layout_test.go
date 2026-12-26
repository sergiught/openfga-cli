package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func helpModel(w, h int, sec section) Model {
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	mm := m.(Model)
	mm.section = sec
	return mm
}

func TestHelpSectionKeysComeFirst(t *testing.T) {
	help := ansi.Strip(helpModel(110, 32, secTuples).helpBody())
	tu, gl := strings.Index(help, "TUPLES"), strings.Index(help, "GLOBAL")
	if tu < 0 || gl < 0 || tu > gl {
		t.Fatalf("TUPLES (%d) must precede GLOBAL (%d):\n%s", tu, gl, help)
	}
}

// The ways around are among the keys, after what the section is for.
func TestHelpStartsWithTheSectionAndKeepsTheWaysAround(t *testing.T) {
	help := unwrapped(inPanelOf(t, secTuples, 110).helpBody())
	if want := "TUPLES A tuple is one fact"; !strings.HasPrefix(help, want) {
		t.Fatalf("the help starts %q, want %q", help, want)
	}
	for _, key := range []string{"1–9", "ctrl+k", "esc / q", "toggle this help"} {
		assert.Contains(t, help, key)
	}
}

func TestHelpTwoColumnsWhenWide(t *testing.T) {
	lines := func(w int) int {
		return strings.Count(ansi.Strip(helpModel(w, 32, secTuples).helpBody()), "\n")
	}
	wide, narrow := lines(120), lines(80)
	if wide >= narrow {
		t.Fatalf("wide help has %d lines, narrow %d; want fewer when wide", wide, narrow)
	}
	if narrow-wide < 4 {
		t.Fatalf("wide help should fold the global rows (wide=%d narrow=%d)", wide, narrow)
	}
}

func TestHelpGlobalWording(t *testing.T) {
	// The keys of the sidebar and those of a pane are listed where they work.
	help := ansi.Strip(helpModel(80, 32, secTuples).helpBody() + inPanelOf(t, secTuples, 80).helpBody())
	for _, w := range []string{"jump to a section", "move between sections", "open the section", "clear the filter, then go back", "quit (from sections)"} {
		if !strings.Contains(help, w) {
			t.Errorf("help lacks %q:\n%s", w, help)
		}
	}
	for _, bad := range []string{"tab bar", "tabs"} {
		if strings.Contains(help, bad) {
			t.Errorf("help still says %q", bad)
		}
	}
}

func TestHelpWheelScrolls(t *testing.T) {
	m := helpModel(80, 14, secModel)
	m.helpOpen = true
	var tm tea.Model = m
	tm, _ = tm.Update(key("?")) // toggles closed
	tm, _ = tm.Update(key("?")) // reopen; renders the dialog
	m = tm.(Model)
	if !m.helpOpen {
		t.Fatal("help should be open")
	}
	got, _ := m.handleWheel(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if gm := got.(Model); !gm.helpOpen || gm.helpScroll <= 0 {
		t.Fatalf("helpScroll = %d (open=%v), want > 0", gm.helpScroll, gm.helpOpen)
	}
}

// The versions stand at the end of the help at every size, and in the sidebar
// where it is open.
func TestVersionsAreReachableAtEverySize(t *testing.T) {
	const cli, server = "ofga v1.2.3", "embedded OpenFGA server v1.23.1"
	for _, size := range [][2]int{{160, 45}, {110, 32}, {80, 24}, {76, 20}, {60, 24}, {40, 10}} {
		m := helpModel(size[0], size[1], secTuples)
		if m.server == "" {
			t.Fatal("the model does not know its embedded server's version")
		}
		m.version, m.server = "v1.2.3", "v1.23.1"
		screen, open := ansi.Strip(m.viewString()), size[0] >= shell.OpenFrom
		if strings.Contains(screen, "v1.2.3") != open || strings.Contains(screen, "v1.23.1") != open {
			t.Errorf("%v: want the versions in an open sidebar only:\n%s", size, screen)
		}
		help := strings.Split(ansi.Strip(m.helpBody()), "\n")
		for i, ln := range help {
			help[i] = strings.TrimRight(ln, " ")
		}
		if help := strings.Join(help, "\n"); !strings.HasSuffix(help, "VERSIONS\n"+cli+"\n"+server) {
			t.Errorf("%v: the help must end with both versions:\n%s", size, help)
		}
	}
}

// In a narrow window a long description goes on in its own column.
func TestHelpDescriptionsWrapInTheirColumn(t *testing.T) {
	m := helpModel(64, 32, secQuery)
	w, _ := m.sh.WideDialogSize()
	_, keys, _ := strings.Cut(ansi.Strip(m.helpBody()), "\n\n") // past the sentences on the section
	lines := strings.Split(keys, "\n")
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("line %q is wider than the %d-column dialog, which would wrap it under its key", l, w)
		}
		if strings.HasPrefix(l, "tab / shift+tab") && !strings.HasPrefix(lines[i+1], strings.Repeat(" ", 10)) {
			t.Errorf("the description of %q goes on as %q, want it in its column", l, lines[i+1])
		}
	}
}

func TestHelpNamesNoKeyTwiceForTheSameThing(t *testing.T) {
	configtest.Isolate(t)
	for name, open := range walkStates(t) {
		front, _ := open(t, 150, 42).helpRows()
		seen := map[[2]string]bool{}
		for _, r := range front {
			assert.False(t, seen[r], "%s: the help has %q twice", name, r)
			seen[r] = true
		}
	}
}
