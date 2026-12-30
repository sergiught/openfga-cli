package playground

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// slowAfter is how long a load runs before the screen says how long it has.
const slowAfter = 3 * time.Second

// errStopped is why a section has nothing after esc stopped its load.
var errStopped = errors.New("you stopped waiting")

// startWait notes when sec's load was sent and gives it a context of its own,
// so that esc can stop it alone. The load it replaces is cancelled.
func (m *Model) startWait(sec section) {
	m.loadSince[sec] = m.clock.Now()
	if m.loadStop[sec] != nil {
		m.loadStop[sec]()
	}
	parent := m.reqCtx
	if sec == secStores {
		parent = m.ctx
	}
	m.loadCtx[sec], m.loadStop[sec] = context.WithCancel(parent)
}

// ctxFor is the context sec's load is sent with.
func (m Model) ctxFor(sec section) context.Context {
	if c := m.loadCtx[sec]; c != nil && c.Err() == nil {
		return c
	}
	if sec == secStores {
		return m.ctx
	}
	return m.reqCtx
}

// waited is how long the open section's load, or its question, has been out, 0
// while that is not worth saying.
func (m Model) waited() time.Duration {
	sec := m.section
	var since time.Time
	switch {
	case sec == secQuery && m.queryPendingGen != 0:
		since = m.querySince
	case sec >= secStores && sec <= secAssertions && m.sectionLoading(sec):
		since = m.loadSince[sec]
	}
	if since.IsZero() {
		return 0
	}
	if d := m.clock.Now().Sub(since); d >= slowAfter {
		return d
	}
	return 0
}

// oneRequest reports that the open section's load is a single request, so that
// the request timeout is the load's too. Lists are read page by page, and a
// chosen model is read and then compared with the newest.
func (m Model) oneRequest() bool {
	switch m.section {
	case secModel:
		return m.modelID == ""
	case secAssertions:
		return m.assertAsked != ""
	case secQuery:
		return m.queryPendingOne
	}
	return false
}

// queryStop cancels the question that is out.
func (m Model) queryStop() {
	if m.queryCancel != nil {
		m.queryCancel()
	}
}

// dropQuery gives up the question that is out. Its request goes too: esc no
// longer reaches it.
func (m *Model) dropQuery() {
	m.queryStop()
	m.queryPendingGen = 0
}

// assertStop cancels the assertion run that is out.
func (m Model) assertStop() {
	if m.assertCancel != nil {
		m.assertCancel()
	}
}

// shownRows is how much the open section already shows while it loads.
func (m Model) shownRows() int {
	switch m.section {
	case secStores:
		return len(m.stores)
	case secModel:
		return len(m.graph.Types)
	case secTuples:
		return len(m.tuples)
	case secChanges:
		return len(m.changes)
	case secAssertions:
		return len(m.assertions)
	}
	return 0
}

// escStops reports that esc would stop what the open section waits for: it is
// slow and nothing nearer wants the key.
func (m Model) escStops() bool {
	if m.waited() == 0 || m.section == secQuery && (m.editing || m.showRes || m.historyPicking) {
		return false
	}
	lst := m.activeList()
	picking := m.section == secModel && m.modelPicking
	filtering := lst != nil && (lst.SettingFilter() || lst.FilterApplied())
	return !m.dialogOpen() && !m.helpOpen && m.pal == nil && !m.editorOpen &&
		!picking && !filtering && !m.panelFocused() && !m.detailShown() && m.sh.SidebarShown() != shell.SidebarOver
}

// stopWaiting cancels what the open section waits for. What it already shows
// stays.
func (m *Model) stopWaiting() tea.Cmd {
	sec := m.section
	if sec == secQuery {
		m.setQueryError("You stopped waiting")
		m.status = ""
		return nil
	}
	if m.loadStop[sec] != nil {
		m.loadStop[sec]()
	}
	// A new generation drops an answer that was already on its way.
	switch sec {
	case secStores:
		m.storesGen++
	case secModel:
		m.modelGen++
	case secTuples:
		m.tuplesGen++
	case secChanges:
		m.cancelChangesLoad()
		m.changesGen++
		m.changesLoading = 0
		// Rows kept over a write are old: the next visit reads them.
		m.changesStale = true
	case secAssertions:
		m.assertLoadGen++
		m.assertAsked = ""
	}
	m.loadingGen[sec] = 0
	if m.shownRows() > 0 {
		return m.toasts.Push(toast.Info, "You stopped waiting")
	}
	m.loadErr[sec] = errStopped
	return nil
}

// waiting reports that sec shows its loading line: something is loading, and it
// is not a section the person stopped waiting for.
func (m Model) waiting(sec section) bool {
	return m.loading && (m.loadErr[sec] != errStopped || m.sectionLoading(sec))
}

// sectionLoadingLine is loadingLine, and after a while how long it has been.
func (m Model) sectionLoadingLine(words string, w int) string {
	line := m.loadingLine(words, w)
	d := m.waited()
	if d == 0 || !m.rateLimitedUntil.IsZero() {
		return line
	}
	line += "\n" + ansi.Wrap(m.waitText(d), max(w, 1), "")
	if m.escStops() {
		line += "\n" + ansi.Wrap("esc stops it", max(w, 1), "")
	}
	return line
}

// waitText is how long it has been, and when it gives up where that is known.
func (m Model) waitText(d time.Duration) string {
	text := fmt.Sprintf("waiting %d s", int(d/time.Second))
	if limit := m.cli.RequestTimeout; limit > d && m.oneRequest() {
		text += fmt.Sprintf(", gives up at %d s", int(limit/time.Second))
	}
	return text
}

// waitNote is the status row's word for a slow load over rows, which have no
// room for a loading line.
func (m Model) waitNote() string {
	d := m.waited()
	if d == 0 || m.shownRows() == 0 || !m.rateLimitedUntil.IsZero() {
		return ""
	}
	return fmt.Sprintf("waiting %d s", int(d/time.Second))
}
