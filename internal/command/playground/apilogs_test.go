package playground

import (
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

func TestAPILogTabsAnswerToAPress(t *testing.T) {
	// The narrower window wraps the strip onto a second row.
	for _, size := range [][2]int{{150, 42}, {44, 30}, {40, 30}} {
		m := playground(t, size[0], size[1])
		m.recorder = apilog.NewRecorder(apiLogHistory)
		m.recorder.Add(sampleEntry())
		m = clickID(t, m, nav(secAPILogs))
		if m.splitNarrow() {
			m.openPanel()
		}
		for i := len(apiLogTabs) - 1; i >= 0; i-- {
			id := "do:tab:" + strconv.Itoa(i)
			view := strings.Split(seen(m), "\n")
			r, ok := m.sh.Regions().Find(id)
			require.True(t, ok, "no %s at %v\n%s", id, size, seen(m))
			assert.Contains(t, []string{apiLogTabs[i], apiLogShortTabs[i], apiLogTightTabs[i], apiLogPairTabs[i]}, strings.TrimSpace(ansi.Cut(view[r.Y], r.X, r.X+r.W)))
			m = clickID(t, m, id)
			assert.Equal(t, i, m.apiLogTab)
		}

		view := seen(m)
		first, _ := m.sh.Regions().Find("do:tab:0")
		last, _ := m.sh.Regions().Find("do:tab:" + strconv.Itoa(len(apiLogTabs)-1))
		if size[0] == 40 {
			require.Greater(t, last.Y, first.Y, "setup: the strip wraps\n%s", view)
		}
		// Above the strip, over the list beside it and below it are no tabs.
		m.apiLogTab = 2
		for _, off := range [][2]int{{first.X, first.Y - 1}, {2, first.Y}, {first.X, last.Y + 1}} {
			m.guard = hit.Repeat{}
			m = pressAt(t, m, off[0], off[1])
			assert.Equal(t, 2, m.apiLogTab, "at %v at %v", off, size)
		}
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
	header := ansi.Strip(apiLogDetailHeader(sampleEntry(), 0, 80, 40))
	for _, want := range apiLogTabs {
		if !strings.Contains(header, want) {
			t.Fatalf("detail header should list sub-section tab %q:\n%s", want, header)
		}
	}
}

// The full strip is wider than a narrow detail pane, so it has to wrap — and
// every label must survive the wrap rather than being clipped.
func TestAPILogTabStripWrapsWithoutLosingLabels(t *testing.T) {
	const narrow = 30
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
	if v := logBody(m); !strings.Contains(v, "Authorization") {
		t.Fatalf("Req Headers tab should show request headers:\n%s", v)
	}
	m = pressAPILog(m, "tab") // Req Body
	m = pressAPILog(m, "tab") // Resp Headers
	m = pressAPILog(m, "tab") // Resp Body
	if v := logBody(m); !strings.Contains(v, "allowed") {
		t.Fatalf("Resp Body tab should show the response body:\n%s", v)
	}
}

func TestAPILogsBodyMarksSelectedRow(t *testing.T) {
	// The selected row carries a left bar so it is unambiguous which entry is
	// selected.
	m := apiLogModel(sampleEntry(), sampleEntry())
	if body := m.apiLogsBody(); !strings.Contains(body, icons.Bar()) {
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
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs, detailFull: true}
	m = pressAPILog(m, "tab")
	for m.apiLogTab != 3 { // Resp Body, which overflows
		m = pressAPILog(m, "tab")
	}
	if !logOverflows(m) {
		t.Fatal("content fits; nothing to scroll")
	}
	m = pressAPILog(m, "J") // scroll down
	off := m.panelOff
	if off == 0 {
		t.Fatal("j should scroll the detail down")
	}
	m = pressAPILog(m, "K") // scroll up
	if m.panelOff >= off {
		t.Fatal("k should scroll the detail up")
	}
}

func TestAPILogHelpAndFooterAdvertiseKeys(t *testing.T) {
	m := apiLogModel(sampleEntry())
	m.focus = shell.FocusPanel // the sidebar has none of these keys
	help := ansi.Strip(m.helpBody())
	for _, want := range []string{"cycle the parts of the details", "scroll section", "clear the log"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help overlay should describe %q:\n%s", want, help)
		}
	}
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
	m := sizedModel(t, 100, 14)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	big := `{"objects":[` + strings.Repeat(`"document:xxxxxxxxxxxxxxxxxxxx",`, 60) + `"end"]}`
	m.recorder.Add(apilog.Entry{
		Method: "POST", URL: "https://api.example/list", Status: 200, StatusText: "200 OK",
		RespBody: []byte(big),
	})
	m.apiLogPretty, m.section, m.focus = true, secAPILogs, shell.FocusPanel
	m.detailFull = true    // the test window is narrow
	for m.apiLogTab != 3 { // Resp Body, which overflows
		m = pressAPILog(m, "tab")
	}
	if !logOverflows(m) {
		t.Fatal("setup: the body fits, so there is nothing to scroll")
	}
	m = feed(t, m, apiLogMsg{}) // the keys above did not go through Update
	if m = wheelID(t, m, "panel", 1); m.panelOff == 0 {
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
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab") // Resp Body
	if n := strings.Count(logBody(m), "\n") + 1; n < 2 {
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
	m := Model{sh: sh, recorder: rec, apiLogPretty: true, section: secAPILogs, detailFull: true}
	// Move to the Resp Body tab, whose big pretty-printed body overflows.
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	m = pressAPILog(m, "tab")
	if !logOverflows(m) {
		t.Fatal("content fits in the viewport; nothing to scroll")
	}
	m = pressAPILog(m, "f")
	if m.panelOff == 0 {
		t.Fatal("f should scroll the detail viewport")
	}
}

// logBody is what scrolls under the panel's tabs.
func logBody(m Model) string {
	w, h := m.panelSize()
	return apiLogsPanel(m, w, h).Body
}

func logOverflows(m Model) bool {
	p := m.sidePanel()
	return p != nil && m.sh.PanelMaxScroll(p) > 0
}

func pressAPILog(m Model, key string) Model {
	nm, _ := m.handleSectionKey(key, keyMsg(key))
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
	// x asks, then clears history
	m = pressAPILog(m, "x")
	if m.confirm == nil || len(m.recorder.Snapshot()) == 0 {
		t.Fatal("x should ask before clearing")
	}
	m.confirm.run(&m)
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
		nm, _ := m.handleSectionKey(key, keyMsg(key))
		if nm == nil {
			t.Fatalf("handleSectionKey(%q) returned nil model", key)
		}
	}
}

// The list is exactly as tall as the pane, and a list row
// never wraps its status code onto a second line, at any width.
func TestAPILogsBodyFitsThePaneAtEveryWidth(t *testing.T) {
	for _, width := range []int{84, 93, 120} {
		m := apiLogModel(sampleEntry(), sampleEntry())
		m.sh.SetSize(width, 30)
		w, h := m.contentSize()
		lines := strings.Split(ansi.Strip(m.apiLogsBody()), "\n")
		if len(lines) != h {
			t.Errorf("width %d: body is %d rows, pane is %d", width, len(lines), h)
		}
		for _, l := range lines {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d: row is %d wide, pane is %d: %q", width, lipgloss.Width(l), w, l)
			}
			if strings.ContainsAny(l, "╭╮╰╯") {
				t.Errorf("width %d: the detail card must not be boxed: %q", width, l)
			}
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
	want := widget.Tab(apiLogTabs[1], false)
	if !strings.Contains(strip, want) {
		t.Errorf("inactive tab %q is not rendered in style.Muted: %q", apiLogTabs[1], strip)
	}
}

// The request list opens with a header naming the columns in the order the rows
// use them, in the style every other list's header has.
func TestAPILogsHasColumnHeader(t *testing.T) {
	m := apiLogModel(sampleEntry())
	w, h := m.contentSize()
	entries := m.recorder.Snapshot()
	out := m.apiLogList(entries, 0, w, h)
	lines := strings.Split(out, "\n")
	plain := ansi.Strip(lines[0])
	last := -1
	for _, col := range []string{"Time", "Method", "Path", "Status"} {
		i := strings.Index(plain, col)
		if i <= last {
			t.Fatalf("header %q does not list %q after position %d", plain, col, last)
		}
		last = i
	}
	hd := style.TableHeader.Render("x")
	if sgr := hd[:strings.Index(hd, "x")]; !strings.Contains(lines[0], sgr) {
		t.Errorf("header is not a list header (want prefix %q): %q", sgr, lines[0])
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
	add(0, 28, "/stores/01MA55…GB9Q/check")
	add(0, 20, "/…/01MA55…GB9Q/check")
	add(1, 20, "/…s/01MA55…GB9Q/read")
	add(2, 20, "/…/list-objects")
	add(3, 80, "/stores/01MA55…GB9Q/authorization-models")
	add(3, 48, "/stores/01MA55…GB9Q/authorization-models")
	add(3, 36, "/stores/…/authorization-models")
	add(3, 28, "/…/authorization-models")
	add(3, 20, "/…thorization-models")
	add(4, 80, "/stores/01MA55…GB9Q/authorization-models/01MA8A…4EDA")
	add(4, 48, "/stores/…/authorization-models/01MA8A…4EDA")
	add(4, 36, "/stores/…rization-models/01MA8A…4EDA")
	add(4, 28, "/…ization-models/01MA8A…4EDA")
	add(4, 20, "/…models/01MA8A…4EDA")
	add(5, 80, "/stores/01MA55…GB9Q/assertions/01MA8A…4EDA")
	add(5, 36, "/stores/…/assertions/01MA8A…4EDA")
	add(5, 28, "/…/assertions/01MA8A…4EDA")
	add(5, 20, "/…rtions/01MA8A…4EDA")
	add(6, 80, "/stores/01MA55…GB9Q/changes?type=document&page_size=50")
	add(6, 48, "/stores/01MA55…GB9Q/changes?type=document&page_…")
	add(6, 36, "/stores/01MA55…GB9Q/changes?type=do…")
	add(6, 28, "/…ores/01MA55…GB9Q/changes?…")
	add(6, 20, "/…/changes?…")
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
	lines := strings.Split(ansi.Strip(logBody(m)), "\n")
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

// longLog is API Logs with n requests whose response bodies overflow the panel,
// at w by h, entered and drawn as the program would.
func longLog(t *testing.T, w, h, n int) Model {
	t.Helper()
	m := playground(t, w, h)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	for i := range n {
		e := logEntry(i)
		e.RespBody = []byte(`{"objects":[` + strings.Repeat(`"document:x",`, 80) + `"end"]}`)
		m.recorder.Add(e)
	}
	return press(t, m, "9")
}

func arrive(t *testing.T, m Model, i int) Model {
	t.Helper()
	m.recorder.Add(logEntry(i))
	return feed(t, m, apiLogMsg{})
}

func TestAPILogColumnsGiveWayToThePath(t *testing.T) {
	for width, want := range map[int]string{
		80: "Time      Method  Path                                    Status  Duration",
		52: "Time      Method  Path                      Status",
		44: "Method  Path                        Status",
	} {
		head := strings.TrimRight(ansi.Strip(apiLogHeader(width)), " ")
		assert.Equal(t, strings.Fields(want), strings.Fields(head), "%d", width)
		assert.LessOrEqual(t, lipgloss.Width(apiLogRow(sampleEntry(), width, 0)), width, "%d", width)
	}
}

func TestAPILogFailedCallsReadWithoutColour(t *testing.T) {
	gone := sampleEntry()
	gone.Status, gone.Err = 0, "connection refused"
	bad := sampleEntry()
	bad.Status = 503
	assert.Contains(t, ansi.Strip(apiLogRow(gone, 80, 0)), "ERR")
	assert.Contains(t, ansi.Strip(apiLogRow(bad, 80, 0)), "503")
}

func TestAPILogWheelMovesTheListNotTheSelection(t *testing.T) {
	for _, size := range panelSizes {
		m := longLog(t, size[0], size[1], 60)
		m = wheelID(t, m, "list:apilog", 2)
		assert.Equal(t, 0, m.apiLogSel, "%v", size)
		assert.Equal(t, 2*wheelRows, m.apiLogTop, "%v", size)
		assert.NotContains(t, seen(m), "POST    /req-59", "the newest row is still listed at %v", size)

		// The next arrow brings the selection back.
		m = press(t, m, "down")
		assert.Equal(t, 1, m.apiLogSel, "%v", size)
		assert.Equal(t, 1, m.apiLogTop, "%v", size)

		_, ok := m.sh.Regions().Find("scrollbar:apilog")
		assert.True(t, ok, "%v: no scrollbar\n%s", size, seen(m))
	}
}

func TestAPILogListScrollbarJumpsAndDrags(t *testing.T) {
	m := longLog(t, 150, 42, 60)
	x, y := regionAt(t, m, "scrollbar:apilog")
	r, _ := m.sh.Regions().Find("scrollbar:apilog")
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m = feed(t, m, tea.MouseMotionMsg{X: x, Y: y + r.H + 5, Button: tea.MouseLeft})
	assert.Equal(t, 60-m.apiLogListRows(), m.apiLogTop)
	assert.Contains(t, seen(m), "/req-00")
	assert.Equal(t, 0, m.apiLogSel)
}

func TestAPILogArrivalsLeaveAReaderInPlace(t *testing.T) {
	// At rest on the newest, the view follows.
	m := longLog(t, 150, 42, 5)
	m = arrive(t, m, 70)
	assert.Equal(t, "/req-70", selectedPath(m))

	for name, read := range map[string]func(Model) Model{
		"selected": func(m Model) Model { return press(t, m, "down") },
		"body":     func(m Model) Model { return press(t, m, "J") },
		"list":     func(m Model) Model { return wheelID(t, m, "list:apilog", 1) },
	} {
		m := read(longLog(t, 150, 42, 60))
		path, off, top := selectedPath(m), m.panelOff, m.apiLogTop
		if name != "list" {
			require.Positive(t, m.apiLogSel+m.panelOff, name)
		}
		row := rowWith(t, m, "/req-4")
		m = arrive(t, m, 70)
		assert.Equal(t, path, selectedPath(m), name)
		assert.Equal(t, off, m.panelOff, name)
		assert.Equal(t, top+1, m.apiLogTop, name)
		assert.Equal(t, row, rowWith(t, m, "/req-4"), name)
	}
}

// rowWith is the first screen row holding text.
func rowWith(t *testing.T, m Model, text string) int {
	t.Helper()
	for i, l := range strings.Split(seen(m), "\n") {
		if strings.Contains(l, text) {
			return i
		}
	}
	t.Fatalf("no %q on screen:\n%s", text, seen(m))
	return 0
}

func TestAPILogPanelScrollsUnderItsTabs(t *testing.T) {
	for _, size := range panelSizes {
		m := longLog(t, size[0], size[1], 3)
		if m.splitNarrow() {
			m = press(t, m, "enter")
		}
		_, before := regionAt(t, m, "do:tab:0")
		require.Contains(t, seen(m), `"objects"`, "%v", size)
		m = wheelID(t, m, "panel", 4)
		require.Positive(t, m.panelOff, "%v", size)
		_, after := regionAt(t, m, "do:tab:0")
		assert.Equal(t, before, after, "%v: the tabs moved", size)
		assert.NotContains(t, seen(m), `"objects"`, "%v", size)

		// The scrollbar reaches the end, and a tab starts at its top.
		x, y := regionAt(t, m, "scrollbar:panel")
		m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		m = feed(t, m, tea.MouseMotionMsg{X: x, Y: size[1] - 1, Button: tea.MouseLeft})
		m = feed(t, m, tea.MouseReleaseMsg{X: x, Y: size[1] - 1, Button: tea.MouseLeft})
		assert.Contains(t, seen(m), `"end"`, "%v", size)
		m = press(t, m, "tab")
		assert.Zero(t, m.panelOff, "%v", size)
	}
}

func TestAPILogClearSaysHowMany(t *testing.T) {
	m := longLog(t, 150, 42, 3)
	for name, open := range map[string]func() Model{
		"key":    func() Model { return press(t, m, "x") },
		"button": func() Model { return clickID(t, m, "key:x") },
	} {
		asked := open()
		require.NotNil(t, asked.confirm, name)
		assert.Contains(t, seen(asked), "Clear the API log?", name)
		assert.Contains(t, seen(asked), "It forgets 3 requests.", name)
	}
}

func TestAPILogClearIsNotOfferedElsewhereForAnEmptyLog(t *testing.T) {
	m := playground(t, 150, 42)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m = press(t, m, "1")
	require.True(t, m.hasRow(), "setup: Profiles has a row")
	clear := actionsOf(secAPILogs)
	for _, a := range clear {
		if a.key == "x" {
			assert.False(t, a.anywhere(m))
		}
	}
}

func TestAPILogKeepsSecretsHidden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answering early lets the client read the captured body while it is
		// still being sent.
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Set-Cookie", "session=s3cret-cookie")
		_, _ = w.Write([]byte(`{"access_token":"s3cret-access"}`))
	}))
	t.Cleanup(srv.Close)
	m := playground(t, 150, 42)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	client := &http.Client{Transport: apilog.Transport(http.DefaultTransport, m.recorder, srv.URL, []string{"X-Gateway-Key"})}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/stores?access_token=s3cret-query", strings.NewReader(`{"client_secret":"s3cret-client"}`))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer s3cret-bearer")
	req.Header.Set("X-Gateway-Key", "s3cret-gateway")
	res, err := client.Do(req)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, res.Body)
	require.NoError(t, res.Body.Close())

	m = press(t, m, "9")
	var all strings.Builder
	for range apiLogTabs {
		all.WriteString(seen(m))
		m = press(t, m, "tab")
	}
	assert.Contains(t, all.String(), "redacted")
	assert.Contains(t, all.String(), "access_token")
	assert.NotContains(t, all.String(), "s3cret")
}

func TestAPILogArrivalsLeaveAnOpenDetail(t *testing.T) {
	for name, c := range map[string]struct {
		w, h int
		read func(*testing.T, Model) Model
	}{
		"narrow, opened":          {80, 24, func(t *testing.T, m Model) Model { return press(t, m, "enter") }},
		"wide, a tab pressed":     {150, 42, func(t *testing.T, m Model) Model { return clickID(t, m, "do:tab:1") }},
		"wide, the panel pressed": {150, 42, func(t *testing.T, m Model) Model { return clickID(t, m, "panel") }},
		"wide, scrolled":          {150, 42, func(t *testing.T, m Model) Model { return press(t, m, "J") }},
	} {
		m := c.read(t, longLog(t, c.w, c.h, 5))
		m = arrive(t, m, 99)
		assert.Equal(t, "/req-04", selectedPath(m), name)
		assert.Contains(t, seen(m), "POST /req-04", name)
		assert.NotContains(t, seen(m), "POST /req-99 ╱", name)
	}
}

func TestAPILogResizeKeepsTheSelectionInView(t *testing.T) {
	m := longLog(t, 150, 42, 100)
	for range 30 {
		m = press(t, m, "down")
	}
	m = feed(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	assert.Regexp(t, `▎ \d\d:\d\d:\d\d +POST +/req-69`, seen(m))
}

func TestAPILogPanelHasTheWholePathAndQuery(t *testing.T) {
	const path = "/stores/01MA55ABCDEFGHJKMNPQRSGB9Q/authorization-models/01MA8AABCDEFGHJKMNPQRS4EDA"
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := playground(t, size[0], size[1])
		m.recorder = apilog.NewRecorder(apiLogHistory)
		e := sampleEntry()
		e.URL = "https://api.example" + path + "?continuation_token=abc123&page_size=50"
		m.recorder.Add(e)
		m = press(t, m, "9")
		if m.splitNarrow() {
			m = press(t, m, "enter")
		}
		w, h := m.panelSize()
		body := ansi.Strip(apiLogsPanel(m, w, h).Body)
		assert.Contains(t, strings.ReplaceAll(body, "\n", ""), path+"?continuation_token=abc123&page_size=50", "%v", size)
		for _, l := range strings.Split(body, "\n") {
			assert.LessOrEqual(t, lipgloss.Width(l), w, "%v", size)
		}
	}
}

func TestAPILogTitleSaysWhenOnlyTheLastAreKept(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}, {40, 10}} {
		m := longLog(t, size[0], size[1], apiLogHistory-1)
		assert.NotContains(t, seen(m), "last 200", "%v", size)
		m = arrive(t, m, 0)
		s := seen(m)
		assert.Contains(t, s, "API Logs", "%v", size)
		assert.Contains(t, s, "Clear", "%v", size)
		assert.Contains(t, regionIDs(m), "key:x", "%v", size)
		assert.Contains(t, s, "last 200", "%v", size)
	}

	// Short of room, the count gives up its word before the button goes.
	m := sized(t, longLog(t, 80, 24, apiLogHistory), 30, 10)
	assert.Equal(t, "200", m.apiLogCount())
}

// The key and a press both change which section is shown.
func TestAPILogTabsSwitchByKeyAndPress(t *testing.T) {
	m := longLog(t, 150, 42, 1)
	require.Equal(t, apiLogTabRespBody, m.apiLogTab, "setup: it opens on the response")
	require.Contains(t, seen(m), `"objects"`)

	m = press(t, m, "tab")
	assert.Zero(t, m.apiLogTab)
	assert.NotContains(t, seen(m), `"objects"`)
	m = press(t, m, "shift+tab")
	assert.Equal(t, apiLogTabRespBody, m.apiLogTab)
	assert.Contains(t, seen(m), `"objects"`)

	m = clickID(t, m, "do:tab:"+strconv.Itoa(apiLogTabReqBody))
	assert.Equal(t, apiLogTabReqBody, m.apiLogTab)
	assert.NotContains(t, seen(m), `"objects"`)
	m = clickID(t, m, "do:tab:"+strconv.Itoa(apiLogTabRespBody))
	assert.Contains(t, seen(m), `"objects"`)
}

func TestAPILogSaysWhenTheOpenRequestDropsOut(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := longLog(t, size[0], size[1], apiLogHistory)
		m = press(t, m, "end")
		if m.splitNarrow() {
			m = press(t, m, "enter")
		}
		require.Contains(t, seen(m), "POST /req-00", "%v", size)
		m = press(t, m, "J")
		m = arrive(t, m, 999)
		m = arrive(t, m, 998)
		assert.Contains(t, seen(m), "has left the log", "%v", size)
		assert.NotContains(t, seen(m), "POST /req-02 ╱", "%v", size)

		// Moving picks a request again.
		m = press(t, m, "up")
		assert.NotContains(t, seen(m), "has left the log", "%v", size)
		assert.Contains(t, seen(m), "POST "+selectedPath(m), "%v", size)
	}
}

func TestAPILogFollowsTheNewestAfterClearingFromAnOpenDetail(t *testing.T) {
	m := press(t, longLog(t, 80, 24, 3), "enter")
	m = press(t, press(t, m, "x"), "y")
	require.Zero(t, m.recorder.Len(), "setup: the log was not cleared")
	m = arrive(t, m, 70)
	m = arrive(t, m, 71)
	assert.Equal(t, "/req-71", selectedPath(m))
	assert.Contains(t, seen(m), "/req-71")
}
