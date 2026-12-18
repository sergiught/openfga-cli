package toast

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
)

func TestToastLifecycle(t *testing.T) {
	m := New()
	cmd := m.Push(Success, "store created")
	if !m.Active() || !strings.Contains(stripAnsi(m.View()), "store created") {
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
	if !strings.Contains(plain, "▌") {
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
