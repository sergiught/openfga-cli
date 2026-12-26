package playground

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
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

func TestErrorDialogScrollsToItsEnd(t *testing.T) {
	long := strings.Repeat("the server said no, again and again. ", 12) + "Lastly."
	for _, h := range []int{10, 14} {
		m := sizedModel(t, 70, h)
		var tm tea.Model
		m.formErr = long
		tm = m
		first := ansi.Strip(tm.(Model).viewString())
		if strings.Contains(first, "Lastly.") {
			t.Fatalf("height %d: the end is visible before scrolling:\n%s", h, first)
		}
		if !strings.Contains(first, "pgup/pgdn scroll") {
			t.Fatalf("height %d: no scroll cue on a tall dialog:\n%s", h, first)
		}
		tm, _ = tm.Update(pgKey("pgdn"))
		if got := ansi.Strip(tm.(Model).viewString()); got == first {
			t.Errorf("height %d: pgdn changed nothing", h)
		}
		tm, _ = tm.Update(key("end"))
		if got := ansi.Strip(tm.(Model).viewString()); !strings.Contains(got, "Lastly.") {
			t.Errorf("height %d: end does not reach the end:\n%s", h, got)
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

// rawInputRow is the typed confirm's input row as drawn, escape sequences
// included, found by its text.
func rawInputRow(t *testing.T, m Model, typed string) string {
	t.Helper()
	probe := "> " + typed
	if typed == "" {
		probe = "> s"
	}
	for _, l := range strings.Split(m.viewString(), "\n") {
		if strings.Contains(ansi.Strip(l), probe) {
			return l
		}
	}
	t.Fatalf("no input row for %q:\n%s", typed, ansi.Strip(m.viewString()))
	return ""
}

var reverseSeq = regexp.MustCompile("\x1b\\[(?:[0-9;]*;)?7(?:;[0-9;]*)?m")

func TestTypedConfirmShowsItsInputAtTheSmallestSize(t *testing.T) {
	for _, sz := range [][2]int{{70, 10}, {40, 10}, {70, 14}} {
		m := sizedModel(t, sz[0], sz[1])
		m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1"}
		rows := map[string]string{}
		for _, in := range []string{"", "sto", "store-1"} {
			m.confirm.input = in
			rows[in] = rawInputRow(t, m, in)
		}
		if rows[""] == rows["sto"] || rows["sto"] == rows["store-1"] || rows[""] == rows["store-1"] {
			t.Errorf("%dx%d: input rows are not distinct", sz[0], sz[1])
		}
		if sz[1] == 14 && !strings.Contains(ansi.Strip(m.viewString()), "Type store-1 to confirm:") {
			t.Errorf("%dx%d: prompt not visible with the input", sz[0], sz[1])
		}
		// A keypress changes the input and the row.
		m.confirm.input = ""
		before := rawInputRow(t, m, "")
		tm, _ := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		m = tm.(Model)
		if m.confirm.input != "s" {
			t.Fatalf("%dx%d: keypress left input %q", sz[0], sz[1], m.confirm.input)
		}
		if after := rawInputRow(t, m, "s"); after == before {
			t.Errorf("%dx%d: the row did not change on a keypress", sz[0], sz[1])
		}
	}
}

func TestTypedConfirmGhostReadsWithoutColour(t *testing.T) {
	prev := style.Active
	style.Apply(theme.Mono())
	t.Cleanup(func() { style.Apply(prev) })
	m := sizedModel(t, 100, 30)
	m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1"}
	rows := map[string]string{}
	for _, in := range []string{"", "sto", "store-1"} {
		m.confirm.input = in
		rows[in] = rawInputRow(t, m, in)
	}
	if rows[""] == rows["sto"] || rows["sto"] == rows["store-1"] || rows[""] == rows["store-1"] {
		t.Errorf("mono rows are not distinct: %q", rows)
	}
	if !reverseSeq.MatchString(rows["sto"]) {
		t.Errorf("no reverse-video cursor in %q", rows["sto"])
	}
}

func TestTypedConfirmTypedAndGhostStyledApart(t *testing.T) {
	m := sizedModel(t, 100, 30)
	m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1", input: "sto"}
	row := rawInputRow(t, m, "sto")
	sgr := regexp.MustCompile("\x1b\\[[0-9;]*m")
	lastBefore := func(needle string) string {
		i := strings.Index(row, needle)
		if i < 0 {
			t.Fatalf("%q not in %q", needle, row)
		}
		all := sgr.FindAllString(row[:i], -1)
		if len(all) == 0 {
			return ""
		}
		return all[len(all)-1]
	}
	if lastBefore("sto") == lastBefore("e-1") {
		t.Errorf("typed and ghost text carry the same styling: %q", row)
	}
}

func TestTypedConfirmWrongIDIsSaid(t *testing.T) {
	for _, sz := range [][2]int{{40, 10}, {100, 30}} {
		m := sizedModel(t, sz[0], sz[1])
		m.confirm = &confirmAction{action: "Delete store", subject: "demo", require: "store-1", input: "nope"}
		tm, _ := m.Update(key("enter"))
		m = tm.(Model)
		if m.confirm == nil {
			t.Fatalf("%dx%d: the confirm closed on a wrong ID", sz[0], sz[1])
		}
		if got := strings.Join(strings.Fields(ansi.Strip(m.viewString())), " "); !strings.Contains(got, "does not match") {
			t.Errorf("%dx%d: no message on a wrong ID:\n%s", sz[0], sz[1], ansi.Strip(m.viewString()))
		}
	}
}

// inputRowShown reports whether a row of the stripped view, inside the dialog
// box, is the typed confirm's input row: "> " then want (typed text, cursor
// cell and ghost together).
func inputRowShown(view, want string) bool {
	for _, l := range strings.Split(view, "\n") {
		if _, in, ok := strings.Cut(l, "│"); ok && strings.HasPrefix(strings.TrimSpace(in), "> "+want) {
			return true
		}
	}
	return false
}

func TestTypedConfirmQuestionStaysOnScreen(t *testing.T) {
	for _, sz := range [][2]int{{40, 10}, {70, 10}, {70, 14}, {100, 30}} {
		m := sizedModel(t, sz[0], sz[1])
		m.confirm = &confirmAction{title: "Delete this store?", action: "Delete store", subject: "demo", detail: "This permanently deletes the store.", require: "store-1"}
		got := ansi.Strip(m.viewString())
		if !strings.Contains(got, "Delete this store?") {
			t.Errorf("%dx%d: the question is not on screen:\n%s", sz[0], sz[1], got)
		}
		// A short box opens on what would be deleted; typing brings the input.
		m = press(t, m, "s")
		if typed := ansi.Strip(m.viewString()); !inputRowShown(typed, "s") {
			t.Errorf("%dx%d: no input row:\n%s", sz[0], sz[1], typed)
		}
		_, body := m.dialogContent()
		if strings.Contains(ansi.Strip(body), "Delete this store") {
			t.Errorf("%dx%d: the body repeats the question", sz[0], sz[1])
		}
	}
}

func TestTypedConfirmLongNameKeepsOneRowTitle(t *testing.T) {
	m := sizedModel(t, 70, 14)
	name := strings.Repeat("n", 60)
	m.confirm = &confirmAction{title: "Delete this store?", action: "Delete store", subject: name, require: "store-1"}
	title, body := m.dialogContent()
	// The name is the body's, however long it is.
	if title != "Delete this store?" || !strings.Contains(ansi.Strip(body), name) {
		t.Errorf("title = %q, body = %q", title, ansi.Strip(body))
	}
	w, _ := m.sh.DialogSize()
	if ansi.StringWidth(title) > w {
		t.Errorf("title is %d wide, interior %d", ansi.StringWidth(title), w)
	}
	rows := 0
	for _, l := range strings.Split(ansi.Strip(m.viewString()), "\n") {
		if strings.Contains(l, "Delete this store") {
			rows++
		}
	}
	if rows != 1 {
		t.Errorf("title spans %d rows", rows)
	}
}

func TestPlainConfirmKeepsItsTitle(t *testing.T) {
	m := sizedModel(t, 70, 20)
	m.confirm = &confirmAction{title: "Delete this tuple?", action: "Delete tuple", subject: "x", run: func(*Model) tea.Cmd { return nil }}
	if title, body := m.dialogContent(); title != "Delete this tuple?" || ansi.Strip(body) != "x" {
		t.Errorf("title %q body %q", title, ansi.Strip(body))
	}
}

func TestTypingBringsTheTypedConfirmInputBack(t *testing.T) {
	m := sizedModel(t, 70, 10)
	m.confirm = &confirmAction{action: "Delete store", subject: "demo", detail: strings.Repeat("All its tuples go too. ", 6), require: "store-1"}
	var tm tea.Model = m
	tm, _ = tm.Update(key("home"))
	if inputRowShown(ansi.Strip(tm.(Model).viewString()), "store-1") {
		t.Fatal("the input row is still visible after home, so this test proves nothing")
	}
	tm, _ = tm.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	if got := ansi.Strip(tm.(Model).viewString()); !inputRowShown(got, "store-1") {
		t.Errorf("typing did not bring the input row back:\n%s", got)
	}
	tm, _ = tm.Update(key("home"))
	tm, _ = tm.Update(key("backspace"))
	if got := ansi.Strip(tm.(Model).viewString()); !inputRowShown(got, "store-1") {
		t.Errorf("backspace did not bring the input row back:\n%s", got)
	}
}

func TestNewErrorOpensAtTheTop(t *testing.T) {
	m := sizedModel(t, 70, 10)
	m.setFormErr(strings.Repeat("the server said no, again and again. ", 12))
	var tm tea.Model = m
	tm, _ = tm.Update(key("end"))
	if tm.(Model).errScroll == 0 {
		t.Fatal("end did not scroll the error")
	}
	mm := tm.(Model)
	mm.setFormErr(strings.Repeat("a different failure entirely. ", 12))
	if mm.errScroll != 0 {
		t.Errorf("errScroll = %d after a new error", mm.errScroll)
	}
}
