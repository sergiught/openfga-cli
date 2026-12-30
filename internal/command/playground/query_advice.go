package playground

import (
	"regexp"
	"slices"
	"strings"

	"github.com/sergiught/openfga-cli/internal/apilog"
)

// noModelsFound is how the server and the SDK both say a store has no model.
const noModelsFound = "no authorization models found"

const (
	noModelAdvice       = "This store has no model yet. 3, then e: a small example is ready to edit."
	noModelAdviceTyping = "This store has no model yet. esc, 3, then e: a small example is ready to edit."
)

var missingContextRE = regexp.MustCompile(`missing context parameters '\[([^\]]*)\]'`)

// queryAdvice is what to do about a failed query that has one obvious answer,
// or "" for any other error.
func queryAdvice(err error) string {
	if err == nil {
		return ""
	}
	if names := missingContext(err); len(names) > 0 {
		return conditionAdvice(err, names, false)
	}
	if strings.Contains(strings.ToLower(err.Error()), noModelsFound) {
		return noModelAdvice
	}
	return ""
}

// missingContext names the condition values the server said it was not given,
// each once, in the order they came.
func missingContext(err error) []string {
	var names []string
	for _, found := range missingContextRE.FindAllStringSubmatch(err.Error(), -1) {
		for _, name := range strings.FieldsFunc(safeText(found[1]), func(r rune) bool { return r == ' ' || r == ',' }) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

var failedConditionRE = regexp.MustCompile(`relationship condition: '([^']+)'`)

// conditionAdvice is contextAdvice, naming the condition when the server did.
func conditionAdvice(err error, names []string, switchedOn bool) string {
	advice := contextAdvice(names, switchedOn)
	if found := failedConditionRE.FindStringSubmatch(err.Error()); found != nil {
		return "The condition " + safeText(found[1]) + " " + advice + "."
	}
	return advice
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
	return m.failureText(r.err, r.qctx)
}

// worded is r with what is to be said about the relations it could not check.
func (m Model) worded(r queryResultMsg) queryResultMsg {
	if r.why != nil {
		r.note = m.failureText(r.why, r.qctx)
	}
	return r
}

// failureText is the advice for err, or err itself, for a question asked with qc.
func (m Model) failureText(err error, qc queryCtx) string {
	if isConnErr(err) || cutShort(err) {
		return "error: " + m.failReason(err)
	}
	// Someone who has the context on is not told to turn it on.
	on := m.qShowContext || len(qc.context) > 0 || len(qc.contextual) > 0
	if names := missingContext(err); on && len(names) > 0 {
		return conditionAdvice(err, names, true) + otherFailures(err)
	}
	if advice := queryAdvice(err); advice != "" {
		if len(missingContext(err)) > 0 {
			advice += otherFailures(err)
		}
		if advice == noModelAdvice {
			return m.noModelAdvice()
		}
		return advice
	}
	return "error: " + errStr(err)
}

// otherFailures are the lines of err that are not about a missing context
// value, each on a line of its own, so that the advice does not hide them. A
// secret can run over a newline, so they are hidden before the split.
func otherFailures(err error) string {
	var rest string
	for _, line := range strings.Split(apilog.RedactText(err.Error()), "\n") {
		if !missingContextRE.MatchString(line) {
			rest += "\n" + safeText(line)
		}
	}
	return rest
}

// knownNoModel reports that the store was asked for its model and has none. A
// load that failed, is running or never started says nothing either way.
func (m Model) knownNoModel() bool {
	return m.modelLoaded && m.modelID == "" && m.loadErr[secModel] == nil && !m.sectionLoading(secModel)
}

// noModelAdvice is the way to a first model from Tuple Queries. While the fields
// are typed in, 3 would be typed.
func (m Model) noModelAdvice() string {
	if m.editing {
		return noModelAdviceTyping
	}
	return noModelAdvice
}

// refuseNoModel answers a list-relations question on a store without a model:
// there are no relations to ask about, so nothing can be sent. The other
// questions are sent, as a model may have been written since.
func (m *Model) refuseNoModel() {
	m.setQueryError(noModelsFound)
}
