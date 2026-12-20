package playground

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// statusRow is the frame's last line, the shell's status row.
func statusRow(m Model) string {
	lines := strings.Split(ansi.Strip(m.viewString()), "\n")
	return lines[len(lines)-1]
}

// boxText is the text inside the dialog box, one string per row, with the
// border and padding trimmed.
func boxText(m Model) []string {
	var rows []string
	in := false
	for _, l := range strings.Split(ansi.Strip(m.viewString()), "\n") {
		if strings.Contains(l, "╭") {
			in = true
		}
		if in {
			l = strings.TrimSpace(l)
			rows = append(rows, strings.TrimSpace(strings.Trim(l, "╭╮╰╯│─")))
		}
		if strings.Contains(l, "╰") {
			break
		}
	}
	return rows
}

func TestHelpFooterSingleLineNoZeroMore(t *testing.T) {
	const footer = "↑↓ pgup/pgdn scroll · ? / esc / q / ↵ close"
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
			hint := "↑↓ pgup/pgdn scroll"
			if w == 40 { // too narrow for the long footer plus " · N more"
				hint = "↑↓ scroll · esc"
			}
			if strings.Count(flat, hint) != 1 {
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
	if got := statusRow(m); !strings.Contains(got, "tuple 1/1") {
		t.Fatalf("fixture: status row without a dialog lacks the counter: %q", got)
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
			if !mm.dialogOpen() {
				t.Fatalf("%s/%v: no dialog open", name, sec)
			}
			row := statusRow(mm)
			if regexp.MustCompile(`\d+/\d+|types|scroll ·`).MatchString(row) {
				t.Errorf("%s/%v: status row keeps a counter or scroll cue: %q", name, sec, row)
			}
		}
	}
}

func TestConfirmFooterMatchesDialogVerbs(t *testing.T) {
	m := helpModel(110, 32, secTuples)
	m.confirm = &confirmAction{action: "Delete", subject: "x"}
	row := statusRow(m)
	for _, want := range []string{"y confirm", "n cancel"} {
		if !strings.Contains(row, want) {
			t.Errorf("status row lacks %q: %q", want, row)
		}
	}
	if strings.Contains(row, "y yes") || strings.Contains(row, "n no") {
		t.Errorf("status row keeps the old verbs: %q", row)
	}
	if body := strings.Join(boxText(m), " "); !strings.Contains(body, "y confirm · n / esc / enter cancel") {
		t.Errorf("dialog lost its hint: %q", body)
	}
}

func TestPickerFooterMatchesDialogVerbs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(m *Model)
		verb  string
	}{
		{"models", func(m *Model) { m.section = secModel; m.modelPicking = true }, "load"},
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
		if body := strings.Join(boxText(m), " "); !strings.Contains(body, "↑↓ choose · / filter · enter "+tc.verb+" · q/esc cancel") {
			t.Errorf("%s: dialog hint: %q", tc.name, body)
		}
	}
}

func TestPaletteCompactHintNamesCtrlK(t *testing.T) {
	m := helpModel(110, 16, secTuples)
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	mm := nm.(Model)
	if !mm.paletteCompact() {
		t.Fatal("fixture: the palette is not compact")
	}
	if got := strings.Join(boxText(mm), " "); !strings.Contains(got, "↑↓ · ↵ run · esc/ctrl+k") {
		t.Errorf("compact palette hint: %q", got)
	}
}

func TestHelpRowsMatchBindings(t *testing.T) {
	row := func(help, key, label string) bool {
		return regexp.MustCompile(`(?m)^\s*`+regexp.QuoteMeta(key)+`\s{2,}`+regexp.QuoteMeta(label)+`\s*$`).MatchString(help) ||
			regexp.MustCompile(`(?m)`+regexp.QuoteMeta(key)+`\s{2,}`+regexp.QuoteMeta(label)).MatchString(help)
	}
	global := ansi.Strip(helpModel(80, 32, secTuples).helpBody())
	for _, r := range [][2]string{{"esc / q", "back to sections; clears a filter first"}, {"↵ / l / →", "open the section"}} {
		if !row(global, r[0], r[1]) {
			t.Errorf("global help lacks %q -> %q:\n%s", r[0], r[1], global)
		}
	}
	if stores := ansi.Strip(helpModel(80, 32, secStores).helpBody()); !row(stores, "a / n", "add") {
		t.Errorf("Stores help lacks the n key:\n%s", stores)
	}
	model := ansi.Strip(helpModel(80, 32, secModel).helpBody())
	_, block, ok := strings.Cut(model, "MODEL · OPTIMIZE")
	if !ok {
		t.Fatalf("no optimizer block:\n%s", model)
	}
	block, _, _ = strings.Cut(block, "MODEL · EDIT DSL")
	for _, r := range [][2]string{{"↑↓ j/k", "move"}, {"space", "review: accept a rewrite"}, {"a", "review: accept / clear all"}, {"w", "review: write new model"}, {"B", "review: benchmark selection; bench: re-run"}, {"o", "review optimizations"}, {"v", "switch graph view"}, {"esc", "back to graph"}} {
		if !row(block, r[0], r[1]) {
			t.Errorf("optimizer block lacks %q -> %q:\n%s", r[0], r[1], block)
		}
	}
}

func TestModelFooterScrollAndPan(t *testing.T) {
	m := helpModel(140, 32, secModel)
	m.focus = shell.FocusPanel
	keys := strings.Join(m.statusKeys(), "|")
	if !strings.Contains(keys, "↑↓ scroll") || !strings.Contains(keys, "←→ pan") || strings.Contains(keys, "hjkl") {
		t.Errorf("model footer keys = %q", keys)
	}
}

func TestFilterAppliedFooterSaysClearFilter(t *testing.T) {
	m := helpModel(140, 32, secTuples)
	m.focus = shell.FocusPanel
	if keys := strings.Join(m.statusKeys(), "|"); !strings.Contains(keys, "esc back") {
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
		return strings.Contains(strings.Join(m.statusKeys(), "|"), "w why")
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
			tok := footerKeyToken(a.Key)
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
