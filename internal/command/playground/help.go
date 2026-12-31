package playground

import "strings"

// What ? says besides the keys.

// helpTitle names the view whose keys ? lists.
func (m Model) helpTitle() string {
	name := strings.ToUpper(sectionNames[m.section])
	switch {
	case m.editorOpen:
		return name + " · EDIT DSL (vim keys)"
	case m.section == secModel && m.opt.view == optReview:
		return name + " · OPTIMIZE"
	case m.section == secModel && m.opt.view == optBench:
		return name + " · BENCHMARK"
	case m.section == secQuery && m.showRes:
		return name + " · WHY"
	case m.section == secTestResults && m.coverageShown():
		return name + " · COVERAGE"
	}
	return name
}

// helpIdea is what the view in front is for, in words a newcomer has: it names
// what is shown and what it is good for.
func (m Model) helpIdea() string {
	switch {
	case m.editorOpen:
		return "This is the model written as text. Change the rules here and apply them: the store gets them as a new model version. " +
			"It works like vim: i starts typing and esc stops."
	case m.section == secModel && m.opt.view == optReview:
		return "The optimizer suggests rewrites of the model that make checks take less work. " +
			"Accept the ones you want and write them as a new model version. Nothing changes until you do."
	case m.section == secModel && m.opt.view == optBench:
		return "The benchmark measures how much work checks take with this model. " +
			"It runs inside this program on made-up tuples, so your store is not touched and the times are only a guide."
	case m.section == secModel && m.graphView == 1:
		return "The cost view marks how much work it takes the server to check each relation, from cheap to costly. " +
			"∞ marks work that grows with your data, for instance with groups inside groups."
	case m.section == secQuery && m.showRes:
		return "This shows why the check was answered that way: the rules of the model that lead to the relation, " +
			"followed down to the users and usersets they reach."
	case m.section == secTestResults && m.coverageShown():
		return "Coverage shows which parts of the model your tests reach, and which none of them has tried."
	}
	return sectionIdeas[m.section]
}

var sectionIdeas = [...]string{
	secProfiles: "A profile is a saved connection: which OpenFGA server to talk to, how to sign in and which store to use. " +
		"Keep one for each server you work with. Switching it changes what every other section shows.",
	secStores: "A store is one application's own space on the server: its model, its tuples and its assertions. " +
		"Nothing is shared between stores. Open one, and Model, Tuples and the other sections show what it holds.",
	secModel: "The model is the rules: which relations each type has, and where each comes from. " +
		"In an opened type, ← means given directly, = follows from another relation and ⇡ is inherited from a related object. " +
		"Applying a change adds a new version, and the old ones stay.",
	secTuples: "A tuple is one fact: this user has this relation to this object. " +
		"A check combines the facts with the rules of the model, so adding or deleting a tuple can change its answer.",
	secChanges: "This is the history of the store's tuples: writes and deletes, the newest first. " +
		"Use it to see what changed and when.",
	secQuery: "Here you ask the model and the tuples a question: check asks whether a user may do something, " +
		"list-objects what a user can reach, list-users who can reach an object and list-relations how a user is linked to it. " +
		"After a check, w shows why.",
	secAssertions: "An assertion is a check with the answer you expect, stored with this model version. " +
		"Run them after a change to see that the answers are still the ones you meant.",
	secTestResults: "A test file holds its own tuples and the answers it expects from them. " +
		"The tests run inside this program and never write to your store.",
	secAPILogs: "These are the requests this program sent to the server, each with the reply it got. " +
		"Use them to see what happened behind a screen, or to copy one as a curl command.",
}

// helpWords are OpenFGA's words, each with the one meaning the program gives it.
var helpWords = [][2]string{
	{"store", "one application's own space on the server"},
	{"model", "the rules: which relations each type has"},
	{"type", "a kind of thing, such as user, team or document"},
	{"relation", "a way a user can be linked to an object, such as viewer"},
	{"tuple", "one fact: a user has a relation to an object"},
	{"user", "who has the relation: user:anne, a userset, or user:* for every user"},
	{"object", "the thing the relation is on, such as document:roadmap"},
	{"userset", "a group named by a relation: team:eng#member is everyone who is a member of team eng"},
	{"condition", "a test from the model on a tuple, which counts only while the test holds"},
	{"assertion", "a check with the answer you expect, kept on the server, with this model version"},
	{"test", "A question with its expected answer, kept in a file. Runs on its own tuples, without a server."},
	{"workspace", "A folder with an ofga.yaml: the model and its tests."},
}

const helpMore = "Look a word up: ofga docs search <word>"
