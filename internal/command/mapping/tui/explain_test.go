package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

const whatIsAMapping = `A mapping turns events, such as "user joined org", into tuples.`

func TestTheStartScreenSaysWhatAMappingIs(t *testing.T) {
	h := newStartHarness(t, nil)
	for _, size := range [][2]int{{100, 30}, {60, 20}} {
		h.send(windowSize(size))
		v := spaced(h.view())
		for _, want := range []string{"A mapping turns events", "into tuples.", "New blank mapping"} {
			if !strings.Contains(v, want) {
				t.Errorf("%v: the start screen lacks %q:\n%s", size, want, h.view())
			}
		}
	}
	h.send(windowSize([2]int{120, 40}))
	for _, want := range []string{whatIsAMapping, "user joined org → rule → user:anne member org:acme"} {
		if !strings.Contains(h.view(), want) {
			t.Errorf("the start screen lacks %q:\n%s", want, h.view())
		}
	}
}

func TestEmptyListsSayWhatGoesThere(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		open       func(*Session) component
	}{
		{"rules", "A rule turns one kind of event into tuples.", func(s *Session) component { return newRulesHub(s) }},
		{"tuples", "A tuple says who has which relation to what.", func(s *Session) component { return newTupleList(s, Focus{Rule: 0}) }},
		{"filters", "A tuple filter picks existing tuples to delete or keep in step.", func(s *Session) component { return newFilterList(s, Focus{Rule: 0}) }},
		{"variables", "A variable names an expression so that tuples can reuse it.", func(s *Session) component { return newVarList(s, Focus{Rule: 0}) }},
		{"tests", "A test is one event and the tuples it must produce.", func(s *Session) component { return newTestList(s, Focus{Rule: 0}) }},
	} {
		h := freshWs(t, emptyDoc(tc.name == "rules"))
		c := tc.open(h.w.sess)
		got := spaced(plain(c.View(50, 14)))
		if !strings.Contains(got, tc.want) || !strings.Contains(got, "Press") {
			t.Errorf("%s: the empty list says %q, want %q and its key", tc.name, got, tc.want)
		}
	}
}

func TestAPaneExplainsItselfBesideItsTitle(t *testing.T) {
	h := loadedWs(t, explainSrc)
	h.resize(100, 30)
	if v := h.view(); !strings.Contains(v, "events into tuples") {
		t.Errorf("Rules does not say what it lists:\n%s", v)
	}
	h.press("3")
	if v := h.view(); !strings.Contains(v, "0 of 1 pass") {
		t.Errorf("Tests does not sum up its runs:\n%s", v)
	}
}

const explainSrc = `version: "1"
rules:
  - name: user joined org
    when: input.type == "user.joined_org"
    tuples:
      - {user: "user:{{ input.data.user_id }}", relation: "member", object: "organization:{{ input.data.org_id }}"}
tests:
  - name: alice joins
    input: {type: user.joined_org, data: {user_id: alice, org_id: acme}}
    expect_tuples:
      - {user: "user:alice", relation: member, object: "organization:other"}
`

func windowSize(s [2]int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: s[0], Height: s[1]} }

// emptyDoc has no rule, or one rule with nothing in it.
func emptyDoc(noRules bool) *mapping.Document {
	if noRules {
		return &mapping.Document{}
	}
	return &mapping.Document{Rules: []mapping.Rule{{Name: "r"}}}
}

// spaced is a view with every run of blanks as one space, so that a sentence
// the pane wrapped still reads whole.
func spaced(view string) string { return strings.Join(strings.Fields(view), " ") }

func TestAPressOnAnEmptyListsKeyActsAsTheKeyDoes(t *testing.T) {
	h := loadedWs(t, explainSrc)
	openPart(h, 2)
	v := h.view()
	if !strings.Contains(v, "No variables yet.") {
		t.Fatalf("not on the empty variables:\n%s", v)
	}
	before := h.w.stacks[paneRules].top()
	h.clickText("to add one.")
	if h.w.stacks[paneRules].top() == before {
		t.Errorf("the press on the hint opened nothing:\n%s", h.view())
	}
}

func TestAnEmptyRulesListSaysWhatARuleIsOnce(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {80, 24}, {60, 20}} {
		h := freshWs(t, emptyDoc(true))
		h.resize(size[0], size[1])
		if v := spaced(h.view()); strings.Count(v, "turns one kind of event") != 1 {
			t.Errorf("%v: want the sentence once:\n%s", size, h.view())
		}
	}
}
