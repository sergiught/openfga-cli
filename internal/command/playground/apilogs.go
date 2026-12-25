package playground

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// apiLogHistory caps how many requests the API Logs view retains per session.
const apiLogHistory = 200

// apiLogHStep is how many columns ←/→ shift the selected row's URL per press.
const apiLogHStep = 6

// apiLogScrollStep is how many lines J/K scroll the body per press.
const apiLogScrollStep = 3

// apiLogURLHeaderLines is how many rows the base-API-URL header above the list
// occupies.
const apiLogURLHeaderLines = 1

// urlPath returns the path of a captured request URL (e.g. /stores/…), or the
// whole string when it can't be parsed. The base URL is shown once above the
// list, so rows and the detail title only need the path.
func urlPath(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		return u.Path
	}
	return raw
}

func urlOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw
	}
	return u.Scheme + "://" + u.Host
}

// apiLogOriginLabel describes the selected entry using the URL captured with
// that request. When the active profile points at that origin its name is
// shown; entries from any other origin fall back to the bare origin.
func (m Model) apiLogOriginLabel(e apilog.Entry) string {
	origin := urlOrigin(e.URL)
	if m.cli == nil {
		return origin
	}
	name := m.cli.Config.ActiveName(m.cli.Overrides)
	p, ok := m.cli.Config.Get(name)
	if !ok {
		return origin
	}
	apiURL := p.APIURL
	if apiURL == "" {
		apiURL = config.DefaultAPIURL
	}
	if urlOrigin(apiURL) == origin {
		return name + " · " + origin
	}
	return origin
}

// apiLogFrame is what the request list last drew: the body row its first entry
// is on, how many entries follow, the first one's place counted from the newest,
// and how many requests had been recorded by then.
type apiLogFrame struct{ top, rows, first, total int }

// apiLogMsg is sent (via Recorder.SetNotify -> program.Send) whenever a new
// request is captured, so the API Logs view re-renders.
type apiLogMsg struct{}

// selectedAPILogPathLen returns the rune length of the selected entry's URL
// path, used to clamp horizontal scrolling so it can't run past the URL's end.
func (m Model) selectedAPILogPathLen(entries []apilog.Entry) int {
	if len(entries) == 0 {
		return 0
	}
	sel := m.apiLogSel
	if sel < 0 {
		sel = 0
	}
	if sel > len(entries)-1 {
		sel = len(entries) - 1
	}
	return len([]rune(urlPath(entries[len(entries)-1-sel].URL)))
}

// apiLogsBody renders the API Logs section: a master list of requests
// (newest first) alongside a detail pane for the current selection.
func (m Model) apiLogsBody() string {
	// m.recorder is nil in tests that build a Model directly via newModel
	// instead of through Run (which always wires one up); treat that the
	// same as an empty history rather than crashing.
	if m.recorder == nil {
		return m.emptyState(icons.I().APILog, "No API calls yet", "Requests appear here as they happen")
	}
	entries, total := m.recorder.Since(0)
	if m.apiLogDrawn != nil {
		*m.apiLogDrawn = apiLogFrame{total: total}
	}
	if len(entries) == 0 {
		return m.emptyState(icons.I().APILog, "No API calls yet", "Requests appear here as they happen")
	}
	w, h := m.contentSize()
	sel := m.apiLogSel
	if sel > len(entries)-1 {
		sel = len(entries) - 1
	}
	if sel < 0 {
		sel = 0
	}
	// The base API URL is shown once above the list, so rows and the detail
	// title only carry the path; that header takes apiLogURLHeaderLines rows.
	list := m.apiLogList(entries, sel, w, h-apiLogURLHeaderLines)
	e := entries[len(entries)-1-sel]
	// m.cli is nil in unit tests that build a Model directly; only production
	// (via Run) has a resolved API URL to show.
	urlHeader := ""
	if m.cli != nil {
		// Indent by 2 so "API" lines up with the list rows' timestamp column
		// (rows reserve 2 columns for the selection bar / padding).
		urlHeader = "  " + style.Faint.Render("API  ") + style.Bold.Render(safeText(m.apiLogOriginLabel(e)))
		if spark := latencySpark(entries, w-lipgloss.Width(urlHeader)-2); spark != "" {
			urlHeader = viz.Spread(urlHeader, spark, w)
		}
	}
	return hit.Area("list:apilog", lipgloss.NewStyle().Width(w).Height(h).Render(ansi.Truncate(urlHeader, w, "…")+"\n"+list))
}

// apiLogsPanel is the selected request: its status line and section tabs, which
// stay, over the section's content, which scrolls.
func apiLogsPanel(m Model, w, _ int) *shell.Panel {
	entries, _ := m.recorder.Since(0)
	if len(entries) == 0 {
		return nil
	}
	if m.apiLogGone {
		return textPanel("Request gone", fmt.Sprintf("That request has left the log.\nOnly the last %d are kept.", apiLogHistory), w)
	}
	e := entries[len(entries)-1-max(min(m.apiLogSel, len(entries)-1), 0)]
	method := safeText(e.Method)
	path := safeText(urlPath(e.URL))
	// The heading's × and a space take the rest of its row.
	short := apiLogElidePath(path, w-lipgloss.Width(method)-3)
	body := m.apiLogContent(e, w)
	// What the heading leaves out is written in full over the content.
	if u, err := url.Parse(e.URL); err == nil && u.RawQuery != "" {
		path += "?" + safeText(u.RawQuery)
	}
	if short != path {
		body = style.Faint.Render(ansi.Hardwrap(path, w, true)) + "\n\n" + body
	}
	return &shell.Panel{
		Title: method + " " + short,
		Head:  style.WrapID(apiLogDetailHeader(e, m.apiLogTab, w), w),
		Body:  body,
	}
}

// apiLogCount is the heading's count. Once the log is full it says that older
// requests are gone. It gives up words, then itself, before a button goes.
func (m Model) apiLogCount() string {
	n := m.recorder.Len()
	count := plural(n, "request")
	if m.sh == nil {
		return count
	}
	room, _ := m.contentSize()
	room -= lipgloss.Width(sectionNames[secAPILogs]) + 2
	for _, b := range m.titleButtons() {
		room -= lipgloss.Width(b.View()) + 2
	}
	if long := "last " + count; n == apiLogHistory && lipgloss.Width(long) <= room {
		return long
	}
	if lipgloss.Width(count) <= room {
		return count
	}
	return ""
}

// apiLogRendered is a body as last coloured and wrapped, and what it was made
// from: that is too much work to repeat on every draw.
type apiLogRendered struct {
	raw    []byte
	pretty bool
	w      int
	theme  string
	out    string
}

// apiLogContent is the open section of e, wrapped to w columns.
func (m Model) apiLogContent(e apilog.Entry, w int) string {
	wrap := func() string {
		return wrapKeepIndent(strings.ReplaceAll(apiLogSection(e, m.apiLogPretty, m.apiLogTab), "\t", "    "), w)
	}
	raw := e.ReqBody
	if m.apiLogTab == apiLogTabRespBody {
		raw = e.RespBody
	}
	c := m.apiLogBody
	if c == nil || e.Err != "" || !m.apiLogTabIsBody() {
		return wrap()
	}
	theme := colorJSON(`{"a":"",1}`) // changes with the colours
	if c.out == "" || c.pretty != m.apiLogPretty || c.w != w || c.theme != theme || !bytes.Equal(c.raw, raw) {
		*c = apiLogRendered{raw: raw, pretty: m.apiLogPretty, w: w, theme: theme, out: wrap()}
	}
	return c.out
}

// apiLogMinPathW is the path columns a row keeps before it stops lining its
// columns up.
const apiLogMinPathW = 8

// apiLogPathRoom is the path columns below which a column is dropped for the
// path's sake: the duration first, then the time.
const apiLogPathRoom = 26

const (
	apiLogTimeW     = 8 // 15:04:05
	apiLogMethodW   = 6 // DELETE
	apiLogStatusW   = 6 // "status", or "200 ×2"
	apiLogDurationW = 8 // "duration"
)

// apiLogColumns is which columns a row of width cells has, and how wide its
// path is.
func apiLogColumns(width int) (withTime, withDuration bool, pathW int) {
	pathW = width - apiLogMethodW - apiLogStatusW - 4
	withTime, withDuration = true, true
	if pathW-apiLogTimeW-apiLogDurationW-4 < apiLogPathRoom {
		withDuration = false
	}
	if !withDuration && pathW-apiLogTimeW-2 < apiLogPathRoom {
		withTime = false
	}
	if withTime {
		pathW -= apiLogTimeW + 2
	}
	if withDuration {
		pathW -= apiLogDurationW + 2
	}
	return withTime, withDuration, pathW
}

// padTo pads s with spaces to w cells.
func padTo(s string, w int) string { return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0)) }

// apiLogRowSelected marks the current row with a thick left bar (mirroring the
// list component's selection treatment); apiLogRowNormal indents other rows to
// match, so the columns stay aligned whether or not a row is selected. The
// selected style is built per render so the bar follows the applied theme
// rather than the one active at package init.
func apiLogRowSelectedStyle() lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.ThickBorder(), false, false, false, true).
		BorderForeground(style.Primary).
		Padding(0, 0, 0, 1)
}

var apiLogRowNormal = lipgloss.NewStyle().Padding(0, 0, 0, 2)

// apiLogList renders compact request rows, newest first, in h lines from the
// list's first row on. width is the list pane width.
func (m Model) apiLogList(entries []apilog.Entry, sel, width, h int) string {
	h = max(h, 1)
	// A faint column header takes the first line (when there is room for it);
	// the rows window into the rest.
	withHeader := h >= 2
	if withHeader {
		h--
	}
	n := len(entries)
	start := m.apiLogStart(n, h)
	end := min(start+h, n)
	var bar []string
	if v := widget.Scrollbar(h, n, start); v != "" {
		bar = strings.Split(v, "\n")
		width = max(width-1, 1)
	}
	// Both row styles spend 2 columns on the bar/padding, so lay out the row
	// content in the remaining width.
	cw := max(width-2, 1)
	if d := m.apiLogDrawn; d != nil {
		d.top, d.rows, d.first = apiLogURLHeaderLines, end-start, start
		if withHeader {
			d.top++
		}
	}
	var b strings.Builder
	if withHeader {
		b.WriteString(apiLogRowNormal.Render(apiLogHeader(cw)))
		b.WriteByte('\n')
	}
	for i := start; i < end; i++ {
		// Only the selected row scrolls horizontally, so other rows stay
		// anchored at the start of their path and remain readable.
		hs := 0
		if i == sel {
			hs = m.apiLogHScroll
		}
		row := apiLogRow(entries[n-1-i], cw, hs)
		if i == sel {
			tint := style.SelectionTint(m.focus == shell.FocusPanel)
			row = style.TintRows(apiLogRowSelectedStyle().Render(row), width, tint)
		} else {
			// Padded, so a press past the end of the row still selects it.
			row = padTo(apiLogRowNormal.Render(row), width)
		}
		b.WriteString(hit.Mark("do:log:"+strconv.Itoa(i-start), row))
		if bar != nil {
			b.WriteString(hit.Area("scrollbar:apilog", bar[i-start]))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// apiLogHeader is the column header over the request rows, with the
// columns apiLogRow has at this width.
func apiLogHeader(width int) string {
	withTime, withDuration, pathW := apiLogColumns(width)
	if pathW < apiLogMinPathW {
		return style.TableHeader.Render(ansi.Truncate(padTo("Method Path", width-len("Status"))+"Status", width, ""))
	}
	head := padTo("Method", apiLogMethodW) + "  " + padTo("Path", pathW) + "  " + padTo("Status", apiLogStatusW)
	if withTime {
		head = padTo("Time", apiLogTimeW) + "  " + head
	}
	if withDuration {
		head += "  Duration"
	}
	return style.TableHeader.Render(head)
}

// apiLogRow renders one request within width. hscroll shifts the path left so a
// long URL can be read in full with the ←/→ keys.
func apiLogRow(e apilog.Entry, width, hscroll int) string {
	path := elideULIDs(safeText(urlPath(e.URL)))
	status := statusLabel(e)
	if e.Attempt > 1 {
		mark := fmt.Sprintf("%s%d", retryMark(), e.Attempt)
		if lipgloss.Width(status)+1+lipgloss.Width(mark) <= apiLogStatusW {
			mark = " " + mark
		}
		status += style.Faint.Render(mark)
	}
	withTime, withDuration, pathW := apiLogColumns(width)
	prefix := methodLabel(e.Method)
	gap, tail := "  ", ""
	if pathW < apiLogMinPathW {
		// Too narrow for columns: the path takes what method and status leave.
		gap, withTime, withDuration = " ", false, false
		pathW = max(width-lipgloss.Width(prefix)-lipgloss.Width(status)-2, 1)
	} else {
		prefix = padTo(prefix, apiLogMethodW)
		status = padTo(status, apiLogStatusW)
	}
	if withTime {
		prefix = style.Faint.Render(localClock(e.Time)) + "  " + prefix
	}
	if withDuration {
		d := millis(float64(e.Elapsed.Microseconds()) / 1000)
		tail = "  " + strings.Repeat(" ", max(apiLogDurationW-len(d), 0)) + style.Faint.Render(d)
	}
	pr := []rune(path)
	var shown string
	if hscroll = min(hscroll, len(pr)); hscroll > 0 {
		shown = mergeEllipses(ansi.Truncate(string(pr[hscroll:]), pathW, "…"))
	} else {
		shown = apiLogElidePath(path, pathW)
	}
	return prefix + gap + padTo(shown, pathW) + gap + status + tail
}

// shortIDRE matches an ID already shortened by midElide.
var shortIDRE = regexp.MustCompile(`[0-9A-Z]{6}…[0-9A-Z]{4}`)

// apiLogElidePath fits a request path into w display cells. A query string is
// cut from its right end first (down to "?…"), then the middle gives way to "…",
// so that both the start and the end can be read. An ID is always the fixed
// short form or dropped whole, never partly cut.
func apiLogElidePath(path string, w int) string {
	if w <= 0 {
		return ""
	}
	path = elideULIDs(path)
	if lipgloss.Width(path) <= w {
		return path
	}
	if q := strings.IndexByte(path, '?'); q >= 0 {
		base := path[:q]
		if keep := w - lipgloss.Width(base) - 2; keep >= 0 {
			return base + "?" + ansi.Truncate(path[q+1:], keep, "") + "…"
		}
		path = base + "?…"
		if lipgloss.Width(path) <= w {
			return path
		}
	}
	if w == 1 {
		return "…"
	}
	// The start is the first segment, or only its slash where that is too much;
	// the end says which call it was and gets the rest.
	head := "/"
	if at := strings.IndexByte(path[1:], '/'); at >= 0 && lipgloss.Width(path[:at+2]) <= (w-1)/4 {
		head = path[:at+2]
	}
	full := []rune(path)
	room := w - 1 - lipgloss.Width(head)
	start := len(full)
	for start > len([]rune(head)) && lipgloss.Width(string(full[start-1:])) <= room {
		start--
	}
	// Do not start inside a short ID.
	for _, loc := range shortIDRE.FindAllStringIndex(path, -1) {
		if rs, re := len([]rune(path[:loc[0]])), len([]rune(path[:loc[1]])); start > rs && start < re {
			start = re
		}
	}
	return mergeEllipses(head + "…" + string(full[start:]))
}

// mergeEllipses collapses a run of "…" into one, so a cut that lands next to an
// already elided ID never reads "……".
func mergeEllipses(s string) string {
	for strings.Contains(s, "……") {
		s = strings.ReplaceAll(s, "……", "…")
	}
	return s
}

// ulidRE matches a 26-character ULID (the OpenFGA store and model ID shape).
var ulidRE = regexp.MustCompile(`\b[0-9A-HJKMNP-TV-Z]{26}\b`)

// elideULIDs middle-elides every ULID in a path so rows stay short.
func elideULIDs(path string) string { return ulidRE.ReplaceAllStringFunc(path, midElide) }

// methodLabel colours an HTTP method by verb (foreground only, so mono stays
// free of fills).
func methodLabel(method string) string {
	m := safeText(method)
	var c color.Color
	switch strings.ToUpper(m) {
	case "GET":
		c = style.Info
	case "POST":
		c = style.Orange
	case "PUT", "PATCH":
		c = style.Amber
	case "DELETE":
		c = style.Red
	default:
		return m
	}
	return lipgloss.NewStyle().Foreground(c).Render(m)
}

// statusLabel colors the status code by class, or shows ERR on a transport
// error.
func statusLabel(e apilog.Entry) string {
	if e.Err != "" {
		return style.Failure.Render("ERR")
	}
	return statusStyle(e.Status).Render(fmt.Sprintf("%d", e.Status))
}

// statusStyle returns the color treatment for an HTTP status class: green for
// 2xx/3xx, amber for 4xx, red for 5xx.
func statusStyle(status int) lipgloss.Style {
	switch {
	case status >= 500:
		return style.Failure
	case status >= 400:
		return style.Warn
	default:
		return style.Success
	}
}

// apiLogTabs are the detail sub-sections, cycled with Tab / Shift+Tab.
var apiLogTabs = []string{"Req Headers", "Req Body", "Resp Headers", "Resp Body"}

// apiLogTabRespBody is the detail tab a request opens on: the response body is
// what people come to the log for.
const apiLogTabRespBody = 3

// apiLogTabReqBody is the request body's tab.
const apiLogTabReqBody = 1

// apiLogStatusLine renders the bold "Status:" label with the color-coded status
// text and faint timing / request-id, or the transport error for a failed call.
func apiLogStatusLine(e apilog.Entry) string {
	if e.Err != "" {
		return style.Bold.Render("Status:") + " " + style.Failure.Render("transport error")
	}
	timing := millis(float64(e.Elapsed.Microseconds()) / 1000)
	if e.ServerQueryDuration != "" {
		timing += "  server " + safeText(e.ServerQueryDuration) + "ms"
	}
	if e.RequestID != "" {
		timing += "  req-id " + safeText(e.RequestID)
	}
	statusText := safeText(e.StatusText)
	if statusText == "" {
		statusText = fmt.Sprintf("%d", e.Status)
	}
	return style.Bold.Render("Status:") + " " +
		statusStyle(e.Status).Render(statusText) + "  " + style.Faint.Render(timing)
}

// apiLogTabSep is the gap between two tab labels on the same row.
const apiLogTabSep = "  "

// apiLogTabLayout packs the tab labels into rows no wider than width, returning
// the label indices on each row. The full strip is 46 columns, so a detail pane
// narrower than that (beside the list, in a terminal of 110 to 128 columns) needs
// more than one row.
//
// Rendering and hit-testing both go through this, which is what keeps a wrapped
// strip clickable: laying the rows out here rather than letting the pane word-
// wrap the joined string means the click map always matches what was drawn.
func apiLogTabLayout(width int) [][]int {
	var (
		rows [][]int
		cur  []int
		used int
	)
	for i, name := range apiLogTabs {
		segW := lipgloss.Width(name)
		next := segW
		if len(cur) > 0 {
			next += len(apiLogTabSep)
		}
		if len(cur) > 0 && used+next > width {
			rows = append(rows, cur)
			cur, used = nil, 0
			next = segW
		}
		cur = append(cur, i)
		used += next
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	return rows
}

// apiLogTabStrip renders the sub-section labels with the active one bold and
// accented and the rest faint. It stays compact (no chip padding) so it fits
// the detail pane, wrapping to a second line only on a very narrow terminal.
func apiLogTabStrip(active, width int) string {
	rows := apiLogTabLayout(width)
	lines := make([]string, len(rows))
	for r, row := range rows {
		segs := make([]string, len(row))
		for j, i := range row {
			tab := lipgloss.NewStyle().Foreground(style.Muted)
			if i == active {
				tab = lipgloss.NewStyle().Bold(true).Foreground(style.Secondary)
			}
			segs[j] = hit.Mark("do:tab:"+strconv.Itoa(i), tab.Render(apiLogTabs[i]))
		}
		lines[r] = strings.Join(segs, apiLogTabSep)
	}
	return strings.Join(lines, "\n")
}

// apiLogDetailHeader is the fixed header above the scrollable section content:
// the status line and (for a non-error entry) the sub-section tab strip.
func apiLogDetailHeader(e apilog.Entry, tab, width int) string {
	if e.Err != "" {
		return apiLogStatusLine(e)
	}
	return apiLogStatusLine(e) + "\n" + apiLogTabStrip(tab, width)
}

// apiLogSection renders the content of the active detail sub-section, with JSON
// bodies pretty-printed when pretty is true.
func apiLogSection(e apilog.Entry, pretty bool, tab int) string {
	if e.Err != "" {
		return style.Failure.Render("transport error: " + safeMultiline(e.Err))
	}
	switch tab {
	case 1:
		return renderBody(e.ReqBody, pretty)
	case 2:
		return renderHeaders(e.RespHeaders)
	case 3:
		return renderBody(e.RespBody, pretty)
	default:
		return renderHeaders(e.ReqHeaders)
	}
}

// renderHeaders formats an http.Header as sorted "Key: value" lines.
func renderHeaders(h http.Header) string {
	if len(h) == 0 {
		return style.Faint.Render("(none)")
	}
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		values := make([]string, len(h[k]))
		for i, value := range h[k] {
			values[i] = safeText(value)
		}
		b.WriteString(safeText(k) + ": " + strings.Join(values, ", ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderBody formats a captured request/response body: indented JSON when
// pretty is true and the body parses as JSON, or the raw bytes otherwise.
func renderBody(raw []byte, pretty bool) string {
	if len(raw) == 0 {
		return style.Faint.Render("(empty)")
	}
	if pretty {
		var buf bytes.Buffer
		if err := json.Indent(&buf, raw, "", "  "); err == nil {
			return colorBody(safeMultiline(buf.String()))
		}
	}
	return colorBody(safeMultiline(string(raw)))
}

// colorBody colours a body that looks like a JSON object. Anything else, and
// a body too large to colour on every redraw, stays plain.
func colorBody(s string) string {
	if len(s) > maxColorJSON || !strings.HasPrefix(s, "{") {
		return s
	}
	return colorJSON(s)
}

// wrapKeepIndent wraps each line of s to w columns, starting every continuation
// row at the line's own leading indent so a long JSON value stays under its key.
func wrapKeepIndent(s string, w int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		rest := strings.TrimLeft(l, " \t")
		indent := l[:len(l)-len(rest)]
		if lipgloss.Width(l) <= w {
			continue
		}
		if lipgloss.Width(indent) > w/2 {
			indent, rest = "", l
		}
		wrapped := strings.Split(closeRows(ansi.Hardwrap(rest, w-lipgloss.Width(indent), true)), "\n")
		lines[i] = indent + strings.Join(wrapped, "\n"+indent)
	}
	return strings.Join(lines, "\n")
}

// closeRows ends each row's colour and starts it again on the next, so it
// stays off the list beside the detail.
func closeRows(s string) string {
	var b strings.Builder
	w := lipgloss.NewWrapWriter(&b)
	// Writing to a strings.Builder cannot fail.
	_, _ = io.WriteString(w, s)
	_ = w.Close()
	return b.String()
}

// retryMark prefixes the attempt count on a retried API log row: "×", or "x"
// with glyphs off.
func retryMark() string {
	if icons.Current() == icons.ModeOff {
		return "x"
	}
	return "×"
}
