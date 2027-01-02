package playground

import (
	"errors"
	"net/http"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
)

// outageErr reports a failure that the server's recovery may put right: not the
// request's own fault, and not a list the profile has no right to.
func outageErr(err error) bool {
	return err != nil && !isCallersMistake(err) && !isForbiddenErr(err) && !staleCancel(err) && err != errStopped
}

// serverAway reports a failure to reach the server, or to get an answer from
// behind the gateway in front of it.
func serverAway(err error) bool {
	var apiErr *openfga.ErrorResponse
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode() {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
	}
	return isConnErr(err) || cutShort(err)
}

// healAnswer reports the answer to a load that heal sent, and whose it is. It
// starts no other round, so that a server that comes and goes is not asked in
// a loop.
func (m Model) healAnswer(msg tea.Msg) (section, bool) {
	var sec section
	var gen int
	switch msg := msg.(type) {
	case storesLoadedMsg:
		sec, gen = secStores, msg.gen
	case modelLoadedMsg:
		sec, gen = secModel, msg.gen
	case tuplesLoadedMsg:
		sec, gen = secTuples, msg.gen
	case changesLoadedMsg:
		sec, gen = secChanges, msg.gen
	case assertionsLoadedMsg:
		sec, gen = secAssertions, msg.gen
	default:
		return 0, false
	}
	return sec, m.healing[sec] != 0 && m.healing[sec] == gen
}

// heal loads again, once, every section that failed while the server was away.
// Only reads are repeated.
func (m *Model) heal() tea.Cmd {
	cmds, sent := m.reloadFailed()
	for _, sec := range sent {
		m.healing[sec] = m.loadGen(sec)
	}
	return tea.Batch(cmds...)
}

// retriesOnR reports that r means "try again" here: the server is out and the
// section has no reload of its own. In Tests r runs the tests.
func (m Model) retriesOnR() bool {
	return m.outage && m.section != secTestResults && !m.advertisesKey("r")
}

// failedQuestion is the question on screen that the server's being away left
// without an answer.
func (m Model) failedQuestion() (histEntry, bool) {
	r := m.result
	if m.section != secQuery || !m.resultShown() || r.mode == "" || m.explaining() || !outageErr(r.err) {
		return histEntry{}, false
	}
	return histEntry{mode: r.mode, vals: r.vals, qctx: r.qctx}, true
}

// retry is r for such a section. It loads what failed, or else the stores, to
// learn whether the server is back. The person asked, so unlike heal's loads
// these count as any other.
func (m *Model) retry() tea.Cmd {
	gen := m.storesGen
	cmds, sent := m.reloadFailed()
	if len(sent) == 0 && !m.sectionLoading(secStores) {
		cmds = append(cmds, m.reloadStores())
	}
	if m.storesGen != gen {
		m.retryStoresGen = m.storesGen
	}
	return tea.Batch(cmds...)
}

func (m *Model) reloadStores() tea.Cmd {
	m.beginLoad()
	m.storesGen++
	m.markLoading(secStores)
	m.dropOverviews()
	return loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen)
}

// reloadFailed loads again each section that failed, and names them.
func (m *Model) reloadFailed() (cmds []tea.Cmd, sent []section) {
	for sec := secStores; sec <= secAssertions; sec++ {
		if !outageErr(m.loadErr[sec]) || m.sectionLoading(sec) || sec != secStores && m.storeID == "" {
			continue
		}
		switch sec {
		case secStores:
			cmds = append(cmds, m.reloadStores())
		case secModel:
			m.beginLoad()
			m.modelGen++
			m.markLoading(sec)
			m.modelReloadGen = m.modelGen
			if m.modelFollows {
				cmds = append(cmds, loadModelCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelGen))
			} else {
				cmds = append(cmds, m.startModelCmd())
			}
		case secTuples:
			m.beginLoad()
			m.tuplesGen++
			m.markLoading(sec)
			m.dropObjectTuples()
			cmds = append(cmds, m.tuplesReloadCmd())
		case secChanges:
			m.beginLoad()
			m.changesGen++
			cmds = append(cmds, m.loadChanges())
		case secAssertions:
			if m.assertionsWriting { // the write reloads them itself
				continue
			}
			m.beginLoad()
			m.assertLoadGen++
			cmds = append(cmds, m.loadAssertions(m.modelID))
		default:
			continue
		}
		sent = append(sent, sec)
	}
	return cmds, sent
}
