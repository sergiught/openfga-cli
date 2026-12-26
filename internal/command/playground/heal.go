package playground

import (
	tea "charm.land/bubbletea/v2"
)

// outageErr reports a failure that the server's recovery may put right: not the
// request's own fault, and not a list the profile has no right to.
func outageErr(err error) bool {
	return err != nil && !isCallersMistake(err) && !isForbiddenErr(err) && !staleCancel(err) && err != errStopped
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
	var cmds []tea.Cmd
	for sec := secStores; sec <= secAssertions; sec++ {
		if !outageErr(m.loadErr[sec]) || m.sectionLoading(sec) || sec != secStores && m.storeID == "" {
			continue
		}
		switch sec {
		case secStores:
			m.beginLoad()
			m.storesGen++
			m.markLoading(sec)
			m.dropOverviews()
			cmds = append(cmds, loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen))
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
		m.healing[sec] = m.loadGen(sec)
	}
	return tea.Batch(cmds...)
}
