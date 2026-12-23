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
	"strings"

	"charm.land/bubbles/v2/viewport"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// apiLogHistory caps how many requests the API Logs view retains per session.
const apiLogHistory = 200

// apiLogHStep is how many columns ←/→ shift the selected row's URL per press.
const apiLogHStep = 6

// apiLogScrollStep is how many lines j/k scroll the detail viewport per press.
const apiLogScrollStep = 3

// apiLogURLHeaderLines is how many rows the base-API-URL header above the list
// occupies (kept in sync with apiLogsBody and refreshAPILogVP's height math).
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
	entries := m.recorder.Snapshot()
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
	lw := m.apiLogListW(w)
	// The base API URL is shown once above the split, so rows and the detail
	// title only carry the path; that header takes apiLogURLHeaderLines rows.
	mdH := h - apiLogURLHeaderLines
	list := m.apiLogList(entries, sel, lw, mdH)
	e := entries[len(entries)-1-sel]
	title := safeText(e.Method) + " " + safeText(urlPath(e.URL))
	// The status line and sub-section tab strip sit above the scrollable
	// section content; the active section (headers/body) lives in the viewport.
	card := apiLogDetailHeader(e, m.apiLogTab, m.apiLogCardW(w)) + "\n\n" + m.apiLogVP.View()
	var split string
	switch {
	case !m.splitNarrow():
		split = masterDetailW(list, title, card, lw, w, mdH, m.focus == shell.FocusPanel)
	case m.detailFull:
		split = lipgloss.NewStyle().Width(w).Height(mdH).Render(detailCard(title, card, w, m.focus == shell.FocusPanel))
	default:
		split = list
	}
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
	return urlHeader + "\n" + split
}

// apiLogListW is the list pane's width: the whole pane in a narrow window (the
// detail is a tab away), nothing once that detail is open.
func (m Model) apiLogListW(w int) int {
	switch {
	case !narrowPane(w):
		return apiLogListWidth(w)
	case m.detailFull:
		return 0
	}
	return w
}

// apiLogCardW is the width the detail card draws in: the whole pane when narrow.
func (m Model) apiLogCardW(w int) int {
	if narrowPane(w) {
		return w
	}
	return apiLogInnerW(w)
}

// apiLogMinPathW is the path columns a row keeps before it drops its timestamp.
const apiLogMinPathW = 8

// apiLogCardPad is the columns the detail card spends on each side of its
// body (none: the card is unboxed), so its interior is 2*apiLogCardPad narrower.
const apiLogCardPad = 0

// apiLogInnerW is the width the detail card's interior has to draw in, for a
// main pane w columns wide.
func apiLogInnerW(w int) int {
	return max(w-apiLogListWidth(w)-detailGutter-2*apiLogCardPad, 1)
}

// apiLogMinDetailW keeps the detail pane wide enough for the sub-section tab
// strip even after the list pane is widened.
const apiLogMinDetailW = 40

// apiLogListWidth is the API Logs list pane width — about 25% wider than the
// shared master/detail split so long URLs have more room, clamped so the detail
// pane keeps at least apiLogMinDetailW columns.
func apiLogListWidth(w int) int {
	lw := splitListWidth(w) * 5 / 4
	if limit := w - 2 - apiLogMinDetailW; lw > limit {
		lw = limit
	}
	if lw < 1 {
		lw = 1
	}
	return lw
}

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

// apiLogList renders compact request rows, newest first, windowed to fit h
// lines around the current selection. width is the list pane width.
func (m Model) apiLogList(entries []apilog.Entry, sel, width, h int) string {
	if h < 1 {
		h = 1
	}
	// A faint column header takes the first line (when there is room for it);
	// the rows window into the rest.
	withHeader := h >= 2
	if withHeader {
		h--
	}
	n := len(entries)
	start := 0
	if n > h {
		start = sel - h/2
		if start < 0 {
			start = 0
		}
		if start > n-h {
			start = n - h
		}
	}
	end := start + h
	if end > n {
		end = n
	}
	// Both row styles spend 2 columns on the bar/padding, so lay out the row
	// content in the remaining width.
	cw := width - 2
	if cw < 1 {
		cw = 1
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
			b.WriteString(style.TintRows(apiLogRowSelectedStyle().Render(row), width, tint))
		} else {
			b.WriteString(apiLogRowNormal.Render(row))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// apiLogHeader is the faint column header over the request rows: the same
// order as apiLogRow (time, method, path, status), with the time column dropped
// on a narrow list exactly when the rows drop it.
func apiLogHeader(width int) string {
	const statusW = 3 // a status code or "ERR"
	head := "time     method "
	if width-statusW-1-lipgloss.Width(head) < apiLogMinPathW {
		head = "method "
	}
	status := "status"
	left := ansi.Truncate(head+"path", max(width-len(status)-1, 1), "")
	pad := max(width-lipgloss.Width(left)-len(status), 1)
	return style.Faint.Render(left + strings.Repeat(" ", pad) + status)
}

// apiLogRow renders one compact row within width: a faint timestamp and method
// on the left, then the request path, then the status and latency right-aligned
// so the columns line up down the list. hscroll shifts the path left so a long
// URL can be read in full with the ←/→ keys.
func apiLogRow(e apilog.Entry, width, hscroll int) string {
	path := elideULIDs(safeText(urlPath(e.URL)))
	// The latency lives in the detail pane; the list shows just the status (plus
	// a compact retry marker) so the URL gets as much room as possible.
	// The retry marker sits before the status so the status column stays
	// right-aligned down the list regardless of whether a row retried.
	right := statusLabel(e)
	if e.Attempt > 1 {
		right = style.Faint.Render(fmt.Sprintf("%s%d ", retryMark(), e.Attempt)) + right
	}
	prefix := style.Faint.Render(localClock(e.Time)) + " " + methodLabel(e.Method) + " "
	// On a narrow list the timestamp goes first, so the path and the status
	// keep their room instead of the status wrapping onto a second line.
	if width-lipgloss.Width(right)-1-lipgloss.Width(prefix) < apiLogMinPathW {
		prefix = methodLabel(e.Method) + " "
	}

	avail := width - lipgloss.Width(right) - 1
	if avail < 1 {
		avail = 1
	}
	pathW := avail - lipgloss.Width(prefix)
	if pathW < 1 {
		pathW = 1
	}
	pr := []rune(path)
	if hscroll > len(pr) {
		hscroll = len(pr)
	}
	if hscroll > 0 {
		pr = pr[hscroll:]
	}
	var shown string
	if hscroll == 0 {
		shown = apiLogElidePath(string(pr), pathW)
	} else {
		shown = mergeEllipses(ansi.Truncate(string(pr), pathW, "…"))
	}
	if pad := pathW - lipgloss.Width(shown); pad > 0 {
		shown += strings.Repeat(" ", pad)
	}
	return prefix + shown + " " + right
}

// shortIDRE matches an ID already shortened by midElide.
var shortIDRE = regexp.MustCompile(`[0-9A-Z]{6}…[0-9A-Z]{4}`)

// apiLogElidePath fits a request path into w display cells. An ID is always
// the fixed short form or dropped whole, never partly cut. When the path is
// still too wide, a query string is cut from its right end (down to "?…"), then
// the head is replaced by one leading "…" keeping the longest suffix that fits,
// moved right past any short ID the cut would land inside. Only a last segment
// wider than w-1 on its own is cut, from its left.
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
	// Longest suffix that fits in w-1 cells.
	full := []rune(path)
	start := 0
	for lipgloss.Width(string(full[start:])) > w-1 && start < len(full) {
		start++
	}
	// Do not start inside a short ID.
	for _, loc := range shortIDRE.FindAllStringIndex(string(full), -1) {
		rs := len([]rune(string(full)[:loc[0]]))
		re := len([]rune(string(full)[:loc[1]]))
		if start > rs && start < re {
			start = re
		}
	}
	return "…" + string(full[start:])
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
	timing := fmt.Sprintf("%dms", e.Elapsed.Milliseconds())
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

// apiLogTabStrip renders the sub-section labels with the active one bold and
// accented and the rest faint. It stays compact (no chip padding) so it fits
// the detail pane, wrapping to a second line only on a very narrow terminal.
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

func apiLogTabStrip(active, width int) string {
	rows := apiLogTabLayout(width)
	lines := make([]string, len(rows))
	for r, row := range rows {
		segs := make([]string, len(row))
		for j, i := range row {
			if i == active {
				segs[j] = lipgloss.NewStyle().Bold(true).Foreground(style.Secondary).Render(apiLogTabs[i])
				continue
			}
			segs[j] = lipgloss.NewStyle().Foreground(style.Muted).Render(apiLogTabs[i])
		}
		lines[r] = strings.Join(segs, apiLogTabSep)
	}
	return strings.Join(lines, "\n")
}

// apiLogTabAt maps a click position to a detail sub-section tab index. It
// returns false when the click is not on the tab strip: the wrong row, an error
// entry (which renders no strip), or a layout too narrow to show the detail
// pane. The strip starts at by+4 — the base-URL header (1), the detail title (1),
// its rule (1) and the status line (1) precede it — at the detail pane's left edge
// (list width + the detailGutter gap from masterDetailW), and continues onto
// further rows when the pane is too narrow to hold every label on one line.
func (m Model) apiLogTabAt(x, y int) (int, bool) {
	if m.recorder == nil {
		return 0, false
	}
	entries := m.recorder.Snapshot()
	if len(entries) == 0 {
		return 0, false
	}
	sel := m.apiLogSel
	if sel > len(entries)-1 {
		sel = len(entries) - 1
	}
	if sel < 0 {
		sel = 0
	}
	if entries[len(entries)-1-sel].Err != "" {
		return 0, false
	}
	w, _ := m.contentSize()
	lw, gutter := m.apiLogListW(w), detailGutter
	if narrowPane(w) {
		if !m.detailFull {
			return 0, false // the list owns the pane
		}
		gutter = 0
	}
	if w-lw-gutter < 10 {
		return 0, false
	}
	bx, by := m.sh.MainBodyOrigin()
	rows := apiLogTabLayout(m.apiLogCardW(w))
	row := y - (by + 4)
	if row < 0 || row >= len(rows) {
		return 0, false
	}
	cur := bx + lw + gutter + apiLogCardPad
	for _, i := range rows[row] {
		segW := lipgloss.Width(apiLogTabs[i])
		if x >= cur && x < cur+segW {
			return i, true
		}
		cur += segW + len(apiLogTabSep)
	}
	return 0, false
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
			// The viewport wraps a plain line itself, but would not carry
			// a colour over to the next row.
			if !strings.Contains(l, "\x1b") {
				continue
			}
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

// refreshAPILogVP rebuilds the detail viewport for the current selection. It
// lazily creates the viewport, clamps the selection into range, and sizes the
// viewport to the space left below the fixed header (whose tab strip may wrap
// to a second line on a narrow pane).
func (m *Model) refreshAPILogVP() {
	w, h := m.contentSize()
	cw := m.apiLogCardW(w)

	// m.recorder is nil in tests that build a Model directly via newModel
	// instead of through Run (which always wires one up); treat that the same
	// as an empty history rather than crashing.
	var e apilog.Entry
	haveEntry := false
	if m.recorder != nil {
		entries := m.recorder.Snapshot()
		if len(entries) > 0 {
			if m.apiLogSel < 0 {
				m.apiLogSel = 0
			}
			if m.apiLogSel > len(entries)-1 {
				m.apiLogSel = len(entries) - 1
			}
			e = entries[len(entries)-1-m.apiLogSel] // newest-first index
			haveEntry = true
		}
	}

	// Reserve the master/detail title (1), the header (status line + tab strip,
	// which may wrap), and a blank separator (1) above the viewport.
	headerLines := 2
	if haveEntry {
		headerLines = lipgloss.Height(lipgloss.NewStyle().Width(cw).Render(apiLogDetailHeader(e, m.apiLogTab, cw)))
	}
	// Height budget: the base-URL header (apiLogURLHeaderLines), the card's top
	// and bottom borders (2), the detail header (status + tab strip), and a
	// blank separator (1) around the viewport.
	vh := h - apiLogURLHeaderLines - 2 - 1 - headerLines
	if vh < 1 {
		vh = 1
	}
	if !m.apiLogVPInit {
		m.apiLogVP = viewport.New(viewport.WithWidth(cw), viewport.WithHeight(vh))
		m.apiLogVPInit = true
	} else {
		m.apiLogVP.SetWidth(cw)
		m.apiLogVP.SetHeight(vh)
	}
	// Soft-wrap so a long body line (especially a compact, single-line JSON
	// body) wraps to the pane instead of running off the right edge.
	m.apiLogVP.SoftWrap = true

	if !haveEntry {
		m.apiLogVP.SetContent("")
		return
	}
	m.apiLogVP.SetContent(wrapKeepIndent(apiLogSection(e, m.apiLogPretty, m.apiLogTab), cw))
	// Scroll position is preserved here so an incidental re-render (a new
	// request captured while reading, or a terminal resize) doesn't snap the
	// detail back to the top. Callers that change the selected entry reset it
	// to the top explicitly via GotoTop.
}

// retryMark prefixes the attempt count on a retried API log row: "×", or "x"
// with glyphs off.
func retryMark() string {
	if icons.Current() == icons.ModeOff {
		return "x"
	}
	return "×"
}
