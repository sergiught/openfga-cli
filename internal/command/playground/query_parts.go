package playground

// questionParts is a set of the parts of a query's question, by field label, so
// that a part stays itself in the other modes that show it.
type questionParts uint8

const (
	partUser questionParts = 1 << iota
	partRelation
	partObject
	partUserType
	partObjectType
	partContext // the text the context switch shows
)

var partByLabel = map[string]questionParts{
	"User": partUser, "Relation": partRelation, "Object": partObject,
	"User type": partUserType, "Object type": partObjectType,
}

// withTypes adds the type parts that are filled from an id in parts. A type
// typed by hand does not follow its id.
func (m Model) withTypes(parts questionParts) questionParts {
	for label, src := range typeSources {
		if _, own := m.qmem[label]; !own && parts&partByLabel[src] != 0 {
			parts |= partByLabel[label]
		}
	}
	return parts
}

// modeParts are the parts mode's question is made of.
func (m Model) modeParts(mode string) questionParts {
	labels, _ := queryLabels(mode, m.graph)
	parts := partContext
	for _, l := range labels {
		parts |= partByLabel[l]
	}
	return parts
}

// noteEdits marks as unasked the parts whose field no longer holds what it did
// in before.
func (m *Model) noteEdits(before []string) {
	labels, _ := queryLabels(queryModes[m.qmode], m.graph)
	n, vals := queryFieldCount(queryModes[m.qmode]), m.qform.Values()
	for i, v := range vals {
		if i >= len(before) || v == before[i] {
			continue
		}
		// Another question: nothing is chosen, and there is no list behind it.
		m.result.pick, m.walk = 0, nil
		part := partContext
		switch {
		case i < n:
			part = partByLabel[labels[i]]
		case i == n:
			// The switch alone asks nothing new: the text it shows or hides does.
			text := m.qCtxJSON + m.qCtxTuples
			if len(vals) > n+2 {
				text = vals[n+1] + vals[n+2]
			}
			if text == "" {
				continue
			}
		}
		m.unasked |= m.withTypes(part)
	}
}

// noteUnanswered marks mode's question, refused or failed, as unfinished.
func (m *Model) noteUnanswered(mode string) { m.unasked |= m.withTypes(m.modeParts(mode)) }

// noteAsked marks mode's question as asked.
func (m *Model) noteAsked(mode string) { m.unasked &^= m.withTypes(m.modeParts(mode)) }
