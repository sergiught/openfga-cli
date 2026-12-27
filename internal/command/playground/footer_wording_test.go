package playground

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// statusRow is the frame's last line, the shell's status row.
func statusRow(m Model) string {
	lines := strings.Split(ansi.Strip(m.viewString()), "\n")
	return lines[len(lines)-1]
}

// boxText is the text inside the dialog box, one string per row, with the
// border and padding trimmed.
func boxText(m Model) []string {
	view := strings.Split(ansi.Strip(m.viewString()), "\n")
	x0, x1, y0, y1 := boxRect(m)
	var rows []string
	for y := max(y0, 0); x0 >= 0 && y < y1 && y < len(view); y++ {
		l := strings.TrimSpace(ansi.Cut(view[y], x0, x1))
		rows = append(rows, strings.TrimSpace(strings.Trim(l, "╭╮╰╯│─")))
	}
	return rows
}

func TestHelpFooterSingleLineNoZeroMore(t *testing.T) {
	t.Parallel()
	const footer = "↑↓ pgup/pgdn scroll"
	for _, w := range []int{100, 70, 40} {
		m := helpModel(w, 24, secModel)
		m.helpOpen = true
		height := -1
		for off := 0; ; off += 3 {
			m.helpScroll = off
			rows := boxText(m)
			if height < 0 {
				height = len(rows)
			} else if len(rows) != height {
				t.Fatalf("width %d offset %d: box is %d rows, want %d", w, off, len(rows), height)
			}
			flat := strings.Join(rows, " ")
			if strings.Count(flat, "↑↓ pgup/pgdn scroll") != 1 {
				t.Fatalf("width %d offset %d: want one scroll hint:\n%s", w, off, strings.Join(rows, "\n"))
			}
			if regexp.MustCompile(`(^|\D)0 more`).MatchString(flat) {
				t.Fatalf("width %d offset %d shows \"0 more\":\n%s", w, off, strings.Join(rows, "\n"))
			}
			if w == 100 && !strings.Contains(flat, footer) {
				t.Fatalf("offset %d: footer %q missing:\n%s", off, footer, strings.Join(rows, "\n"))
			}
			if !strings.Contains(flat, " more") {
				break
			}
			if off > 400 {
				t.Fatalf("width %d: help never reaches its end", w)
			}
		}
	}
}

func TestDialogOpenHidesSectionCounters(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	if got := statusRow(m); !strings.Contains(got, "f server filter") {
		t.Fatalf("fixture: status row without a dialog lacks the section's keys: %q", got)
	}
	open := map[string]func(Model) Model{
		"help":    func(m Model) Model { m.helpOpen = true; return m },
		"confirm": func(m Model) Model { m.confirm = &confirmAction{action: "Delete", subject: "x"}; return m },
		"palette": func(m Model) Model {
			nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
			return nm.(Model)
		},
		"form": func(m Model) Model { nm, _ := m.Update(key("a")); return nm.(Model) },
	}
	for name, f := range open {
		for _, sec := range []section{secTuples, secModel, secAssertions} {
			mm := helpModel(110, 32, sec)
			mm = f(mm)
			if name == "form" && sec == secModel {
				continue // a does nothing on the model graph
			}
			if !mm.dialogOpen() && mm.pal == nil {
				t.Fatalf("%s/%v: no dialog open", name, sec)
			}
			row := statusRow(mm)
			if regexp.MustCompile(`\d+/\d+|types|scroll ·|a add|e edit|\? help`).MatchString(row) {
				t.Errorf("%s/%v: status row keeps a counter, a scroll cue or a section key: %q", name, sec, row)
			}
		}
	}
}

func TestConfirmFooterMatchesDialogVerbs(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	m.confirm = &confirmAction{action: "Delete", subject: "x"}
	row := statusRow(m)
	for _, want := range []string{"y delete", "esc cancel"} {
		if !strings.Contains(row, want) {
			t.Errorf("status row lacks %q: %q", want, row)
		}
	}
	if strings.Contains(row, "y yes") || strings.Contains(row, "n no") {
		t.Errorf("status row keeps the old verbs: %q", row)
	}
	if body := strings.Join(boxText(m), " "); !strings.Contains(body, "Delete") || !strings.Contains(body, "Cancel") {
		t.Errorf("dialog lost its buttons: %q", body)
	}
	if press(t, m, "n").confirm != nil {
		t.Error("n should still answer no")
	}
}

func TestPickerFooterMatchesDialogVerbs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(m *Model)
		verb  string
	}{
		{"models", func(m *Model) { m.section, m.modelPicking, m.modelID = secModel, true, "model-0" }, "load"},
		{"history", func(m *Model) { m.section = secQuery; m.historyPicking = true }, "rerun"},
	} {
		m := helpModel(140, 32, secModel)
		tc.setup(&m)
		row := statusRow(m)
		for _, want := range []string{"↑↓ choose", "/ filter", "↵ " + tc.verb, "esc cancel"} {
			if !strings.Contains(row, want) {
				t.Errorf("%s: status row lacks %q: %q", tc.name, want, row)
			}
		}
		button := strings.ToUpper(tc.verb[:1]) + tc.verb[1:]
		if body := strings.Join(boxText(m), " "); strings.Contains(body, "↑↓ choose") || !strings.Contains(body, button) || !strings.Contains(body, "Cancel") {
			t.Errorf("%s: want its buttons and no hint line: %q", tc.name, body)
		}
	}
}

func TestHelpRowsMatchBindings(t *testing.T) {
	row := func(help, key, label string) bool {
		return regexp.MustCompile(`(?m)^\s*`+regexp.QuoteMeta(key)+`\s{2,}`+regexp.QuoteMeta(label)+`\s*$`).MatchString(help) ||
			regexp.MustCompile(`(?m)`+regexp.QuoteMeta(key)+`\s{2,}`+regexp.QuoteMeta(label)).MatchString(help)
	}
	global := ansi.Strip(inPanelOf(t, secTuples, 80).helpBody())
	if !row(global, "esc / q", "clear the filter, then go back") {
		t.Errorf("global help lacks esc / q:\n%s", global)
	}
	if side := ansi.Strip(helpModel(80, 32, secTuples).helpBody()); !row(side, "↵ / l / →", "open the section") {
		t.Errorf("sidebar help lacks ↵ / l / →:\n%s", side)
	}
	if stores := ansi.Strip(helpModel(80, 32, secStores).helpBody()); !row(stores, "a / n", "add") {
		t.Errorf("Stores help lacks the n key:\n%s", stores)
	}
	for state, rows := range map[string][][2]string{
		"review accepted":  {{"↑↓ j/k", "move"}, {"space", "accept a rewrite"}, {"a", "accept / clear all"}, {"w", "write new model"}, {"B", "benchmark the accepted rewrites"}, {"v", "switch graph view"}, {"esc", "back to graph"}},
		"benchmark result": {{"B", "run the benchmark again"}, {"o", "review optimizations"}, {"v", "switch graph view"}, {"esc", "back to graph"}},
	} {
		help := ansi.Strip(walkStates(t)[state](t, 150, 42).helpBody())
		for _, r := range rows {
			if !row(help, r[0], r[1]) {
				t.Errorf("%s: the help lacks %q -> %q:\n%s", state, r[0], r[1], help)
			}
		}
	}
}

func TestModelFooterScrollAndPan(t *testing.T) {
	m := helpModel(140, 32, secModel)
	m.focus = shell.FocusPanel
	keys := strings.Join(m.statusKeys(), "|")
	if strings.Contains(keys, "hjkl") {
		t.Errorf("model footer keys = %q", keys)
	}
}

func TestFilterAppliedFooterSaysClearFilter(t *testing.T) {
	m := helpModel(140, 32, secTuples)
	m.focus = shell.FocusPanel
	if keys := strings.Join(m.statusKeys(), "|"); !strings.Contains(keys, "/ filter") || strings.Contains(keys, "esc clear filter") {
		t.Fatalf("fixture: keys without a filter = %q", keys)
	}
	m.tuplesList.Model.SetFilterText("anne")
	if !m.tuplesList.FilterApplied() {
		t.Fatal("fixture: the filter is not applied")
	}
	keys := strings.Join(m.statusKeys(), "|")
	if !strings.Contains(keys, "esc clear filter") || strings.Contains(keys, "esc back") {
		t.Errorf("keys with a filter = %q", keys)
	}
}

func TestWhyHintOnlyWithResult(t *testing.T) {
	m := helpModel(140, 32, secQuery)
	m.focus = shell.FocusPanel
	has := func(m Model) bool {
		acts, _ := m.footerActions()
		for _, a := range acts {
			if a.Key == "w" {
				return true
			}
		}
		return strings.Contains(strings.Join(offered(m), "|"), "w why")
	}
	if has(m) {
		t.Error("w why is advertised before any result")
	}
	m.hasResult = true
	m.result.badge = true
	if !has(m) {
		t.Error("w why is not advertised once a result exists")
	}
}

func TestSidebarFooterListsOnlyLiveKeys(t *testing.T) {
	for sec := secProfiles; int(sec) < len(sectionNames); sec++ {
		m := sidebarModel(sec)
		acts, _ := m.footerActions()
		for _, a := range acts {
			tok := shell.KeyToken(a.Key)
			if len(tok) != 1 {
				continue
			}
			if !m.sidebarReplays(tok) {
				t.Errorf("%s: sidebar footer advertises %q %s, which does nothing from the sidebar", sectionNames[sec], a.Key, a.Label)
				continue
			}
			nm, cmd := m.Update(key(tok))
			got := nm.(Model)
			if cmd == nil && got.focus == m.focus && got.section == m.section && got.compact == m.compact &&
				got.confirm == nil && got.formKind == formNone && got.status == m.status && !got.editorOpen &&
				got.apiLogTab == m.apiLogTab && !got.modelPicking && !got.historyPicking {
				t.Errorf("%s: advertised %q %s did nothing when sent", sectionNames[sec], a.Key, a.Label)
			}
		}
	}
}

// The message shares the row with the hints: it takes the right end, and a hint
// that has no room beside it is left out whole.
func TestAShortMessageLeavesEveryHintWhole(t *testing.T) {
	const message = "Copied the question to share"
	gap := regexp.MustCompile(`\s{2,}`)
	for _, w := range []int{80, 110, 150} {
		m := playground(t, w, 30)
		m = press(t, m, "4")
		m, _ = send(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: someTuples()})
		m.toasts.Push(toast.Success, message)

		row := strings.TrimRight(statusRow(m), " ")
		require.True(t, strings.HasSuffix(row, message), "%d: %q", w, row)

		whole := append(m.statusKeys(), "? help", "? more")
		left := ansi.Cut(row, w-m.sh.StatusWidth(), w) // what is after the command bar
		left = strings.TrimSpace(strings.TrimSuffix(left, icons.I().Check+" "+message))
		hints := gap.Split(left, -1)
		assert.Greater(t, len(hints), 1, "%d: %q", w, row)
		for _, h := range hints {
			assert.Contains(t, whole, h, "%d: %q", w, row)
		}
	}
}
