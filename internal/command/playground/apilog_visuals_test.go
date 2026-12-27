package playground

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func useTheme(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(func() { style.Apply(theme.Default()) })
	th, _ := theme.GetVariant(name, true)
	style.Apply(th)
}

// fgRun is s as it looks drawn in c.
func fgRun(c color.Color, s string) string {
	return lipgloss.NewStyle().Foreground(c).Render(s)
}

func calls(ms ...float64) []apilog.Entry {
	out := make([]apilog.Entry, len(ms))
	for i, v := range ms {
		out[i] = apilog.Entry{Elapsed: time.Duration(v * float64(time.Millisecond))}
	}
	return out
}

func TestLatencySparkNeedsRoomAndTwoCalls(t *testing.T) {
	many := make([]float64, 100)
	for i := range many {
		many[i] = float64(i * 700)
	}
	for _, entries := range [][]apilog.Entry{nil, calls(5), calls(0, 0), calls(12, 48), calls(many...)} {
		for w := 0; w <= 80; w++ {
			got := latencySpark(entries, w)
			if lipgloss.Width(got) > w {
				t.Fatalf("%d calls at %d: %d wide", len(entries), w, lipgloss.Width(got))
			}
			if (w < 24 || len(entries) < 2) && got != "" {
				t.Fatalf("%d calls at %d: want nothing, got %q", len(entries), w, got)
			}
		}
	}
	if got := ansi.Strip(latencySpark(calls(12, 48), 80)); got != "▃█  median 30ms  max 48ms" {
		t.Errorf("chart = %q", got)
	}
	// The last 40 calls only.
	if got := ansi.Strip(latencySpark(calls(many...), 80)); strings.IndexByte(got, ' ') != 40*len("▁") {
		t.Errorf("want 40 bars: %q", got)
	}
}

func TestLatencySparkMedian(t *testing.T) {
	for _, tc := range []struct {
		ms   []float64
		want string
	}{
		{[]float64{48, 3, 12}, "median 12ms  max 48ms"},
		{[]float64{2, 3, 48, 1}, "median 2.5ms  max 48ms"},
		{[]float64{3, 3}, "median 3.0ms  max 3.0ms"},
	} {
		if got := ansi.Strip(latencySpark(calls(tc.ms...), 60)); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%v: %q, want %q", tc.ms, got, tc.want)
		}
	}
}

func TestLatencySparkSkipsFailedCalls(t *testing.T) {
	entries := calls(12, 30000, 48)
	entries[1].Err = "timeout"
	if got := ansi.Strip(latencySpark(entries, 60)); got != "▃█  median 30ms  max 48ms" {
		t.Errorf("chart = %q", got)
	}
	if got := latencySpark(entries[:2], 60); got != "" {
		t.Errorf("one answered call: %q", got)
	}
}

func TestColorJSONOnlyAddsColour(t *testing.T) {
	useTheme(t, "catppuccin")
	for _, in := range []string{
		`{"a":1,"b":[true,false,null],"c":"x","d":-1.5e+3}`,
		"{\n  \"a\" : \"b\",\n  \"c\"\t:\n\t2\n}",
		"{\"k\ty\": \"v\tw\"}",
		"{\"a\":\"one\ntwo\", \"b\": 3}",
		`{"a":"cut in the mid`,
		`{"a":"cut after a backslash\`,
		`{"a\"b":"c\\"}`,
		"{not json at all: 12 true }",
		`<html>"x"</html>`,
		"",
	} {
		got := viz.JSON(in)
		if ansi.Strip(got) != in {
			t.Errorf("viz.JSON(%q) changed the text: %q", in, ansi.Strip(got))
		}
		// No colour is left open at the end of a line.
		for _, line := range strings.Split(got, "\n") {
			if strings.Count(line, "\x1b[m") != strings.Count(line, "\x1b[38;") {
				t.Errorf("viz.JSON(%q) leaves colour open: %q", in, line)
			}
		}
	}
	got := viz.JSON(`{"k": "s", "n": 1}`)
	for _, want := range []string{
		fgRun(style.Keyword, `"k"`), fgRun(style.Secondary, `"s"`), fgRun(style.Orange, "1"), fgRun(style.Faintc, "{"), fgRun(style.Faintc, ":"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	useTheme(t, "mono")
	if in := `{"a":1}`; viz.JSON(in) != in {
		t.Errorf("mono emits colour: %q", viz.JSON(in))
	}
}

func TestLargeBodyStaysPlain(t *testing.T) {
	useTheme(t, "catppuccin")
	body := []byte(`{"a":"` + strings.Repeat("x", 256<<10) + `"}`)
	for _, pretty := range []bool{true, false} {
		if strings.Contains(renderBody(body, pretty), "\x1b") {
			t.Errorf("pretty=%v: a body over the limit is coloured", pretty)
		}
		if !strings.Contains(renderBody([]byte(`{"a":1}`), pretty), "\x1b") {
			t.Errorf("pretty=%v: a small body is not coloured", pretty)
		}
	}
}

func TestNonJSONBodyStaysPlain(t *testing.T) {
	useTheme(t, "catppuccin")
	for _, body := range []string{`<html><body>"502"</body></html>`, "[streamed response not captured]"} {
		for _, pretty := range []bool{true, false} {
			if got := renderBody([]byte(body), pretty); got != body {
				t.Errorf("renderBody(%q, %v) = %q", body, pretty, got)
			}
		}
	}
}

func TestWrappedJSONKeepsItsColourPerRow(t *testing.T) {
	useTheme(t, "catppuccin")
	value := strings.Repeat("abcdefgh", 12)
	pre, _, _ := strings.Cut(fgRun(style.Secondary, "x"), "x")
	for _, indent := range []string{"  ", strings.Repeat(" ", 20)} { // shallow, and deeper than half the pane
		rows := strings.Split(wrapKeepIndent(indent+viz.JSON(`"`+value+`"`), 30), "\n")
		if len(rows) < 3 {
			t.Fatalf("value did not wrap: %q", rows)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > 30 || !strings.Contains(row, pre) || !strings.HasSuffix(row, "\x1b[m") {
				t.Errorf("row does not start and end its own colour: %q", row)
			}
		}
	}
}

func TestAPILogDetailRedrawsOnThemeSwitch(t *testing.T) {
	useTheme(t, "catppuccin")
	// applyTheme also decides whether things move.
	wasMoving := motion.Enable(false)
	t.Cleanup(func() { motion.Enable(wasMoving) })
	long := sampleEntry()
	long.RespBody = []byte(`{"a":[` + strings.Repeat("1,", 100) + `1]}`)
	m := apiLogModel(long)
	m.cli = &cli.CLI{Config: &config.Config{}}
	m.apiLogTab = 3
	m.apiLogBody = &apiLogRendered{}
	m.panelOff = 5
	before := logBody(m)
	if !m.applyTheme("dracula") {
		t.Fatal("setup: theme not applied")
	}
	if m.panelOff != 5 {
		t.Errorf("scroll moved to %d", m.panelOff)
	}
	if after := logBody(m); after == before || !strings.Contains(after, fgRun(style.Orange, "1")) {
		t.Errorf("detail keeps the old theme's colours: %q", after)
	}
}

func TestSelectedRequestRowIsTinted(t *testing.T) {
	useTheme(t, "catppuccin")
	m := apiLogModel(sampleEntry(), sampleEntry())
	for _, focus := range []shell.Focus{shell.FocusPanel, shell.FocusSidebar} {
		m.focus = focus
		rows := strings.Split(m.apiLogList(m.recorder.Snapshot(), 0, 50, 10), "\n")
		bg, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.SelectionTint(focus == shell.FocusPanel)).Render("x"), "x")
		if !strings.Contains(rows[1], bg) || ansi.StringWidth(rows[1]) != 50 {
			t.Errorf("focus %v: selected row not tinted across the list: %q", focus, rows[1])
		}
		if strings.Contains(rows[2], bg) {
			t.Errorf("focus %v: another row is tinted: %q", focus, rows[2])
		}
	}
}

func TestModelEnterSaysCollapse(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.focus = secModel, shell.FocusPanel
	tm, _ := m.Update(key("tab"))
	m = tm.(Model)
	// A type with nothing to expand names no key for it.
	for !m.hasRelations(m.graphSel) {
		m = press(t, m, "tab")
	}
	for _, expanded := range []bool{false, true} {
		m.graphExpanded = map[string]bool{m.graphSel: expanded}
		want, other := "Expand the type", "Collapse the type"
		if expanded {
			want, other = other, want
		}
		if row, ok := paletteRow(m, want); !ok || row.keyHint != "enter" {
			t.Errorf("palette lacks %q on enter: %+v", want, row)
		}
		if _, ok := paletteRow(m, other); ok {
			t.Errorf("palette offers %q beside %q", other, want)
		}
		if !inHelp(m, "enter") {
			t.Error("? does not name enter")
		}
		if got := press(t, m, "enter").graphExpanded[m.graphSel]; got == expanded {
			t.Errorf("expanded=%v: enter did not flip the card", expanded)
		}
		m.graphExpanded = map[string]bool{m.graphSel: expanded}
		for _, w := range []int{100, 120} {
			tm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
			for _, line := range strings.Split(tm.(Model).View().Content, "\n") {
				if ansi.StringWidth(line) > w {
					t.Errorf("at %d columns a line is %d wide", w, ansi.StringWidth(line))
				}
			}
		}
	}
}
