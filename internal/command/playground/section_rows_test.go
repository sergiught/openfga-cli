package playground

import (
	"fmt"
	"strings"
	"testing"
	"time"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func profileRow(t *testing.T, m Model, name string) string {
	t.Helper()
	for _, l := range strings.Split(ansi.Strip(m.profilesList.View()), "\n") {
		if strings.Contains(l, " "+name+" ") {
			return l
		}
	}
	require.Failf(t, "no row", "%q\n%s", name, ansi.Strip(m.profilesList.View()))
	return ""
}

func TestTheProfileRowFollowsItsStore(t *testing.T) {
	const first, second = "01MA55ABCDEFGHJKMNPQRSAAAA", "01MA55ABCDEFGHJKMNPQRSBBBB"
	m := profilesModel(t, 150, 42)
	m.stores = []openfga.Store{{ID: first, Name: "first"}}
	m.populateStores()
	m.section, m.focus = secStores, shell.FocusPanel
	m = feed(t, m, key("enter"))
	m.profilesList.SelectID("two")
	assert.Contains(t, profileRow(t, m, "one"), "01MA55…AAAA")

	m = feed(t, m, storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), store: openfga.Store{ID: second, Name: "second"}})
	assert.Contains(t, profileRow(t, m, "one"), "01MA55…BBBB")

	m = feed(t, m, storeDeletedMsg{origin: m.mutationOrigin("", "", m.storeDeleteGen), id: second})
	assert.NotContains(t, profileRow(t, m, "one"), "01MA55")
	sel, _ := m.profilesList.Selected()
	assert.Equal(t, "two", sel.ID, "the highlighted row stays")
}

func TestALongNameIsCutBeforeItTakesTheColumns(t *testing.T) {
	const store = "a-store-with-a-very-long-name-for-the-acme-production"
	const profile = "production-europe-west-primary-cluster-eu1"
	m := profilesModel(t, 80, 24)
	m.cli.Config.Set(profile, config.Profile{APIURL: "https://three.example"})
	m.populateProfiles()
	list := ansi.Strip(m.profilesList.View())
	assert.NotContains(t, list, profile)
	assert.Regexp(t, `produc[a-z-]*…[a-z0-9-]*eu1`, list)
	assert.Contains(t, list, "Sign-in")

	m.stores = []openfga.Store{{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: store, CreatedAt: time.Now().Add(-time.Hour)}}
	m.section = secStores
	m.populateStores()
	list = ansi.Strip(m.storesList.View())
	assert.Regexp(t, `a-store[a-z-]*…[a-z-]*production`, list)
	assert.Contains(t, list, "Created")
}

func TestTheTokenURLIsShownWithoutItsPassword(t *testing.T) {
	m := profilesModel(t, 150, 42)
	m.cli.Config.Set("two", config.Profile{APIURL: "https://bob:APIPW@two.example", Auth: config.Auth{
		Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s",
		TokenURL: "https://bob:TOKPW@issuer.example.com/t",
	}})
	m.populateProfiles()
	m.profilesList.SelectID("two")
	_, card := m.profilePreview()
	for _, text := range []string{ansi.Strip(card), seen(m), ansi.Strip(m.profilesList.View())} {
		assert.NotContains(t, text, "TOKPW")
		assert.NotContains(t, text, "APIPW")
	}
	assert.Contains(t, ansi.Strip(card), "issuer.example.com")
}

func TestEveryChangeKeepsItsAgeAndTheyShareAForm(t *testing.T) {
	change := func(user, object string) openfga.TupleChange {
		return openfga.TupleChange{
			Operation: "TUPLE_OPERATION_WRITE",
			TupleKey:  openfga.TupleKey{User: user, Relation: "viewer", Object: object},
			Timestamp: time.Now().Add(-3 * time.Hour),
		}
	}
	long := change("user:an-extremely-long-user-name", "document:a-very-long-document-name-here")
	ov := &storeOverview{feed: changeFeed{changes: []openfga.TupleChange{change("user:a", "doc:1"), long}}}
	m := playground(t, 150, 42)
	for _, w := range []int{37, 41, 46, 52, 68} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			lines := m.overviewChangeRows(ov, w, 40)[2:]
			text := ansi.Strip(strings.Join(lines, "\n"))
			assert.Equal(t, 2, strings.Count(text, "3h ago"), text)
			assert.NotRegexp(t, `user:a +viewer`, text, "the short one takes two lines too")
			for _, l := range lines {
				assert.LessOrEqual(t, lipgloss.Width(l), w, text)
			}
		})
	}
}

func TestTheCreatedTimeAges(t *testing.T) {
	m := playground(t, 150, 42)
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	m.section = secStores
	m.stores = []openfga.Store{{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "s", CreatedAt: now}}
	m.populateStores()
	assert.Contains(t, ansi.Strip(m.storesList.View()), "just now")

	now = now.Add(2 * time.Minute)
	nm, _ := m.Update(changeAgesDueMsg{})
	assert.Contains(t, ansi.Strip(nm.(Model).storesList.View()), "2m ago")
}
