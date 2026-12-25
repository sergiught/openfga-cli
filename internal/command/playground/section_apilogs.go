package playground

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func apiLogsUI() sectionUI {
	return sectionUI{noun: "request", actions: apiLogActions, body: func(m Model, _, _ int) string { return m.apiLogsBody() }, panel: apiLogsPanel, press: apiLogsPress, wheel: apiLogsWheel, keys: apiLogsKeys}
}

func apiLogActions() []action {
	return []action{
		detailTab,
		moveRows("↑↓ / j k", "select request"),
		moveRows("pgup/pgdn g/G home/end", "page / jump the list"),
		{key: "tab", label: "section", name: "Next detail section", words: "headers body request response", help: [2]string{"tab / shift+tab", "cycle detail section"}, panelKey: true, on: onSelected, when: func(m Model) bool { return !m.narrowList() }},
		{key: "J", shown: "J/K", label: "scroll", name: "Scroll the detail down", help: [2]string{"J / K", "scroll section down / up"}, panelKey: true, on: onSelected, when: func(m Model) bool { return !m.narrowList() }},
		{key: "K", label: "up", name: "Scroll the detail up", quiet: true, panelKey: true, on: onSelected, when: func(m Model) bool { return !m.narrowList() }},
		moveRows("ctrl+d / ctrl+u", "half-page the section"),
		moveRows("b/f/space", "page the section"),
		moveRows("←→", "scroll the URL"),
		{key: "v", label: "raw/pretty", name: "Raw or pretty bodies", words: "json format", help: [2]string{"v", "pretty / raw bodies"}, when: func(m Model) bool { return m.apiLogTabIsBody() && m.apiLogDetailDrawn() }},
		{key: "x", label: "clear", name: "Clear API logs", words: "delete remove empty", help: [2]string{"x", "clear the log"}, on: onSelected, at: inTitle, anywhere: func(m Model) bool { return m.hasRow() }},
		moveRows("wheel", "scroll list or body"),
	}
}

func apiLogsPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	kind, rest, _ := strings.Cut(h.ID, ":")
	name, arg, _ := strings.Cut(rest, ":")
	n, _ := strconv.Atoi(arg)
	switch {
	case kind == "do" && name == "tab":
		m.apiLogTab, m.focus = n, shell.FocusPanel
		m.refreshAPILogVP()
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
	if m.recorder == nil || d == nil {
		return m, nil
	}
	entries, total := m.recorder.Since(0)
	idx := d.first + n + total - d.total
	if idx >= len(entries) {
		return m, nil
	}
	m.focus = shell.FocusPanel
	if idx == m.apiLogSel && total == m.apiLogTotal {
		return m.sendKey("enter")
	}
	m.selectAPILog(idx)
	return m, nil
}

// selectAPILog selects the entry idx places from the newest.
func (m *Model) selectAPILog(idx int) {
	_, m.apiLogTotal = m.recorder.Since(0)
	moved := idx != m.apiLogSel
	m.apiLogSel = idx
	if moved {
		m.apiLogHScroll = 0
	}
	m.refreshAPILogVP()
	if moved {
		m.apiLogVP.GotoTop()
	}
}

func apiLogsWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	switch {
	case h.ID == "list:apilog":
		dir := "down"
		if rows < 0 {
			dir = "up"
		}
		return handled(m.handleSectionKey(dir, keyMsg(dir)))
	case h.ID == "scroll:apilog" && rows < 0:
		m.apiLogVP.ScrollUp(wheelRows)
	case h.ID == "scroll:apilog":
		m.apiLogVP.ScrollDown(wheelRows)
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

func apiLogsKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if m.recorder == nil {
		return handled(m, nil)
	}
	entries := m.recorder.Snapshot()
	switch key {
	case "up", "k":
		if m.apiLogSel > 0 {
			m.apiLogSel--
			m.apiLogHScroll = 0
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
		}
		return handled(m, nil)
	case "down", "j":
		if m.apiLogSel < len(entries)-1 {
			m.apiLogSel++
			m.apiLogHScroll = 0
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
		}
		return handled(m, nil)
	case "J":
		// Scroll the detail section down (j/k and the arrows drive the list,
		// so the body gets its own keys).
		m.apiLogVP.ScrollDown(apiLogScrollStep)
		return handled(m, nil)
	case "K":
		m.apiLogVP.ScrollUp(apiLogScrollStep)
		return handled(m, nil)
	case "tab":
		// Cycle the detail sub-section (Req/Resp headers/body); the section
		// keeps across entry changes so you can compare the same part.
		m.apiLogTab = (m.apiLogTab + 1) % len(apiLogTabs)
		m.refreshAPILogVP()
		m.apiLogVP.GotoTop()
		return handled(m, nil)
	case "shift+tab":
		m.apiLogTab = (m.apiLogTab + len(apiLogTabs) - 1) % len(apiLogTabs)
		m.refreshAPILogVP()
		m.apiLogVP.GotoTop()
		return handled(m, nil)
	case "left":
		// Scroll the selected row's URL left so the start comes back.
		m.apiLogHScroll -= apiLogHStep
		if m.apiLogHScroll < 0 {
			m.apiLogHScroll = 0
		}
		return handled(m, nil)
	case "right":
		// Scroll the selected row's URL right to read a long path in full.
		if pathLen := m.selectedAPILogPathLen(entries); m.apiLogHScroll+apiLogHStep <= pathLen {
			m.apiLogHScroll += apiLogHStep
		}
		return handled(m, nil)
	case "pgdown", "pgup", "home", "g", "end", "G":
		// The request list pages and jumps like every other list; f/b/space
		// still page the detail below it.
		_, h := m.contentSize()
		if sel := listJump(key, m.apiLogSel, len(entries), h); sel != m.apiLogSel {
			m.apiLogSel = sel
			m.apiLogHScroll = 0
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
		}
		return handled(m, nil)
	case "f", "space":
		m.apiLogVP.PageDown()
		return handled(m, nil)
	case "b":
		m.apiLogVP.PageUp()
		return handled(m, nil)
	case "ctrl+d":
		m.apiLogVP.HalfPageDown()
		return handled(m, nil)
	case "ctrl+u":
		m.apiLogVP.HalfPageUp()
		return handled(m, nil)
	case "v":
		m.apiLogPretty = !m.apiLogPretty
		m.refreshAPILogVP()
		m.apiLogVP.GotoTop()
		if m.apiLogPretty {
			m.status = "pretty bodies"
		} else {
			m.status = "raw bodies"
		}
		return handled(m, nil)
	case "x":
		m.confirm = &confirmAction{action: "Clear", subject: "API logs", run: func(m *Model) tea.Cmd {
			m.recorder.Clear()
			m.apiLogSel, m.apiLogHScroll = 0, 0
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			m.status = "cleared API logs"
			return nil
		}}
		return handled(m, nil)
	}
	return m, nil, false
}
