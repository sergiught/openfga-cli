package playground

import (
	"regexp"
	"strings"
)

// noModelsFound is how the server and the SDK both say a store has no model.
const noModelsFound = "no authorization models found"

const noModelAdvice = "This store has no model yet: press 3, then e to write one"

var missingContextRE = regexp.MustCompile(`missing context parameters '\[([^\]]*)\]'`)

// queryAdvice is what to do about a failed query that has one obvious answer,
// or "" for any other error.
func queryAdvice(err error) string {
	if err == nil {
		return ""
	}
	if names := missingContext(err); len(names) > 0 {
		return contextAdvice(names, false)
	}
	if strings.Contains(strings.ToLower(err.Error()), noModelsFound) {
		return noModelAdvice
	}
	return ""
}

// missingContext names the condition values the server said it was not given.
func missingContext(err error) []string {
	found := missingContextRE.FindStringSubmatch(err.Error())
	if found == nil {
		return nil
	}
	return strings.FieldsFunc(safeText(found[1]), func(r rune) bool { return r == ' ' || r == ',' })
}

func contextAdvice(names []string, switchedOn bool) string {
	them := "it"
	if len(names) > 1 {
		them = "them"
	}
	do := "turn on Context and add " + them
	if switchedOn {
		do = "add " + them + " to Context"
	}
	return "needs " + strings.Join(names, ", ") + ": " + do
}

// answerError is the text that stands where a failed query's answer would.
func (m Model) answerError(r queryResultMsg) string {
	// Someone who has the context on is not told to turn it on.
	on := m.qShowContext || len(r.qctx.context) > 0 || len(r.qctx.contextual) > 0
	if names := missingContext(r.err); on && len(names) > 0 {
		return contextAdvice(names, true)
	}
	if advice := queryAdvice(r.err); advice != "" {
		return advice
	}
	return "error: " + errStr(r.err)
}

// knownNoModel reports that the store was asked for its model and has none. A
// load that failed, is running or never started says nothing either way.
func (m Model) knownNoModel() bool {
	return m.modelLoaded && m.modelID == "" && m.loadErr[secModel] == nil && !m.sectionLoading(secModel)
}

// refuseNoModel answers a list-relations question on a store without a model:
// there are no relations to ask about, so nothing can be sent. The other
// questions are sent, as a model may have been written since. The fields let go as they do for a sent one, so that 3 opens the model.
func (m *Model) refuseNoModel() {
	m.editing = false
	m.qform.Blur()
	m.setQueryError(noModelsFound)
}
