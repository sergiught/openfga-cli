package playground

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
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

// waited is how long the open section's load has been out, 0 while that is not
// worth saying.
func (m Model) waited() time.Duration {
	sec := m.section
	if sec < secStores || sec > secAssertions || m.loadSince[sec].IsZero() || !m.sectionLoading(sec) {
		return 0
	}
	if d := m.clock.Now().Sub(m.loadSince[sec]); d >= slowAfter {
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
	}
	return false
}

// escStops reports that esc would stop the open section's load: it is slow, the
// loading line is what stands there, and nothing nearer wants the key.
func (m Model) escStops() bool {
	if m.waited() == 0 {
		return false
	}
	var rows int
	switch m.section {
	case secStores:
		rows = len(m.stores)
	case secModel:
		rows = len(m.graph.Types)
	case secTuples:
		rows = len(m.tuples)
	case secChanges:
		rows = len(m.changes)
	case secAssertions:
		rows = len(m.assertions)
	}
	lst := m.activeList()
	picking := m.section == secModel && m.modelPicking
	filtering := lst != nil && (lst.SettingFilter() || lst.FilterApplied())
	return rows == 0 && !m.dialogOpen() && !m.helpOpen && m.pal == nil && !m.editorOpen &&
		!picking && !filtering && !m.panelFocused() && !m.detailShown() && m.sh.SidebarShown() != shell.SidebarOver
}

// stopWaiting cancels the open section's load.
func (m *Model) stopWaiting() {
	sec := m.section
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
	case secAssertions:
		m.assertLoadGen++
		m.assertAsked = ""
	}
	m.loadingGen[sec] = 0
	m.loadErr[sec] = errStopped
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
	since := fmt.Sprintf("waiting %d s", int(d/time.Second))
	if limit := m.cli.RequestTimeout; limit > d && m.oneRequest() {
		since += fmt.Sprintf(", gives up at %d s", int(limit/time.Second))
	}
	line += "\n" + ansi.Wrap(since, max(w, 1), "")
	if m.escStops() {
		line += "\n" + ansi.Wrap("esc stops it", max(w, 1), "")
	}
	return line
}
