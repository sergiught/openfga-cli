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
	partContext // the switch and what it shows
)

var partByLabel = map[string]questionParts{
	"User": partUser, "Relation": partRelation, "Object": partObject,
	"User type": partUserType, "Object type": partObjectType,
}

// withTypes adds the type parts that are filled from an id in parts.
func withTypes(parts questionParts) questionParts {
	if parts&partUser != 0 {
		parts |= partUserType
	}
	if parts&partObject != 0 {
		parts |= partObjectType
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
	for i, v := range m.qform.Values() {
		if i >= len(before) || v == before[i] {
			continue
		}
		part := partContext
		if i < queryFieldCount(queryModes[m.qmode]) {
			part = partByLabel[labels[i]]
		}
		m.unasked |= withTypes(part)
	}
}

// noteUnanswered marks mode's question, refused or failed, as unfinished.
func (m *Model) noteUnanswered(mode string) { m.unasked |= withTypes(m.modeParts(mode)) }

// noteAsked marks mode's question as asked.
func (m *Model) noteAsked(mode string) { m.unasked &^= withTypes(m.modeParts(mode)) }
