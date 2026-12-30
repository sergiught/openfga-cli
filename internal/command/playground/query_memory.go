package playground

// keptKey names a store as one profile sees it: two servers may hold a store of
// the same ID. A profile whose address was put right keeps what it had.
type keptKey struct{ profile, storeID string }

// keptQuestion is what Tuple Queries and the tuple filters held when a store
// was left. It lasts as long as the program and is never written anywhere.
type keptQuestion struct {
	mode        int
	vals        []string
	qmem        map[string]string
	showContext bool
	ctxJSON     string
	ctxTuples   string
	history     []histEntry
	filter      tupleFilter
	find        string // the "/" term over the tuple list
}

// keepQuestion remembers the question of the store being left.
func (m *Model) keepQuestion() {
	if m.storeID == "" || m.qform == nil {
		return
	}
	k := keptQuestion{
		mode: m.qmode, vals: m.qform.Values(), qmem: m.qmem,
		showContext: m.qShowContext, ctxJSON: m.qCtxJSON, ctxTuples: m.qCtxTuples,
		history: m.history, filter: m.tupleFilters.wanted,
	}
	if m.tuplesList.FilterApplied() {
		k.find = m.tuplesList.Model.FilterValue()
	}
	if m.kept == nil {
		m.kept = map[keptKey]keptQuestion{}
	}
	m.kept[keptKey{m.storeProfile, m.storeID}] = k
}

// restoreQuestion builds the query form for the store just switched to: as it
// was left and not yet run, or blank for one not seen before.
func (m *Model) restoreQuestion() {
	k, ok := m.kept[keptKey{m.storeProfile, m.storeID}]
	m.qShowContext, m.qCtxJSON, m.qCtxTuples = k.showContext, k.ctxJSON, k.ctxTuples
	if ok {
		m.qmode = k.mode
	}
	m.rebuildQueryForm()
	if !ok {
		return
	}
	m.qform.SetValues(k.vals)
	m.qmem, m.history = k.qmem, k.history
	// Unrun, so a letter typed next is not taken for the start of another.
	m.unasked = m.modeParts(queryModes[m.qmode])
	// The first read sends the filter; the list's find narrows what it brings.
	m.tupleFilters.wanted, m.tupleFilters.draft = k.filter, k.filter
	if k.find != "" {
		m.tuplesList.Model.SetFilterText(k.find)
		m.tuplesList.KeepFilter()
	}
}
