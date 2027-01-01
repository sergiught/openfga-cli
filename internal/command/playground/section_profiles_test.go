package playground

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// profilesModel is the Profiles screen with the active profile, "one", and
// "two", which has a token.
func profilesModel(t *testing.T, w, h int) Model {
	t.Helper()
	m := playground(t, w, h)
	m.cli.Config.Set("one", config.Profile{APIURL: "https://one.example"})
	m.cli.Config.Set("two", config.Profile{
		APIURL: "https://two.example", StoreID: "01MA55ABCDEFGHJKMNPQRSGB9Q",
		Auth: config.Auth{Method: config.AuthAPIToken, Token: "hunter2-secret"},
	})
	require.NoError(t, m.cli.Config.Use("one"))
	m.profile, m.apiURL, m.section = "one", "https://one.example", secProfiles
	m.profileURL = m.apiURL
	m.populateProfiles()
	return m
}

func lineWith(t *testing.T, m Model, text string) string {
	t.Helper()
	for _, l := range strings.Split(seen(m), "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	require.Failf(t, "not on screen", "%q\n%s", text, seen(m))
	return ""
}

func TestProfilesAreATableThatDropsTheSignInFirst(t *testing.T) {
	m := profilesModel(t, 150, 42)
	for _, want := range []string{"Name", "API URL", "Sign-in", "Store"} {
		lineWith(t, m, want)
	}
	row := lineWith(t, m, "https://two.example")
	assert.Contains(t, row, "api_token")
	assert.Contains(t, row, "01MA55…GB9Q")
	assert.Regexp(t, `● +one`, seen(m))
	assert.NotRegexp(t, `● +two`, row) // the panel beside the row has a mark of its own
	assert.NotContains(t, seen(m), "hunter2")

	m = sized(t, m, 80, 24)
	assert.Contains(t, lineWith(t, m, "two"), "https://two.example")

	m = sized(t, m, 60, 16)
	assert.NotContains(t, seen(m), "Sign-in")
	assert.Contains(t, seen(m), "two")
	assert.Contains(t, seen(m), "active · ")
}

func TestTheActiveProfileIsMarkedWithoutGlyphs(t *testing.T) {
	defer icons.Apply(icons.Current())
	icons.Apply(icons.ModeOff)
	m := profilesModel(t, 150, 42)
	assert.Regexp(t, `> +one`, seen(m))
	assert.NotRegexp(t, `> +two`, seen(m))
}

func TestSwitchIsNotOfferedOnTheActiveProfile(t *testing.T) {
	m := profilesModel(t, 150, 42)
	labels := func() (out []string) {
		for _, b := range m.sidePanel().Buttons {
			out = append(out, b.Label)
		}
		return out
	}
	assert.Equal(t, []string{"Edit"}, labels())
	m.profilesList.SelectID("two")
	assert.Equal(t, []string{"Switch", "Edit", "Delete"}, labels())
}
