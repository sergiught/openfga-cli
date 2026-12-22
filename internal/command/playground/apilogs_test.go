package playground

import (
	"image/color"
	"net/http"
	"regexp"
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
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestAPILogTabAtMapsClickToTab(t *testing.T) {
	m := apiLogModel(sampleEntry())
	bx, by := m.sh.MainBodyOrigin()
	w, _ := m.contentSize()
	rx := bx + apiLogListWidth(w) + detailGutter + apiLogCardPad
	y := by + 4 // base-URL header + title + rule + status line precede the strip

	if i, ok := m.apiLogTabAt(rx, y); !ok || i != 0 {
		t.Fatalf("click on first tab = (%d,%v), want (0,true)", i, ok)
	}
	// Third tab ("Resp Headers") sits past "Req Headers" and "Req Body" and their
	// two-space separators.
	x3 := rx + len("Req Headers") + 2 + len("Req Body") + 2
	if i, ok := m.apiLogTabAt(x3, y); !ok || i != 2 {
		t.Fatalf("click on third tab = (%d,%v), want (2,true)", i, ok)
	}
	if _, ok := m.apiLogTabAt(rx, y-1); ok {
		t.Fatal("a click above the strip must not hit a tab")
	}
	if _, ok := m.apiLogTabAt(bx, y); ok {
		t.Fatal("a click over the list pane must not hit a tab")
	}
}

// On a narrow terminal the tab strip needs a second row. Those labels are drawn
// and must be clickable: hit-testing a fixed single row left them dead.
func TestAPILogTabAtMapsClickOnAWrappedRow(t *testing.T) {
	m := apiLogModel(sampleEntry())
	m.sh.SetSize(93, 30) // narrow enough that the 46-column strip wraps
	m.refreshAPILogVP()

	bx, by := m.sh.MainBodyOrigin()
	w, _ := m.contentSize()
	lw := apiLogListWidth(w)
	rows := apiLogTabLayout(apiLogInnerW(w))
	if len(rows) < 2 {
		t.Fatalf("expected the strip to wrap at this width, got %d row(s)", len(rows))
	}

	// The first label of the second row.
	second := rows[1][0]
	rx := bx + lw + detailGutter + apiLogCardPad
	if i, ok := m.apiLogTabAt(rx, by+5); !ok || i != second {
		t.Fatalf("click on the wrapped row = (%d,%v), want (%d,true)", i, ok, second)
	}
	// A row past the end of the strip still misses.
	if _, ok := m.apiLogTabAt(rx, by+4+len(rows)); ok {
		t.Error("a click below the last strip row must not hit a tab")
	}
}

func TestAPILogOriginLabelShowsActiveProfileOnly(t *testing.T) {
	m := apiLogModel()
	m.cli = &cli.CLI{Config: &config.Config{
		Active: "local",
		Profiles: map[string]config.Profile{
			"default": {APIURL: "http://localhost:8080"},
			"local":   {APIURL: "http://localhost:8080"},
		},
	}}

	label := m.apiLogOriginLabel(apilog.Entry{URL: "http://localhost:8080/stores/1/check"})

	if strings.Contains(label, "default") {
		t.Fatalf("label %q should not include other profiles that share the origin", label)
	}
	if !strings.Contains(label, "local") {
		t.Fatalf("label %q should name the active profile", label)
	}
}

func TestAPILogsSectionRegistered(t *testing.T) {
	if int(secAPILogs) != int(secTestResults)+1 {
		t.Fatalf("secAPILogs must follow secTestResults, got %d", secAPILogs)
	}
	if len(sectionNames) != int(secAPILogs)+1 {
		t.Fatalf("sectionNames has %d entries, want %d", len(sectionNames), int(secAPILogs)+1)
	}
	if sectionNames[secAPILogs] != "API Logs" {
		t.Fatalf("sectionNames[secAPILogs] = %q", sectionNames[secAPILogs])
	}
}

// apiLogModel builds a Model wired with a recorder pre-loaded with entries,
// on the API Logs section, with its detail viewport refreshed.
func apiLogModel(entries ...apilog.Entry) Model {
	sh := shell.New()
	sh.SetSize(120, 30)
	rec := apilog.NewRecorder(apiLogHistory)
	for _, e := range entries {
		rec.Add(e)
	}
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs}
	m.refreshAPILogVP()
	return m
}

func sampleEntry() apilog.Entry {
	h := http.Header{}
	h.Set("Authorization", "Bearer ***redacted***")
	return apilog.Entry{
		Time:        time.Date(2026, 7, 14, 14, 22, 1, 0, time.UTC),
		Method:      "POST",
		URL:         "https://api.example/stores/1/check",
		ReqHeaders:  h,
		ReqBody:     []byte(`{"tuple_key":{"user":"user:1"}}`),
		Status:      200,
		StatusText:  "200 OK",
		RespHeaders: h,
		RespBody:    []byte(`{"allowed":true}`),
		Elapsed:     18 * time.Millisecond,
		RequestID:   "req-123",
	}
}

func TestAPILogsEmptyState(t *testing.T) {
	m := apiLogModel()
	body := m.apiLogsBody()
	if !strings.Contains(body, "No API calls yet") {
		t.Fatalf("expected empty-state message, got:\n%s", body)
	}
}

func TestAPILogsBodyShowsRowAndDetail(t *testing.T) {
	m := apiLogModel(sampleEntry())
	body := m.apiLogsBody()
	for _, want := range []string{"POST", "/stores/1/check", "200"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
}

func TestAPILogSectionBodyToggleCompact(t *testing.T) {
	e := sampleEntry()
	pretty := ansi.Strip(apiLogSection(e, true, 3)) // Resp Body tab
	if !strings.Contains(pretty, "{\n") {
		t.Fatalf("pretty output should contain indented JSON:\n%s", pretty)
	}
	raw := ansi.Strip(apiLogSection(e, false, 3))
	if !strings.Contains(raw, `{"allowed":true}`) {
		t.Fatalf("raw output should keep compact JSON:\n%s", raw)
	}
}

func TestAPILogRenderingSanitizesTerminalControls(t *testing.T) {
	attack := "\x1b]52;c;YXR0YWNr\x07"
	if got := renderBody([]byte("before"+attack+"after"), false); strings.Contains(got, attack) || strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("renderBody retained terminal controls: %q", got)
	}
	headers := http.Header{"X-Test": {"before" + attack + "after"}}
	if got := renderHeaders(headers); strings.Contains(got, attack) || strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("renderHeaders retained terminal controls: %q", got)
	}
}

func TestAPILogDetailHeaderShowsTabStrip(t *testing.T) {
	header := ansi.Strip(apiLogDetailHeader(sampleEntry(), 0, 80))
	for _, want := range apiLogTabs {
		if !strings.Contains(header, want) {
			t.Fatalf("detail header should list sub-section tab %q:\n%s", want, header)
		}
	}
}

// The full strip is wider than a narrow detail pane, so it has to wrap — and
// every label must survive the wrap rather than being clipped.
func TestAPILogTabStripWrapsWithoutLosingLabels(t *testing.T) {
	const narrow = 45
	strip := ansi.Strip(apiLogTabStrip(0, narrow))
	lines := strings.Split(strip, "\n")
	if len(lines) < 2 {
		t.Fatalf("strip should wrap at width %d, got one line: %q", narrow, strip)
	}
	for _, want := range apiLogTabs {
		if !strings.Contains(strip, want) {
			t.Errorf("wrapped strip dropped tab %q:\n%s", want, strip)
		}
	}
	for i, ln := range lines {
		if w := lipgloss.Width(ln); w > narrow {
			t.Errorf("row %d is %d columns wide, want at most %d: %q", i, w, narrow, ln)
		}
	}
}

func TestAPILogTabCyclesSections(t *testing.T) {
	m := apiLogModel(sampleEntry())
	if m.apiLogTab != 0 {
		t.Fatalf("default tab should be 0, got %d", m.apiLogTab)
	}
	m = pressAPILog(m, "tab")
	if m.apiLogTab != 1 {
		t.Fatalf("tab should advance to 1, got %d", m.apiLogTab)
	}
	m = pressAPILog(m, "shift+tab")
	m = pressAPILog(m, "shift+tab")
	if m.apiLogTab != len(apiLogTabs)-1 {
		t.Fatalf("shift+tab should wrap to the last tab, got %d", m.apiLogTab)
	}
}

func TestAPILogTabSwitchesViewportContent(t *testing.T) {
	m := apiLogModel(sampleEntry())
	if v := m.apiLogVP.View(); !strings.Contains(v, "Authorization") {
		t.Fatalf("Req Headers tab should show request headers:\n%s", v)
	}
	m = pressAPILog(m, "tab") // Req Body
	m = pressAPILog(m, "tab") // Resp Headers
	m = pressAPILog(m, "tab") // Resp Body
	if v := m.apiLogVP.View(); !strings.Contains(v, "allowed") {
		t.Fatalf("Resp Body tab should show the response body:\n%s", v)
	}
}

func TestAPILogsBodyMarksSelectedRow(t *testing.T) {
	// The selected row carries a thick left bar (lipgloss ThickBorder) so it is
	// unambiguous which entry is selected.
	m := apiLogModel(sampleEntry(), sampleEntry())
	if body := m.apiLogsBody(); !strings.Contains(body, "┃") {
		t.Fatalf("expected the selected row to be marked with a bar:\n%s", body)
	}
}

func TestStatusStyleByClass(t *testing.T) {
	if statusStyle(200).Render("x") != style.Success.Render("x") {
		t.Error("2xx should use the Success (green) style")
	}
	if statusStyle(301).Render("x") != style.Success.Render("x") {
		t.Error("3xx should use the Success style")
	}
	if statusStyle(404).Render("x") != style.Warn.Render("x") {
		t.Error("4xx should use the Warn style")
	}
	if statusStyle(500).Render("x") != style.Failure.Render("x") {
		t.Error("5xx should use the Failure style")
	}
}

func TestAPILogStatusLine(t *testing.T) {
	// The status label is bold and the status text is present and color-coded
	// (green for 2xx) — assert the structure on the ANSI-stripped output.
	line := ansi.Strip(apiLogStatusLine(sampleEntry()))
	if !strings.Contains(line, "Status: 200 OK") {
		t.Fatalf("expected a 'Status: 200 OK' line:\n%s", line)
	}
}

func TestAPILogRightArrowScrollsSelectedURL(t *testing.T) {
	sh := shell.New()
	sh.SetSize(80, 20)
	rec := apilog.NewRecorder(apiLogHistory)
	rec.Add(apilog.Entry{
		Method: "POST", Status: 200, StatusText: "200 OK",
		URL: "https://api.example.com/stores/01/a/very/long/path/that/is/truncated/in/the/list/check",
	})
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs}
	m.refreshAPILogVP()

	before := ansi.Strip(m.apiLogList(rec.Snapshot(), 0, 50, 3))
	m = pressAPILog(m, "right")
	if m.apiLogHScroll == 0 {
		t.Fatal("right arrow should increase the horizontal scroll offset")
	}
	if after := ansi.Strip(m.apiLogList(rec.Snapshot(), 0, 50, 3)); after == before {
		t.Fatalf("the selected URL should shift on horizontal scroll:\n%q\n%q", before, after)
	}
	// left arrow clamps at 0.
	m = pressAPILog(m, "left")
	m = pressAPILog(m, "left")
	if m.apiLogHScroll != 0 {
		t.Fatalf("left arrow should clamp the offset at 0, got %d", m.apiLogHScroll)
	}
}

func TestAPILogDetailTitleUsesPathNotFullURL(t *testing.T) {
	rec := apilog.NewRecorder(apiLogHistory)
	rec.Add(apilog.Entry{Method: "POST", URL: "https://api.example.com/stores/1/check", Status: 200, StatusText: "200 OK"})
	sh := shell.New()
	sh.SetSize(120, 20)
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs}
	m.refreshAPILogVP()
	body := ansi.Strip(m.apiLogsBody())
	if !strings.Contains(body, "/stores/1/check") {
		t.Fatalf("expected the path in the detail:\n%s", body)
	}
	if strings.Contains(body, "https://") {
		t.Fatalf("full URL should not appear (the base URL is a separate header):\n%s", body)
	}
}

func TestAPILogJKScrollDetail(t *testing.T) {
	sh := shell.New()
	sh.SetSize(80, 8)
	rec := apilog.NewRecorder(apiLogHistory)
	big := `{"objects":[` + strings.Repeat(`"document:xxxxxxxxxxxxxxxxxxxx",`, 60) + `"end"]}`
	rec.Add(apilog.Entry{
		Method: "POST", URL: "https://api.example/list", Status: 200, StatusText: "200 OK",
		RespBody: []byte(big),
	})
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs}
	m.refreshAPILogVP()
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab") // Resp Body (overflows)
	if m.apiLogVP.TotalLineCount() <= m.apiLogVP.Height() {
		t.Fatal("content fits; nothing to scroll")
	}
	m = pressAPILog(m, "J") // scroll down
	off := m.apiLogVP.YOffset()
	if off == 0 {
		t.Fatal("j should scroll the detail down")
	}
	m = pressAPILog(m, "K") // scroll up
	if m.apiLogVP.YOffset() >= off {
		t.Fatal("k should scroll the detail up")
	}
}

func TestAPILogHelpAndFooterAdvertiseKeys(t *testing.T) {
	m := apiLogModel(sampleEntry())
	help := ansi.Strip(m.helpBody())
	for _, want := range []string{"cycle detail section", "scroll section", "clear the log"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help overlay should describe %q:\n%s", want, help)
		}
	}
	m.focus = shell.FocusPanel
	m.apiLogTab = apiLogTabRespBody
	footer := strings.Join(m.statusKeys(), " ")
	for _, want := range []string{"tab section", "J/K scroll", "v raw/pretty", "x clear"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("footer should advertise %q: %s", want, footer)
		}
	}
	if strings.Contains(footer, "c fmt") {
		t.Fatalf("footer still advertises the unbound c key: %s", footer)
	}
}

func TestAPILogWheelScrollsDetailBody(t *testing.T) {
	sh := shell.New()
	sh.SetSize(100, 10)
	rec := apilog.NewRecorder(apiLogHistory)
	big := `{"objects":[` + strings.Repeat(`"document:xxxxxxxxxxxxxxxxxxxx",`, 60) + `"end"]}`
	rec.Add(apilog.Entry{
		Method: "POST", URL: "https://api.example/list", Status: 200, StatusText: "200 OK",
		RespBody: []byte(big),
	})
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs}
	m.refreshAPILogVP()
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab") // Resp Body (overflows)
	if m.apiLogVP.TotalLineCount() <= m.apiLogVP.Height() {
		t.Skip("content fits; nothing to scroll")
	}
	bx, by := m.sh.MainBodyOrigin()
	w, _ := m.contentSize()
	x := bx + apiLogListWidth(w) + detailGutter + 2 // into the detail pane
	nm, _ := m.handleWheel(tea.MouseWheelMsg{X: x, Y: by + 2, Button: tea.MouseWheelDown})
	m = nm.(Model)
	if m.apiLogVP.YOffset() == 0 {
		t.Fatal("wheel over the detail pane should scroll the body")
	}
}

func TestAPILogCompactBodyWraps(t *testing.T) {
	sh := shell.New()
	sh.SetSize(120, 12)
	rec := apilog.NewRecorder(apiLogHistory)
	long := `{"a":"` + strings.Repeat("x", 300) + `"}` // one very long line
	rec.Add(apilog.Entry{
		Method: "POST", URL: "https://api.example/check", Status: 200, StatusText: "200 OK",
		RespBody: []byte(long),
	})
	m := Model{sh: sh, recorder: rec, apiLogPretty: false, section: secAPILogs} // compact
	m.refreshAPILogVP()
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab") // Resp Body
	if n := m.apiLogVP.TotalLineCount(); n < 2 {
		t.Fatalf("a long compact body should soft-wrap to multiple lines, got %d", n)
	}
}

func TestAPILogPageDownScrollsDetail(t *testing.T) {
	sh := shell.New()
	sh.SetSize(80, 8) // small height so the section overflows the viewport
	rec := apilog.NewRecorder(apiLogHistory)
	big := `{"objects":[` + strings.Repeat(`"document:xxxxxxxxxxxxxxxxxxxx",`, 60) + `"end"]}`
	rec.Add(apilog.Entry{
		Method: "POST", URL: "https://api.example/list", Status: 200, StatusText: "200 OK",
		RespBody: []byte(big),
	})
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs}
	m.refreshAPILogVP()
	// Move to the Resp Body tab, whose big pretty-printed body overflows.
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	if m.apiLogVP.TotalLineCount() <= m.apiLogVP.Height() {
		t.Fatal("content fits in the viewport; nothing to scroll")
	}
	m = pressAPILog(m, "f")
	if m.apiLogVP.YOffset() == 0 {
		t.Fatal("f should scroll the detail viewport")
	}
}

func pressAPILog(m Model, key string) Model {
	nm, _ := m.handleSectionKey(key, tea.KeyPressMsg{})
	return nm.(Model)
}

func TestAPILogKeysNavigateSelectToggleClear(t *testing.T) {
	m := apiLogModel(sampleEntry(), sampleEntry()) // two entries; sel starts at 0 (newest)

	// down moves toward older entries (sel++)
	m = pressAPILog(m, "down")
	if m.apiLogSel != 1 {
		t.Fatalf("down: apiLogSel = %d, want 1", m.apiLogSel)
	}
	// up moves back toward newest (sel--)
	m = pressAPILog(m, "up")
	if m.apiLogSel != 0 {
		t.Fatalf("up: apiLogSel = %d, want 0", m.apiLogSel)
	}
	// down cannot pass the oldest
	m = pressAPILog(m, "down")
	m = pressAPILog(m, "down")
	if m.apiLogSel != 1 {
		t.Fatalf("down clamp: apiLogSel = %d, want 1", m.apiLogSel)
	}
	// v toggles pretty
	before := m.apiLogPretty
	m = pressAPILog(m, "v")
	if m.apiLogPretty == before {
		t.Fatal("v should toggle apiLogPretty")
	}
	// x clears history
	m = pressAPILog(m, "x")
	if len(m.recorder.Snapshot()) != 0 {
		t.Fatal("x should clear the recorder")
	}
	if m.apiLogSel != 0 {
		t.Fatalf("x should reset selection, got %d", m.apiLogSel)
	}
}

func TestAPILogKeysNilRecorderNoPanic(t *testing.T) {
	sh := shell.New()
	sh.SetSize(120, 30)
	m := Model{sh: sh, section: secAPILogs} // no recorder wired

	// A nil recorder must not panic on any recorder-touching key.
	for _, key := range []string{"x", "down", "up", "c"} {
		nm, _ := m.handleSectionKey(key, tea.KeyPressMsg{})
		if nm == nil {
			t.Fatalf("handleSectionKey(%q) returned nil model", key)
		}
	}
}

// The detail card is unboxed (title, rule, content) exactly as tall as the pane, and a list row
// never wraps its status code onto a second line, at any width.
func TestAPILogsBodyFitsThePaneAtEveryWidth(t *testing.T) {
	for _, width := range []int{84, 93, 120} {
		m := apiLogModel(sampleEntry(), sampleEntry())
		m.sh.SetSize(width, 30)
		m.refreshAPILogVP()
		w, h := m.contentSize()
		lines := strings.Split(ansi.Strip(m.apiLogsBody()), "\n")
		if len(lines) != h {
			t.Errorf("width %d: body is %d rows, pane is %d", width, len(lines), h)
		}
		var rule bool
		for _, l := range lines {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d: row is %d wide, pane is %d: %q", width, lipgloss.Width(l), w, l)
			}
			rule = rule || strings.Contains(l, "────")
			if strings.ContainsAny(l, "╭╮╰╯") {
				t.Errorf("width %d: the detail card must not be boxed: %q", width, l)
			}
		}
		if !rule {
			t.Errorf("width %d: the detail card has no rule under its title:\n%s", width, strings.Join(lines, "\n"))
		}
		for _, l := range lines {
			if strings.Contains(l, "POST") && !strings.Contains(l, "200") && !strings.Contains(l, "status") { // the list header shares a row with the card title
				t.Errorf("width %d: the status code wrapped off its row: %q", width, l)
			}
		}
	}
}

// However narrow the list pane gets, a row stays within its width: the
// timestamp gives way before the status code wraps onto a second line.
func TestAPILogRowNeverExceedsItsWidth(t *testing.T) {
	for width := 12; width <= 40; width++ {
		row := apiLogRow(sampleEntry(), width, 0)
		if got := lipgloss.Width(row); got > width {
			t.Errorf("width %d: row is %d wide: %q", width, got, ansi.Strip(row))
		}
	}
	if row := ansi.Strip(apiLogRow(sampleEntry(), 16, 0)); !strings.Contains(row, "200") {
		t.Errorf("the status code is lost on a narrow row: %q", row)
	}
}

func TestMidElide(t *testing.T) {
	for in, want := range map[string]string{
		"01MA55ABCDEFGHJKMNPQRSGB9Q": "01MA55…GB9Q",
		"":                           "",
		"store-1":                    "store-1",
		"01234567890":                "01234567890",
		"012345678901":               "012345…8901",
	} {
		if got := midElide(in); got != want {
			t.Errorf("midElide(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPILogRowElidesStoreIDsInThePath(t *testing.T) {
	e := sampleEntry()
	e.URL = "https://api.example/stores/01MA55ABCDEFGHJKMNPQRSGB9Q/check"
	row := ansi.Strip(apiLogRow(e, 80, 0))
	if !strings.Contains(row, "/stores/01MA55…GB9Q/check") || strings.Contains(row, "ABCDEFGHJK") {
		t.Errorf("row must show the elided store ID: %q", row)
	}
}

func TestAPILogRowColoursTheMethodByVerb(t *testing.T) {
	for _, tc := range []struct {
		method string
		want   color.Color
	}{{"GET", style.Info}, {"POST", style.Orange}, {"PUT", style.Amber}, {"PATCH", style.Amber}, {"DELETE", style.Red}} {
		want := lipgloss.NewStyle().Foreground(tc.want).Render(tc.method)
		e := sampleEntry()
		e.Method = tc.method
		if got := apiLogRow(e, 80, 0); !strings.Contains(got, want) {
			t.Errorf("%s not coloured as expected: %q", tc.method, got)
		}
	}
}

func TestElideULIDsLeavesLongerRunsAlone(t *testing.T) {
	long := strings.Repeat("A", 30)
	if got := elideULIDs("/stores/" + long); got != "/stores/"+long {
		t.Errorf("a 30-char run was partly elided: %q", got)
	}
	if got := elideULIDs("/stores/01MA55ABCDEFGHJKMNPQRSGB9Q/check"); got != "/stores/01MA55…GB9Q/check" {
		t.Errorf("a real ULID was not elided: %q", got)
	}
}

func TestAPILogInactiveTabsAreMuted(t *testing.T) {
	strip := apiLogTabStrip(0, 120)
	want := lipgloss.NewStyle().Foreground(style.Muted).Render(apiLogTabs[1])
	if !strings.Contains(strip, want) {
		t.Errorf("inactive tab %q is not rendered in style.Muted: %q", apiLogTabs[1], strip)
	}
}

// The request list opens with a faint header naming the columns in the order
// the rows use them.
func TestAPILogsHasColumnHeader(t *testing.T) {
	m := apiLogModel(sampleEntry())
	w, h := m.contentSize()
	entries := m.recorder.Snapshot()
	out := m.apiLogList(entries, 0, apiLogListWidth(w), h)
	lines := strings.Split(out, "\n")
	plain := ansi.Strip(lines[0])
	last := -1
	for _, col := range []string{"time", "method", "path", "status"} {
		i := strings.Index(plain, col)
		if i <= last {
			t.Fatalf("header %q does not list %q after position %d", plain, col, last)
		}
		last = i
	}
	fr := style.Faint.Render("x")
	if sgr := fr[:strings.Index(fr, "x")]; !strings.Contains(lines[0], sgr) {
		t.Errorf("header is not faint (want prefix %q): %q", sgr, lines[0])
	}
	if !strings.Contains(ansi.Strip(lines[1]), "POST") {
		t.Errorf("first request row should follow the header: %q", lines[1])
	}
}

func TestAPILogCursorBarFollowsTheme(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	th, _ := theme.GetVariant("dracula", true)
	style.Apply(th)
	want := lipgloss.NewStyle().Foreground(style.Primary).Render("┃")
	want, _, _ = strings.Cut(want, "┃")
	if got := apiLogRowSelectedStyle().Render("row"); !strings.Contains(got, want) {
		t.Errorf("API Logs cursor bar %q lacks the active accent %q", got, want)
	}
}

const (
	elideStore = "01MA55ABCDEFGHJKMNPQRSGB9Q"
	elideObj   = "01MA8AABCDEFGHJKMNPQRS4EDA"
)

var elideEndpoints = []string{
	"/stores/" + elideStore + "/check",
	"/stores/" + elideStore + "/read",
	"/stores/" + elideStore + "/list-objects",
	"/stores/" + elideStore + "/authorization-models",
	"/stores/" + elideStore + "/authorization-models/" + elideObj,
	"/stores/" + elideStore + "/assertions/" + elideObj,
	"/stores/" + elideStore + "/changes?type=document&page_size=50",
}

func TestAPILogPathElision(t *testing.T) {
	type row struct {
		path  string
		width int
		want  string
	}
	var rows []row
	add := func(i, w int, want string) { rows = append(rows, row{elideEndpoints[i], w, want}) }
	add(0, 80, "/stores/01MA55…GB9Q/check")
	add(0, 20, "…s/01MA55…GB9Q/check")
	add(0, 28, "/stores/01MA55…GB9Q/check")
	add(1, 20, "…es/01MA55…GB9Q/read")
	add(2, 20, "…/list-objects")
	add(3, 80, "/stores/01MA55…GB9Q/authorization-models")
	add(3, 48, "/stores/01MA55…GB9Q/authorization-models")
	add(3, 36, "…es/01MA55…GB9Q/authorization-models")
	add(3, 28, "…/authorization-models")
	add(3, 20, "…uthorization-models")
	add(4, 80, "/stores/01MA55…GB9Q/authorization-models/01MA8A…4EDA")
	add(4, 48, "…es/01MA55…GB9Q/authorization-models/01MA8A…4EDA")
	add(4, 36, "…/authorization-models/01MA8A…4EDA")
	add(4, 28, "…rization-models/01MA8A…4EDA")
	add(4, 20, "…-models/01MA8A…4EDA")
	add(5, 80, "/stores/01MA55…GB9Q/assertions/01MA8A…4EDA")
	add(5, 36, "…/01MA55…GB9Q/assertions/01MA8A…4EDA")
	add(5, 28, "…/assertions/01MA8A…4EDA")
	add(5, 20, "…ertions/01MA8A…4EDA")
	add(6, 80, "/stores/01MA55…GB9Q/changes?type=document&page_size=50")
	add(6, 48, "/stores/01MA55…GB9Q/changes?type=document&page_…")
	add(6, 36, "/stores/01MA55…GB9Q/changes?type=do…")
	add(6, 28, "…tores/01MA55…GB9Q/changes?…")
	add(6, 20, "…/changes?…")
	for _, r := range rows {
		got := apiLogElidePath(r.path, r.width)
		if got != r.want {
			t.Errorf("%q at %d: got %q want %q", r.path, r.width, got, r.want)
		}
		if lipgloss.Width(got) > r.width {
			t.Errorf("%q at %d: %d cells: %q", r.path, r.width, lipgloss.Width(got), got)
		}
	}
	if got := apiLogElidePath("/stores/"+elideStore+"/日本語日本語日本語", 14); lipgloss.Width(got) > 14 {
		t.Errorf("wide characters overshoot: %q is %d cells", got, lipgloss.Width(got))
	}
	if got := apiLogElidePath("/x", 0); got != "" {
		t.Errorf("width 0: %q", got)
	}
}

// Every path column the row can be given at the smallest terminal (40 columns:
// list 37, rows 35, status 3+1, timestamp kept only while the path keeps
// apiLogMinPathW) is at least apiLogMinPathW, so the property holds from there.
func TestAPILogPathElisionProperties(t *testing.T) {
	shortRE := regexp.MustCompile(`[0-9A-Z]{6}…[0-9A-Z]{4}`)
	ids := []string{elideStore, elideObj}
	for w := apiLogMinPathW; w <= 80; w++ {
		seen := map[string]string{}
		for _, p := range elideEndpoints {
			got := apiLogElidePath(p, w)
			if lipgloss.Width(got) > w {
				t.Errorf("w=%d %q: %d cells", w, got, lipgloss.Width(got))
			}
			if strings.Contains(got, "……") {
				t.Errorf("w=%d %q: adjacent ellipses", w, got)
			}
			stripped := shortRE.ReplaceAllString(got, "")
			for _, id := range ids {
				for n := 4; n <= len(id); n++ {
					for i := 0; i+n <= len(id); i++ {
						if strings.Contains(stripped, id[i:i+n]) && n >= 6 {
							t.Errorf("w=%d %q: fragment %q of an ID", w, got, id[i:i+n])
						}
					}
				}
			}
			// only a short-ID ellipsis, a leading one and a cut query's trailing one
			if n := strings.Count(stripped, "…"); n > 2 {
				t.Errorf("w=%d %q: %d stray ellipses", w, got, n)
			}
			// uniqueness is only demanded where the tail can tell kinds apart
			if w >= 20 {
				if prev, dup := seen[got]; dup {
					t.Errorf("w=%d: %q and %q both give %q", w, prev, p, got)
				}
				seen[got] = p
			}
		}
	}
}

func TestAPILogBodyWrapKeepsIndent(t *testing.T) {
	long := `{"continuation_token":"` + strings.Repeat("abcdefghij", 20) + `"}`
	m := apiLogModel(apilog.Entry{
		Method: "POST", URL: "https://api.example/read", Status: 200, StatusText: "200 OK",
		RespBody: []byte(long),
	})
	m.sh.SetSize(80, 30)
	m.apiLogTab = apiLogTabRespBody
	m.refreshAPILogVP()
	lines := strings.Split(ansi.Strip(m.apiLogVP.View()), "\n")
	cont := 0
	for _, l := range lines {
		if strings.Contains(l, "abcdefghij") && !strings.Contains(l, "continuation_token") {
			cont++
			if !strings.HasPrefix(l, "  ") {
				t.Errorf("continuation row starts at column 0: %q", l)
			}
		}
	}
	if cont == 0 {
		t.Fatalf("expected wrapped continuation rows:\n%s", strings.Join(lines, "\n"))
	}
}

func TestAPILogRawPrettyHintOnlyOnBodies(t *testing.T) {
	const hint = "v raw/pretty"
	for _, tc := range []struct {
		tab  int
		want bool
	}{{0, false}, {apiLogTabReqBody, true}, {2, false}, {apiLogTabRespBody, true}} {
		wide := apiLogModel(sampleEntry())
		wide.focus, wide.apiLogTab = shell.FocusPanel, tc.tab
		if got := strings.Contains(strings.Join(wide.statusKeys(), " | "), hint); got != tc.want {
			t.Errorf("wide footer tab %d: hint present=%v want %v", tc.tab, got, tc.want)
		}
		narrow := apiLogModel(sampleEntry())
		narrow.focus, narrow.detailFull, narrow.apiLogTab = shell.FocusPanel, true, tc.tab
		narrow.sh.SetSize(70, 30)
		if !narrow.detailShown() {
			t.Fatal("fixture does not show the narrow detail")
		}
		if got := strings.Contains(footerStateText(narrow), hint); got != tc.want {
			t.Errorf("narrow footer tab %d: hint present=%v want %v", tc.tab, got, tc.want)
		}
	}
}
