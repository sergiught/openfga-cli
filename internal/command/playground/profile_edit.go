package playground

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// editedAuth is the sign-in an edit leaves behind. With the method unchanged it
// is the stored one with only the form's fields replaced, so that what the form
// does not show (key_id, a private_key_jwt's scopes) is not lost. A new method
// takes nothing over: no secret follows from one flow to another.
func editedAuth(prev, form config.Auth) config.Auth {
	if form.Method != prev.Method && (form.Method != config.AuthNone || prev.Method != "") {
		return form
	}
	// A blank secret field means "keep the current secret": they are never
	// pre-filled into the form. A new token URL is not given the old one.
	typed := form.ClientSecret
	preserveProfileSecrets(&form, prev)
	if !sameServer(form.TokenURL, prev.TokenURL) {
		form.ClientSecret = typed
	}
	next := prev
	switch form.Method {
	case config.AuthAPIToken:
		next.Token = form.Token
	case config.AuthClientCredentials:
		next.ClientID, next.ClientSecret, next.TokenURL, next.Audience =
			form.ClientID, form.ClientSecret, form.TokenURL, form.Audience
		next.Scopes = form.Scopes
		if len(next.Scopes) == 0 {
			next.Scopes = nil
		}
	case config.AuthPrivateKeyJWT:
		next.ClientID, next.TokenURL, next.Audience = form.ClientID, form.TokenURL, form.Audience
		next.APIAudience, next.KeyFile, next.SigningMethod = form.APIAudience, form.KeyFile, form.SigningMethod
		next.PrivateKey = form.PrivateKey
	}
	return next
}

// newProfileForm builds the add or edit profile form, asking for a secret where
// there is none that the edit could keep.
func (m Model) newProfileForm(add bool, method string, w int) *field.Form {
	var stored config.Profile
	if !add {
		stored, _ = m.cli.Config.Get(m.profileEditName)
	}
	auth := stored.ResolvedAuth()
	kept, missing := auth.Token, "token required"
	if method == config.AuthClientCredentials {
		kept, missing = auth.ClientSecret, "client secret required"
	}
	var f *field.Form
	f = buildProfileForm(add, method, w, func(typed string) error {
		urlAt := 0
		if add {
			urlAt = 1
		}
		keeps := !add && kept != "" && method == auth.Method && sameServer(f.Values()[urlAt], stored.APIURL)
		why := missing
		if keeps && method == config.AuthClientCredentials {
			at := slices.Index(profileFieldKeys(add, method), "token_url")
			if keeps = sameServer(f.Values()[at], auth.TokenURL); !keeps {
				why += ": the token URL changed"
			}
		}
		if typed == "" && !keeps {
			return errors.New(why)
		}
		return nil
	})
	return f
}

// sameServer reports whether two API URLs name one server. A profile without a
// URL uses the default one.
func sameServer(a, b string) bool {
	trim := func(u string) string {
		return strings.TrimSuffix(strings.TrimSpace(cmp.Or(u, config.DefaultAPIURL)), "/")
	}
	return trim(a) == trim(b)
}

// onNewServer drops what belongs to the server a profile leaves: its headers,
// and the store and model unless the form now names others. It reports whether
// there was anything to drop.
func onNewServer(stored, form *config.Profile) bool {
	dropped := len(stored.Headers) > 0
	stored.Headers = nil
	if form.StoreID == stored.StoreID {
		dropped, form.StoreID = dropped || form.StoreID != "", ""
	}
	if form.ModelID == stored.ModelID {
		dropped, form.ModelID = dropped || form.ModelID != "", ""
	}
	return dropped
}

// profileFieldKeys names what each field of buildProfileForm holds, in order.
func profileFieldKeys(add bool, method string) []string {
	var keys []string
	if add {
		keys = append(keys, "name")
	}
	keys = append(keys, "api_url", "store_id", "model_id", "method")
	switch method {
	case config.AuthAPIToken:
		keys = append(keys, "token")
	case config.AuthClientCredentials:
		keys = append(keys, "client_id", "client_secret", "token_url", "audience", "scopes")
	case config.AuthPrivateKeyJWT:
		keys = append(keys, "client_id", "token_url", "assertion_audience", "api_audience", "key_file", "signing_method")
	}
	return keys
}

// selectProfile highlights name in the Profiles list.
func (m *Model) selectProfile(name string) {
	for i, it := range m.profilesList.Model.VisibleItems() {
		if item, ok := it.(uilist.Item); ok && item.ID == name {
			m.profilesList.Model.Select(i)
		}
	}
}

// profileGone closes the edit of a profile that another program removed.
func (m *Model) profileGone(name string) tea.Cmd {
	m.formKind = formNone
	m.populateProfiles()
	return m.wbStatus(toast.Error, "profile "+safeText(name)+" was removed by another program; your edit was not saved")
}
