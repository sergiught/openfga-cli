package playground

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

func apiLogsUI() sectionUI {
	return sectionUI{noun: "request", actions: apiLogActions, body: func(m Model, _, _ int) string { return m.apiLogsBody() }, panel: apiLogsPanel, press: apiLogsPress, wheel: apiLogsWheel, keys: apiLogsKeys}
}

func apiLogActions() []action {
	return append(detailRow()[:2], []action{
		detailTab,
		{key: "y", label: "copy", title: "Copy as curl", name: "Copy the request as curl", words: "clipboard yank", help: [2]string{"y", "copy the request as a curl command"}, on: onSelected, at: inPanel},
		{key: "/", label: "filter", name: "Filter the requests", words: "search find", help: [2]string{"/", "filter by method, path and status; esc clears"}, when: func(m Model) bool { return m.recorder != nil && m.recorder.Held() > 0 }},
		{help: [2]string{"↑↓ / j k", "select request"}, when: hasRequests},
		{help: [2]string{"pgup/pgdn g/G home/end", "page / jump the list"}, when: hasRequests},
		{key: "tab", label: "section", name: "Next part of the details", words: "headers body request response", help: [2]string{"tab / shift+tab", "cycle the parts of the details"}, panelKey: true, on: onSelected, when: Model.panelShown},
		{key: "J", shown: "J/K", label: "scroll", name: "Scroll the details down", help: [2]string{"J / K", "scroll section down / up"}, panelKey: true, on: onSelected, when: apiLogDetailScrolls},
		{key: "K", name: "Scroll the details up", panelKey: true, on: onSelected, when: apiLogDetailScrolls},
		{help: [2]string{"ctrl+d / ctrl+u", "half-page the section"}, when: apiLogDetailScrolls},
		{help: [2]string{"b/f/space", "page the section"}, when: apiLogDetailScrolls},
		// A detail in front hides the URL.
		{help: [2]string{"←→", "scroll the URL"}, when: func(m Model) bool { return hasRequests(m) && !m.detailShown() }},
		{key: "v", label: "raw/pretty", name: "Raw or pretty bodies", words: "json format", help: [2]string{"v", "pretty / raw bodies"}, when: func(m Model) bool { return m.apiLogTabIsBody() && m.apiLogDetailDrawn() }},
		{key: "x", label: "clear", name: "Clear API logs", words: "delete remove empty", help: [2]string{"x", "clear the log"}, on: onSelected, at: inTitle, asks: true, anywhere: func(m Model) bool { return m.recorder != nil && m.recorder.Held() > 0 }},
		{help: [2]string{"wheel", "scroll list or body"}, when: hasRequests},
	}...)
}

func hasRequests(m Model) bool { return len(m.apiLogEntries()) > 0 }

// apiLogScrolls is the last answer to whether the detail scrolls, and what it
// was given for.
type apiLogScrolls struct {
	id                    uint64
	tab, w, h             int
	pretty, gone, waiting bool
	scrolls               bool
}

// apiLogDetailScrolls is whether the request's detail has more than it shows.
func apiLogDetailScrolls(m Model) bool {
	// Before the first size nothing is measured.
	if m.sh == nil || m.width == 0 {
		return true
	}
	e, ok := m.selectedAPILogEntry()
	if !ok || !m.panelShown() {
		return false
	}
	w, h := m.panelSize()
	// Asked several times a frame, and building the detail to count its rows
	// is too much work for that.
	now := apiLogScrolls{id: e.ID, waiting: e.Pending, tab: m.apiLogTab, w: w, h: h, pretty: m.apiLogPretty, gone: m.apiLogGone}
	if c := m.apiLogScrolls; c != nil {
		now.scrolls = c.scrolls
		if *c == now {
			return c.scrolls
		}
	}
	now.scrolls = m.sh.PanelMaxScroll(apiLogsPanel(m, w, h)) > 0
	if m.apiLogScrolls != nil {
		*m.apiLogScrolls = now
	}
	return now.scrolls
}

func apiLogsPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	kind, rest, _ := strings.Cut(h.ID, ":")
	name, arg, _ := strings.Cut(rest, ":")
	n, _ := strconv.Atoi(arg)
	switch {
	case kind == "do" && name == "tab":
		m.apiLogTab, m.panelOff, m.focus, m.apiLogHeld = n, 0, shell.FocusPanel, true
	case kind == "do" && name == "log":
		return handled(m.pressLogRow(n))
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

// pressLogRow selects the API Logs entry drawn on row n of the list. Requests
// arrive between a draw and a press, so it is found from what was drawn rather
// than from the log as it now stands.
func (m Model) pressLogRow(n int) (tea.Model, tea.Cmd) {
	d := m.apiLogDrawn
	if m.recorder == nil || d == nil || d.first+n >= len(d.ids) {
		return m, nil
	}
	m.syncAPILog()
	idx := slices.Index(apiLogIDs(m.apiLogEntries()), d.ids[d.first+n])
	if idx < 0 {
		return m, nil
	}
	m.focus = shell.FocusPanel
	m.apiLogHeld, m.apiLogGone = false, false
	if idx == m.apiLogSel {
		// Details beside the list stay open: enter and their x close them.
		if m.panelShown() && !m.splitNarrow() {
			return m, nil
		}
		return m.sendKey("enter")
	}
	m.selectAPILog(idx)
	return m, nil
}

// syncAPILog takes in the requests recorded since the last call. Someone who is
// reading, having moved, scrolled or opened the detail, stays on the entries they
// were on; otherwise the view stays on the newest.
func (m *Model) syncAPILog() {
	if m.recorder == nil {
		return
	}
	entries := m.apiLogEntries()
	seen, ids := m.apiLogSeen, apiLogIDs(entries)
	m.apiLogSeen = ids
	if m.section != secAPILogs || slices.Equal(seen, ids) {
		return
	}
	if m.apiLogSel == 0 && m.apiLogTop == 0 && m.panelOff == 0 && !m.apiLogHeld && !m.detailShown() {
		return
	}
	// The selection is a request, not a place: find the same one again.
	if m.apiLogSel >= len(seen) {
		return
	}
	n := len(ids)
	i := slices.Index(ids, seen[m.apiLogSel])
	if i < 0 {
		// One that only left the filter is still there.
		m.apiLogGone = m.apiLogGone || m.recorder.Len() == apiLogHistory && !m.recorder.Has(seen[m.apiLogSel])
		m.apiLogSel = max(min(m.apiLogSel, n-1), 0)
		if m.apiLogGone {
			m.apiLogSel = max(n-1, 0)
		}
		return
	}
	m.apiLogTop += i - m.apiLogSel
	m.apiLogSel = i
}

// apiLogListRows is how many requests the list shows at once.
func (m Model) apiLogListRows() int {
	_, h := m.contentSize()
	h -= apiLogURLHeaderLines
	if h >= 2 {
		h-- // the column header
	}
	return max(h, 1)
}

// apiLogStart is the list's first row, kept in range of n entries.
func (m Model) apiLogStart(n, rows int) int { return max(min(m.apiLogTop, n-rows), 0) }

// selectAPILog selects the entry idx places from the newest and brings it into
// view.
func (m *Model) selectAPILog(idx int) {
	if idx != m.apiLogSel {
		m.apiLogSel, m.apiLogHScroll = idx, 0
	}
	rows := m.apiLogListRows()
	start := m.apiLogStart(len(m.apiLogEntries()), rows)
	m.apiLogTop = max(min(start, idx), idx-rows+1)
	m.apiLogSeen = apiLogIDs(m.apiLogEntries())
}

// apiLogSelInView is whether the list is showing the selected request.
func (m Model) apiLogSelInView() bool {
	if m.section != secAPILogs || m.recorder == nil {
		return false
	}
	rows := m.apiLogListRows()
	start := m.apiLogStart(len(m.apiLogEntries()), rows)
	return m.apiLogSel >= start && m.apiLogSel < start+rows
}

// dragAPILog puts the list's scrollbar thumb at row y of it.
func (m *Model) dragAPILog(y int) {
	if m.recorder != nil {
		m.apiLogTop = widget.ScrollAt(y, m.apiLogListRows(), len(m.apiLogEntries()))
	}
}

func apiLogsWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	if m.recorder == nil || h.ID != "list:apilog" && h.ID != "scrollbar:apilog" {
		return m, nil, false
	}
	n, shown := len(m.apiLogEntries()), m.apiLogListRows()
	m.apiLogTop = max(min(m.apiLogStart(n, shown)+rows, n-shown), 0)
	return handled(m, nil)
}

// scrollAPILogURL shifts the selected row's URL by cols, within its length.
func (m *Model) scrollAPILogURL(cols int) {
	if to := m.apiLogHScroll + cols; to <= m.selectedAPILogPathLen(m.apiLogEntries()) {
		m.apiLogHScroll = max(to, 0)
	}
}

// apiLogURLCut is whether the selected row's URL goes on past the end of its
// column, as the last frame drew it.
func (m Model) apiLogURLCut() bool {
	e, ok := m.selectedAPILogEntry()
	if !ok || m.apiLogDrawn == nil {
		return false
	}
	path := []rune(elideULIDs(safeText(urlPath(e.URL))))
	return lipgloss.Width(string(path[min(m.apiLogHScroll, len(path)):])) > max(m.apiLogDrawn.pathW, apiLogMinPathW)
}

// apiLogPage is how many rows of the body are in view.
func (m Model) apiLogPage() int {
	if p := m.sidePanel(); p != nil {
		return m.sh.PanelRows(p)
	}
	return 1
}

func apiLogsKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if m.recorder == nil {
		return handled(m, nil)
	}
	m.syncAPILog()
	entries := m.apiLogEntries()
	switch key {
	case "up", "k", "down", "j", "pgdown", "pgup", "home", "g", "end", "G":
		m.apiLogHeld, m.apiLogGone = false, false
	}
	switch key {
	case "up", "k":
		if len(entries) > 0 {
			m.selectAPILog(max(m.apiLogSel-1, 0))
		}
	case "down", "j":
		if len(entries) > 0 {
			m.selectAPILog(min(m.apiLogSel+1, len(entries)-1))
		}
	case "pgdown", "pgup", "home", "g", "end", "G":
		// The request list pages and jumps like every other list; f/b/space
		// still page the detail below it.
		if len(entries) > 0 {
			m.selectAPILog(listJump(key, m.apiLogSel, len(entries), m.apiLogListRows()))
		}
	case "J":
		// j/k and the arrows drive the list, so the body gets its own keys.
		m.scrollPanel(apiLogScrollStep)
	case "K":
		m.scrollPanel(-apiLogScrollStep)
	case "f", "space":
		m.scrollPanel(m.apiLogPage())
	case "b":
		m.scrollPanel(-m.apiLogPage())
	case "ctrl+d":
		m.scrollPanel(max(m.apiLogPage()/2, 1))
	case "ctrl+u":
		m.scrollPanel(-max(m.apiLogPage()/2, 1))
	case "tab":
		// The section stays across entry changes, to compare the same part.
		m.apiLogTab, m.panelOff = (m.apiLogTab+1)%len(apiLogTabs), 0
	case "shift+tab":
		m.apiLogTab, m.panelOff = (m.apiLogTab+len(apiLogTabs)-1)%len(apiLogTabs), 0
	case "left":
		// Scroll the selected row's URL left so the start comes back.
		m.scrollAPILogURL(-apiLogHStep)
	case "right":
		// Scroll the selected row's URL right to read a long path in full.
		m.scrollAPILogURL(apiLogHStep)
	case "v":
		m.apiLogPretty, m.panelOff = !m.apiLogPretty, 0
	case "/":
		m.apiLogFiltering = true
		if m.detailShown() {
			m.detailFull = false
		}
	case "y":
		nm, cmd := m.copySelected()
		return handled(nm, cmd)
	case "x":
		if m.recorder.Held() == 0 {
			break
		}
		m.confirm = &confirmAction{title: "Clear the API log?", action: "Clear", detail: "It forgets " + plural(m.recorder.Held(), "request") + ".", run: func(m *Model) tea.Cmd {
			m.recorder.Clear()
			m.apiLogFilter, m.apiLogSeen = "", nil
			m.apiLogSel, m.apiLogTop, m.apiLogHScroll, m.panelOff = 0, 0, 0, 0
			m.apiLogHeld, m.apiLogGone, m.detailFull = false, false, false
			return nil
		}}
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

// apiLogFilterKey takes a key while the filter is typed.
func (m Model) apiLogFilterKey(msg tea.KeyPressMsg) Model {
	switch msg.String() {
	case "enter":
		m.apiLogFiltering = false
	case "esc":
		m.apiLogFiltering = false
		m.setAPILogFilter("")
	case "backspace":
		if r := []rune(m.apiLogFilter); len(r) > 0 {
			m.setAPILogFilter(string(r[:len(r)-1]))
		}
	default:
		if text := msg.Key().Text; text != "" {
			m.setAPILogFilter(m.apiLogFilter + text)
		}
	}
	return m
}

// setAPILogFilter lists what words leaves, staying on the selected request if
// it is one of them.
func (m *Model) setAPILogFilter(words string) {
	e, had := m.selectedAPILogEntry()
	m.apiLogFilter = words
	ids := apiLogIDs(m.apiLogEntries())
	i := 0
	if had {
		i = max(slices.Index(ids, e.ID), 0)
	}
	m.apiLogSel, m.apiLogTop, m.apiLogHScroll, m.panelOff = 0, 0, 0, 0
	m.apiLogGone, m.apiLogSeen = false, ids
	if i > 0 {
		m.selectAPILog(i)
	}
}
