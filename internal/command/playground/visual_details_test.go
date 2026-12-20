package playground

import (
	"context"
	"io"

	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// titleRowSGR returns the raw (styled) row that holds the pane title.
func titleRowSGR(view, title string) string {
	for _, ln := range strings.Split(view, "\n") {
		plain := ansi.Strip(ln)
		if strings.Contains(plain, "│") && strings.Contains(plain, title) {
			return ln
		}
	}
	return ""
}

func TestNoColorPaneFocusIsVisible(t *testing.T) {
	configtest.Isolate(t)
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	nm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m := nm.(Model)
	m = press(t, m, "2")
	m.focus = shell.FocusSidebar
	side := titleRowSGR(m.View().Content, "Stores")
	m.focus = shell.FocusPanel
	pane := titleRowSGR(m.View().Content, "Stores")
	if side == pane {
		t.Fatalf("sidebar and pane focus render the same title row:\n%q", side)
	}
	if !strings.Contains(pane, "\x1b[1mStores") || strings.Contains(side, "\x1b[1mStores") {
		t.Fatalf("the focused title must be bold, the other not:\nside=%q\npane=%q", side, pane)
	}
}

func TestProfilesCountIncludesPlaygroundProfile(t *testing.T) {
	cfg, _ := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://127.0.0.1:12345")
	m := newSeededModel(context.Background(), a, SeedOptions{Client: cl, StoreID: "s", ModelID: "m", Endpoint: "http://127.0.0.1:12345"})
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m = nm.(Model)
	rows := len(m.profilesList.Model.Items())
	if rows != 2 {
		t.Fatalf("setup: want 2 profile rows, got %d", rows)
	}
	for _, it := range m.sidebarNav() {
		if it.Label == "Profiles" && it.Badge != "2" {
			t.Fatalf("Profiles badge = %q, want 2", it.Badge)
		}
	}
	if got := m.positionText(); got != "profile 1/2" {
		t.Fatalf("position = %q, want profile 1/2", got)
	}
}

func TestGlyphsOffPlaygroundBadgesAreASCII(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	cfg, _ := loadIsolatedConfig(t)
	a := cli.New(log.New(io.Discard), cfg, "test")
	cl, _ := openfga.NewClient("http://127.0.0.1:12345")
	m := newSeededModel(context.Background(), a, SeedOptions{Client: cl, StoreID: "s", ModelID: "m", Endpoint: "http://127.0.0.1:12345"})
	for _, li := range m.profilesList.Model.Items() {
		it := li.(uilist.Item)
		if it.ID == ephemeralProfileName && !strings.HasPrefix(it.TitleText, "* ") {
			t.Fatalf("seeded profile title = %q, want a '* ' badge", it.TitleText)
		}
	}
	if title, _ := m.profilePreview(); strings.Contains(title, "✦") {
		t.Fatalf("profile preview title keeps the spark: %q", title)
	}
	row := ansi.Strip(apiLogRow(apilog.Entry{Method: "GET", URL: "http://x/stores", Status: 200, Attempt: 2}, 60, 0))
	if !strings.Contains(row, "x2") || strings.Contains(row, "×") {
		t.Fatalf("retry mark = %q, want x2", row)
	}
}

func TestGlyphsOffExpandedMarkerIsNotV(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	m := testsPanel(t)
	row := strings.TrimSpace(stripANSIView(m.wbTreeFileRowIdx(nil, m.wb.files[0], false, 80)))
	if !strings.HasPrefix(row, "- ") {
		t.Fatalf("expanded file row = %q, want a '-' marker", row)
	}
	m.wb.collapsed = map[string]bool{m.wb.files[0].Path: true}
	row = strings.TrimSpace(stripANSIView(m.wbTreeFileRowIdx(nil, m.wb.files[0], false, 80)))
	if !strings.HasPrefix(row, "+ ") {
		t.Fatalf("collapsed file row = %q, want a '+' marker", row)
	}
}

func TestDiscardConfirmReadsAsOneSentence(t *testing.T) {
	m := sizedModel(t, 110, 32)
	m.editorOpen = true
	m.editor.SetValue("model\n  schema 1.1\ntype user\n")
	nm, _ := m.closeEditor(false)
	m = nm.(Model)
	if m.confirm == nil {
		t.Fatal("closing a dirty editor should confirm")
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Discard unsaved model edits?") {
		t.Fatalf("confirm does not read as one sentence:\n%s", view)
	}
}

func TestEditorModeLineStaysPut(t *testing.T) {
	m := press(t, sizedModel(t, 110, 32), "3")
	row := func(m Model) int {
		for i, ln := range strings.Split(ansi.Strip(m.View().Content), "\n") {
			if strings.Contains(ln, "NORMAL") || strings.Contains(ln, "INSERT") {
				return i
			}
		}
		return -1
	}
	m.editorOpen = true
	m.editor.SetValue("model\n  schema 1.1\ntype user\n")
	m.refreshEditorDiagnostics()
	clean := row(m)
	m.editor.SetValue("model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define x: [nosuch\n")
	m.refreshEditorDiagnostics()
	if len(m.editorDiags) == 0 {
		t.Fatal("setup: expected a diagnostic")
	}
	if got := row(m); clean < 0 || got != clean {
		t.Fatalf("mode line moved from row %d to %d when an error appeared", clean, got)
	}
}

func TestCoverageRowsIndentWhenWrapped(t *testing.T) {
	cov := &modeltest.Coverage{
		Total: 3, Covered: 1, Percent: 33,
		Types: []modeltest.TypeCov{{Type: "document", Covered: 1, Total: 3, Relations: []modeltest.RelCov{{
			Relation: "viewer", Covered: 1, Total: 3,
			Missed: []string{"this", "editor", "parent.viewer", "owner", "member"},
		}}}},
		Unreachable: []string{"document#a", "document#b", "document#c", "document#d", "document#e"},
	}
	out := ansi.Strip(renderWorkbenchCoverage(cov, 40))
	lines := strings.Split(out, "\n")
	for i, ln := range lines {
		if strings.Contains(ln, "document.viewer") {
			next := lines[i+1]
			if !strings.HasPrefix(next, "    ") {
				t.Fatalf("wrapped relation row continues at column 0: %q", next)
			}
		}
		if strings.HasPrefix(ln, "unreachable:") && !strings.HasPrefix(lines[i+1], "  ") {
			t.Fatalf("wrapped unreachable row continues at column 0: %q", lines[i+1])
		}
	}
	for _, ln := range lines {
		if w := ansi.StringWidth(ln); w > 40 {
			t.Fatalf("row wider than 40: %d %q", w, ln)
		}
	}
}

func TestChangesDetailWrapsBetweenParts(t *testing.T) {
	m := press(t, sizedModel(t, 80, 24), "5")
	m.changes = []openfga.TupleChange{{
		TupleKey:  openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "document:quarterly-roadmap"},
		Operation: "TUPLE_OPERATION_WRITE",
	}}
	m.populateChanges()
	_, body := m.changePreview()
	lines := strings.Split(ansi.Strip(body), "\n")
	var tuple []string
	for i, ln := range lines {
		if strings.HasPrefix(ln, "Tuple") {
			tuple = lines[i:]
			break
		}
	}
	if len(tuple) < 2 {
		t.Fatalf("setup: tuple did not wrap at this width:\n%s", body)
	}
	if !strings.Contains(tuple[0], "user:anne") || !strings.Contains(strings.Join(tuple, " "), "document:quarterly-roadmap") {
		t.Fatalf("tuple is split inside a part:\n%s", strings.Join(tuple, "\n"))
	}
}

func TestWriteTupleAt41x10ShowsFieldCounter(t *testing.T) {
	m := sizedModel(t, 41, 10)
	m = press(t, m, "4")
	m = press(t, m, "a")
	if m.form == nil || m.formKind != formWriteTuple {
		t.Fatal("setup: write tuple form is not open")
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "field 1/3") {
		t.Fatalf("no field counter at 41x10:\n%s", view)
	}
}

func TestHistoryFilterShowsSelection(t *testing.T) {
	tm := queryModelWithHistory()
	tm, _ = tm.Update(key("H"))
	tm, _ = tm.Update(key("/"))
	tm, _ = tm.Update(key("a"))
	m := tm.(Model)
	if !m.historyList.SettingFilter() {
		t.Fatal("setup: the picker is not filtering")
	}
	raw := m.View().Content
	found := false
	for _, ln := range strings.Split(ansi.Strip(raw), "\n") {
		if strings.Contains(ln, "┃") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no selected-row bar while filtering:\n%s", ansi.Strip(raw))
	}
}

func TestAPILogsEmptySentenceFitsAt80(t *testing.T) {
	m := press(t, sizedModel(t, 80, 24), "9")
	view := ansi.Strip(m.View().Content)
	if strings.Contains(view, "…") && strings.Contains(view, "Requests appear") {
		t.Fatalf("the API Logs empty sentence is cut at 80x24:\n%s", view)
	}
	if !strings.Contains(view, "Requests appear here as they happen") {
		t.Fatalf("empty sentence missing:\n%s", view)
	}
}

func TestEmptyModelPickerSaysNoMatch(t *testing.T) {
	m := press(t, sizedModel(t, 110, 32), "3")
	m = press(t, m, "m")
	if !m.modelPicking {
		t.Fatal("setup: model picker did not open")
	}
	var tm tea.Model = m
	for _, k := range []string{"/", "z", "z", "z", "z"} {
		var cmd tea.Cmd
		tm, cmd = tm.Update(key(k))
		for _, msg := range collectMsgs(cmd) {
			tm, _ = tm.Update(msg)
		}
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "No items.") {
		t.Fatalf("empty picker is blank:\n%s", view)
	}
}

func TestPaletteDropsRowHintsOneAtATime(t *testing.T) {
	m := sizedModel(t, 80, 24)
	m.paletteOpen = true
	m.paletteQuery = ""
	m.populatePalette()
	view := ansi.Strip(m.View().Content)
	// "Edit model DSL" cannot fit "e (goes to Model)" at 80 columns, but its
	// key still fits; it must not lose the whole hint.
	for _, ln := range strings.Split(view, "\n") {
		if strings.Contains(ln, "Edit model DSL") {
			if !strings.Contains(ln, " e ") {
				t.Fatalf("the row dropped its whole hint: %q", ln)
			}
			return
		}
	}
	t.Fatalf("row missing:\n%s", view)
}
