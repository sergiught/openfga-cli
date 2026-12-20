package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func pgKey(name string) tea.KeyPressMsg {
	if name == "pgup" {
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	}
	return tea.KeyPressMsg{Code: tea.KeyPgDown}
}

func TestTypedConfirmOpensOnItsPrompt(t *testing.T) {
	for _, h := range []int{14} { // at 10 rows the input row alone shows, see the next test
		m := sizedModel(t, 70, h)
		m.confirm = &confirmAction{action: "Delete store", subject: "demo", detail: "All its tuples go too.", require: "store-1"}
		if got := ansi.Strip(m.viewString()); !strings.Contains(got, "Type store-1 to confirm:") {
			t.Errorf("height %d: the prompt is not on screen on open:\n%s", h, got)
		}
	}
}

func TestErrorDialogScrollsToItsDismissHint(t *testing.T) {
	long := strings.Repeat("the server said no, again and again. ", 12)
	for _, h := range []int{10, 14} {
		m := sizedModel(t, 70, h)
		var tm tea.Model
		m.formErr = long
		tm = m
		first := ansi.Strip(tm.(Model).viewString())
		if strings.Contains(first, "to dismiss") {
			t.Fatalf("height %d: the dismiss hint is visible before scrolling:\n%s", h, first)
		}
		if !strings.Contains(first, "pgup/pgdn scroll") {
			t.Fatalf("height %d: no scroll cue on a tall dialog:\n%s", h, first)
		}
		tm, _ = tm.Update(pgKey("pgdn"))
		if got := ansi.Strip(tm.(Model).viewString()); got == first {
			t.Errorf("height %d: pgdn changed nothing", h)
		}
		tm, _ = tm.Update(key("end"))
		if got := ansi.Strip(tm.(Model).viewString()); !strings.Contains(got, "to dismiss") {
			t.Errorf("height %d: end does not reach the dismiss hint:\n%s", h, got)
		}
		tm, _ = tm.Update(pgKey("pgup"))
		tm, _ = tm.Update(key("home"))
		if got := ansi.Strip(tm.(Model).viewString()); got != first {
			t.Errorf("height %d: home does not return to the top", h)
		}
		tm, _ = tm.Update(key("esc"))
		if tm.(Model).formErr != "" || tm.(Model).errScroll != 0 {
			t.Errorf("height %d: esc left the dialog or its scroll behind", h)
		}
	}
}

func TestConfirmScrollsAndTypedKeepsTyping(t *testing.T) {
	m := sizedModel(t, 70, 10)
	var tm tea.Model
	m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1"}
	tm = m
	tm, _ = tm.Update(key("end"))
	tm, _ = tm.Update(key("s"))
	if got := tm.(Model).confirm.input; got != "s" {
		t.Errorf("typed input after end = %q, want %q", got, "s")
	}
	if got := ansi.Strip(tm.(Model).viewString()); !strings.Contains(got, "> s") && !strings.Contains(got, "cancel") {
		t.Errorf("end did not scroll the typed confirm:\n%s", got)
	}
}

func TestDialogThatFitsShowsNoScrollCue(t *testing.T) {
	m := sizedModel(t, 100, 30)
	m.formErr = "short"
	if got := ansi.Strip(m.viewString()); strings.Contains(got, "scroll") {
		t.Errorf("a dialog that fits shows a scroll cue:\n%s", got)
	}
	m.formErr = ""
	m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1"}
	if got := ansi.Strip(m.viewString()); strings.Contains(got, "scroll") {
		t.Errorf("a confirm that fits shows a scroll cue:\n%s", got)
	}
}

func TestTypedConfirmShowsItsInputAtTheSmallestSize(t *testing.T) {
	for _, sz := range [][2]int{{70, 10}, {40, 10}, {70, 14}} {
		m := sizedModel(t, sz[0], sz[1])
		m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1"}
		got := ansi.Strip(m.viewString())
		if !strings.Contains(got, "> store-1") {
			t.Errorf("%dx%d: no input row with the required ID on open:\n%s", sz[0], sz[1], got)
		}
		if sz[1] == 14 && !strings.Contains(got, "Type store-1 to confirm:") {
			t.Errorf("%dx%d: prompt not visible with the input:\n%s", sz[0], sz[1], got)
		}
		m.confirm.input = "sto"
		if got := ansi.Strip(m.viewString()); !strings.Contains(got, "> store-1") {
			t.Errorf("%dx%d: typed text plus the rest not shown:\n%s", sz[0], sz[1], got)
		}
		m.confirm.input = "xyz"
		if got := ansi.Strip(m.viewString()); strings.Contains(got, "> store-1") && sz[1] == 10 {
			t.Errorf("%dx%d: ghost shown for a non-prefix:\n%s", sz[0], sz[1], got)
		}
	}
}
