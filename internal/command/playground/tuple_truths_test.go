package playground

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

func TestAnAgeKeepsItsWordsUntilItHoldsNoLonger(t *testing.T) {
	const day, month, year = 24 * time.Hour, 30 * 24 * time.Hour, 365 * 24 * time.Hour
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for name, age := range map[string]time.Duration{
		"seconds":   20 * time.Second,
		"minutes":   5*time.Minute + 7*time.Second,
		"hours":     3*time.Hour + time.Minute,
		"days":      5*day + time.Hour,
		"months":    2*month + day,
		"11 months": 11*month + day,
		"years":     year + day,
	} {
		at := now.Add(-age)
		until := now.Add(ageHolds(now, at))
		assert.Equal(t, ago(now, at), ago(until.Add(-time.Nanosecond), at), "%s: just before", name)
		assert.NotEqual(t, ago(now, at), ago(until, at), "%s: at it", name)
	}
}

func TestACutFindStartsInTheColumnOfTheNamesItStandsFor(t *testing.T) {
	// column is where words start on the first line that has them.
	column := func(screen, words string) int {
		for _, line := range strings.Split(screen, "\n") {
			if at := strings.Index(line, words); at >= 0 {
				return ansi.StringWidth(line[:at])
			}
		}
		t.Fatalf("no %q:\n%s", words, screen)
		return 0
	}
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		m := cutTuples(t, sized(t, openStore(t, secTuples), size[0], size[1]))
		names := column(seen(m), "user:u0")
		m = press(t, m, "/")
		for _, r := range "zzz" {
			var cmd tea.Cmd
			m, cmd = send(t, m, key(string(r)))
			for _, msg := range collectMsgs(cmd) {
				m, _ = send(t, m, msg)
			}
		}
		m = press(t, m, "enter")
		assert.Equal(t, names, column(seen(m), "Not in the first"), "size %v\n%s", size, seen(m))
	}
}

func TestATupleThatExcludesDoesNotClaimAWayThatIsLeft(t *testing.T) {
	g := dslGraph(t, `type document
  relations
    define banned: [user]
    define editor: [user]
    define owner: [user]
    define viewer: (editor but not banned) or owner
`)
	banned := tupleOn("user:anne", "document:roadmap")
	banned.Key.Relation = "banned"
	m := tuplesModel(t, &objectStub{}, 141, 38, banned)
	m.graph = *g
	said := strings.Join(strings.Fields(detailText(m)), " ")
	assert.Contains(t, said, "banned here can take away viewer.")
	assert.NotContains(t, said, "banned here takes away")
}
