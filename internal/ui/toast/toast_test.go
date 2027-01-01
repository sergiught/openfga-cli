package toast

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func TestToastLifecycle(t *testing.T) {
	m := New()
	cmd := m.Push(Success, "store created")
	if !m.Active() || !strings.Contains(stripAnsi(m.View()), "Store created") {
		t.Fatal("toast should be visible after Push")
	}
	if cmd == nil {
		t.Fatal("Push must return an expiry cmd")
	}
	m.Update(expireMsg{id: m.nextID}) // expire the toast we just pushed
	if m.Active() {
		t.Fatal("toast should expire")
	}
}

func TestErrorToastExpires(t *testing.T) {
	// Error toasts linger longer than info, but must still auto-expire — a
	// sticky error toast would clutter the screen forever with no way to dismiss.
	m := New()
	cmd := m.Push(Error, "boom")
	if cmd == nil {
		t.Fatal("error toast must return an expiry cmd, not be sticky")
	}
	m.Update(expireMsg{id: m.nextID})
	if m.Active() {
		t.Fatal("error toast should expire")
	}
}

func TestToastTextWidthCap(t *testing.T) {
	m := New()
	longMsg := "This is a very long error message that would normally overflow and break the layout if not truncated properly with ellipsis at the end to ensure it fits"
	if len(longMsg) < 100 {
		t.Fatal("test message must be 100+ chars")
	}
	m.Push(Error, longMsg)
	w := lipgloss.Width(m.View())
	if w > 62 {
		t.Fatalf("toast width should be at most 62, got %d", w)
	}
}

func TestToastSanitizesTerminalControls(t *testing.T) {
	attack := "\x1b]52;c;YXR0YWNr\x07"
	m := New()
	m.Push(Error, "before"+attack+"after")
	got := m.View()
	if strings.Contains(got, attack) || strings.Contains(got, "]52;") || strings.Contains(got, "\x07") {
		t.Fatalf("toast retained terminal control sequence: %q", got)
	}
}

// stripAnsi removes CSI sequences for assertion purposes.
func stripAnsi(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// A toast is a slim chip: a level-coloured bar, no border, on the raised surface.
func TestToastIsASlimBarChip(t *testing.T) {
	m := New()
	m.Push(Success, "saved")
	raw := m.View()
	plain := stripAnsi(raw)
	if strings.ContainsAny(plain, "╭╮╰╯") {
		t.Fatalf("toast has a border:\n%s", plain)
	}
	if !strings.Contains(plain, "▎") {
		t.Fatalf("toast has no bar:\n%s", plain)
	}
	if !strings.Contains(raw, "48;") {
		t.Fatalf("toast paints no background: %q", raw)
	}
	lines := strings.Split(plain, "\n")
	for _, l := range lines {
		if lipgloss.Width(l) != lipgloss.Width(lines[0]) {
			t.Fatalf("toast is ragged:\n%s", plain)
		}
	}
}

func TestPushDedupesSameLevelAndText(t *testing.T) {
	m := New()
	m.Push(Error, "boom")
	m.Push(Error, "boom")
	if n := len(m.Levels()); n != 1 {
		t.Fatalf("same toast twice should collapse to 1, got %d", n)
	}
	m.Push(Error, "other")
	m.Push(Info, "boom")
	if n := len(m.Levels()); n != 3 {
		t.Fatalf("different text or level must still stack, got %d", n)
	}
}

// bgSGR returns the first background SGR parameter run in s.
func bgSGR(s string) string {
	for _, p := range strings.Split(s, "\x1b[")[1:] {
		code, _, _ := strings.Cut(p, "m")
		if strings.HasPrefix(code, "48;") {
			return code
		}
	}
	return ""
}

func TestToastTintFollowsTheme(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	render := func(light bool) string {
		th, _ := theme.GetVariant("dracula", light)
		style.Apply(th)
		m := New()
		m.Push(Success, "query complete")
		return m.View()
	}
	dark, light := bgSGR(render(false)), bgSGR(render(true))
	if dark == "" || light == "" {
		t.Fatalf("toast has no background: dark=%q light=%q", dark, light)
	}
	if dark == light {
		t.Errorf("toast background identical on light and dark (%s); want a theme-derived tint", dark)
	}
	// The tint must not be the plain raised surface: on light it is near-white.
	th, _ := theme.GetVariant("dracula", true)
	style.Apply(th)
	plain := lipgloss.NewStyle().Background(style.BgRaised).Render("x")
	if bgSGR(plain) == light {
		t.Errorf("toast background %s equals the raised surface; want a tint", light)
	}
}

func TestToastClampedToWidth(t *testing.T) {
	m := New()
	m.SetWidth(40)
	m.Push(Error, strings.Repeat("long error text ", 13))
	for i, l := range strings.Split(m.View(), "\n") {
		if w := lipgloss.Width(l); w > 40 {
			t.Fatalf("chip line %d is %d columns, want at most 40", i, w)
		}
	}
	m.SetWidth(3) // never narrower than a usable chip, never wider than the screen
	for _, l := range strings.Split(m.View(), "\n") {
		if w := lipgloss.Width(l); w > 6 {
			t.Fatalf("tiny width: line is %d columns", w)
		}
	}
}

func TestKeyedToastReplaces(t *testing.T) {
	m := New()
	m.PushKeyed("tests-result", Info, "1/2 passed")
	m.PushKeyed("toggle", Info, "coverage hidden")
	m.PushKeyed("tests-result", Error, "2/2 passed")
	v := stripAnsi(m.View())
	if strings.Contains(v, "1/2 passed") || !strings.Contains(v, "2/2 passed") || !strings.Contains(v, "Coverage hidden") {
		t.Fatalf("keyed push must replace its own toast only:\n%s", v)
	}
	if n := len(m.Levels()); n != 2 {
		t.Fatalf("%d toasts, want 2", n)
	}
	m.Drop("tests-result")
	if strings.Contains(stripAnsi(m.View()), "2/2 passed") || len(m.Levels()) != 1 {
		t.Fatal("Drop must remove the keyed toast")
	}
	m.Drop("absent") // no-op
}

// A result toast names what was written, and one long ID in it must not make the
// chip grow over the screen. The sentence around it stays whole, and so does an
// error: its end says what to fix.
func TestALongIDInAResultIsCutInTheMiddle(t *testing.T) {
	id := "document:" + strings.Repeat("quarterly-", 20) + "planning"
	text := "wrote " + id + " and said what to do next"
	for _, level := range []Level{Success, Info} {
		m := New()
		m.Push(level, text)
		got := strings.Join(strings.Fields(stripAnsi(m.View())), " ")
		if h := lipgloss.Height(m.View()); h > 3 {
			t.Errorf("level %d: %d rows:\n%s", level, h, got)
		}
		for _, want := range []string{"document:quarterly", "…", "planning", "next"} {
			if !strings.Contains(got, want) {
				t.Errorf("level %d lost %q:\n%s", level, want, got)
			}
		}
	}
	m := New()
	m.Push(Error, text)
	if got := stripAnsi(m.View()); strings.Contains(got, "…") {
		t.Errorf("the error was cut:\n%s", got)
	}
}

// A message reads as a sentence, but a name or a path in front stays as it is.
func TestAMessageStartsWithACapital(t *testing.T) {
	for text, want := range map[string]string{
		"store created":          "Store created",
		"copied":                 "Copied",
		"user:anne deleted":      "user:anne deleted",
		"auth0.yaml saved":       "auth0.yaml saved",
		"✓ done":                 "✓ done",
		"can_view\x1b[31m saved": "can_view saved",
		"":                       "",
	} {
		if got := said(text); got != want {
			t.Errorf("said(%q) = %q, want %q", text, got, want)
		}
	}
}

// The status row says the newest message, unless one showing needs its chip.
func TestLineIsTheNewestMessageInOneRow(t *testing.T) {
	m := New()
	m.SetWidth(80)
	if got := m.Line(); got != "" {
		t.Fatalf("no toast: %q", got)
	}
	m.Push(Info, "reading the store")
	m.PushAction("undo", Success, "tuple deleted", "Undo")
	if got, want := stripAnsi(m.Line()), icons.I().Check+" Tuple deleted  Undo"; got != want {
		t.Errorf("Line = %q, want %q", got, want)
	}
	m.Drop("undo")
	if got := stripAnsi(m.Line()); got != "Reading the store" {
		t.Errorf("once it is gone: %q", got)
	}
	for what, push := range map[string]func(*Model){
		"an error":      func(m *Model) { m.Push(Error, "no") },
		"a long text":   func(m *Model) { m.Push(Info, strings.Repeat("a", 37)) },
		"a long action": func(m *Model) { m.PushAction("k", Info, strings.Repeat("a", 33), "Undo") },
	} {
		m := New()
		m.SetWidth(80)
		push(&m)
		m.Push(Success, "saved")
		if got := m.Line(); got != "" {
			t.Errorf("%s needs its chip, Line = %q", what, got)
		}
	}
	m = New()
	m.SetWidth(80)
	m.Push(Info, strings.Repeat("a", 36))
	if m.Line() == "" {
		t.Error("a text of half the window fits the row")
	}
}

// In the status row a note is muted and only a warning takes the warning
// colour, with a mark that says so where there is no colour.
func TestLineColourSaysTheLevel(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	themes := []theme.Theme{theme.Mono()}
	for _, name := range theme.Names() {
		for _, light := range []bool{false, true} {
			th, _ := theme.GetVariant(name, light)
			themes = append(themes, th)
		}
	}
	for _, th := range themes {
		style.Apply(th)
		name, light := th.Name, style.IsLight()
		line := func(l Level) string {
			m := New()
			m.Push(l, "saved")
			return m.Line()
		}
		muted := lipgloss.NewStyle().Foreground(style.Muted).Render("Saved")
		if got := line(Info); got != muted {
			t.Errorf("%s light=%v: info line %q, want muted %q", name, light, got, muted)
		}
		warn := style.Warn.Render("! Saved")
		if got := line(Warn); got != warn {
			t.Errorf("%s light=%v: warning line %q, want %q", name, light, got, warn)
		}
		if m := New(); m.Push(Warn, "saved") == nil || !strings.Contains(m.View(), " ! ") {
			t.Errorf("%s: warning chip has no mark: %q", name, m.View())
		}
	}
}

// Only Drop takes a sticky toast away: not a full stack, nor its text again.
func TestAStickyToastOutlivesNewerOnes(t *testing.T) {
	m := New()
	m.PushSticky("hint", Info, "press ? for help")
	for _, text := range []string{"a", "b", "c", "d", "press ? for help"} {
		m.Push(Info, text)
	}
	if !m.Has("hint") {
		t.Error("the sticky toast is gone")
	}
	if n := len(m.Levels()); n != maxToasts {
		t.Errorf("%d toasts, want %d", n, maxToasts)
	}
	m.Drop("hint")
	if m.Has("hint") {
		t.Error("the sticky toast is still there after Drop")
	}
}
