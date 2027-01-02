package playground

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"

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
	// pre-filled into the form. A new token URL is given neither the old secret
	// nor the stored key.
	typed := form.ClientSecret
	preserveProfileSecrets(&form, prev)
	if !sameServer(form.TokenURL, prev.TokenURL) {
		form.ClientSecret, form.PrivateKey = typed, ""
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
	kept, missing := auth.Token, "Token required"
	if method == config.AuthClientCredentials {
		kept, missing = auth.ClientSecret, "Client secret required"
	}
	held := !add && kept != "" && method == auth.Method
	var f *field.Form
	f = buildProfileForm(add, method, w, held, func(typed string) error {
		urlAt := 0
		if add {
			urlAt = 1
		}
		keeps := held && sameServer(f.Values()[urlAt], stored.APIURL)
		why := missing
		if held && !keeps {
			why += ": the API URL changed"
		}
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

// profileShown is a profile as the edit form shows it, by field. Stored secrets
// are blank there.
func profileShown(p config.Profile) map[string]string {
	auth := p.ResolvedAuth()
	vals := profileFormValues(false, p.APIURL, p.StoreID, p.ModelID, auth)
	shown := map[string]string{}
	for i, key := range profileFieldKeys(false, cmp.Or(auth.Method, config.AuthNone)) {
		shown[key] = vals[i]
	}
	return shown
}

// changedElsewhere reports whether the profile being edited no longer shows
// what the form was opened on.
func (m Model) changedElsewhere(current config.Profile) bool {
	return !maps.Equal(profileShown(current), profileShown(m.profileBase))
}

var profileLabels = map[string]string{
	"api_url": "API URL", "store_id": "Store ID", "model_id": "Model ID", "method": "Sign-in",
	"token": "API token", "client_secret": "Client secret", "client_id": "Client ID", "token_url": "Token URL", "audience": "Audience", "scopes": "Scopes",
	"assertion_audience": "Audience (assertion)", "api_audience": "API audience",
	"key_file": "Key file", "signing_method": "Signing method",
}

// rebaseProfileForm lays what was changed here over the profile as another
// program left it, and says what differs. It writes nothing: a second save
// does, with the person having seen the values.
func (m *Model) rebaseProfileForm(current config.Profile) {
	was, now := profileShown(m.profileBase), profileShown(current)
	typed := maps.Clone(m.profileTyped)
	vals := m.form.Values()
	for i, key := range profileFieldKeys(false, m.profileAuthMethod) {
		typed[key] = vals[i]
	}
	typed["method"] = m.profileFormMethod()
	mine := func(key string) bool {
		v, ok := typed[key]
		return ok && v != was[key]
	}
	method := now["method"]
	if mine("method") {
		method = typed["method"]
	}
	keys := profileFieldKeys(false, method)
	// A model id means nothing without its store, so the two go together.
	pair := mine("store_id") || mine("model_id")
	next := map[string]string{}
	for _, key := range keys {
		next[key] = now[key]
		if mine(key) || pair && (key == "store_id" || key == "model_id") {
			next[key] = typed[key]
		}
	}
	// A method changed elsewhere takes its fields off the form, and what was
	// typed in them with it.
	var lost []string
	if method != typed["method"] {
		for _, key := range profileFieldKeys(false, typed["method"]) {
			if _, kept := next[key]; !kept && mine(key) {
				lost = append(lost, profileLabels[key])
				delete(typed, key)
			}
		}
	}
	// A typed secret was meant for the server on screen, not for one that
	// another program named.
	var again string
	drop := func(key, label, why string) {
		if typed[key] == "" {
			return
		}
		next[key], typed[key] = "", ""
		again += " Type the " + label + " again: the " + why + " changed."
	}
	if !sameServer(next["api_url"], typed["api_url"]) {
		drop("token", "API token", "API URL")
		drop("client_secret", "client secret", "API URL")
	} else if _, ok := next["token_url"]; ok && !sameServer(next["token_url"], typed["token_url"]) {
		drop("client_secret", "client secret", "token URL")
	}

	var over, theirs []string
	for _, key := range keys {
		if now[key] == was[key] {
			continue
		}
		label := profileLabels[key]
		if next[key] == now[key] {
			theirs = append(theirs, label)
			continue
		}
		change := " was changed by another program to " + shownValue(key, now[key]) + "."
		if now[key] == "" {
			change = " was cleared by another program."
		}
		over = append(over, label+change)
	}
	said := strings.Join(over, " ")
	if len(theirs) > 0 {
		lead := "Another program changed "
		if said != "" {
			lead = " It also changed "
		}
		said += lead + strings.Join(theirs, ", ") + ". The form shows its values now."
	}
	kept := slices.ContainsFunc(keys, func(key string) bool { return mine(key) && next[key] != now[key] })
	switch {
	case pair && !mine("store_id") && next["store_id"] != now["store_id"]:
		// The store comes back for the model typed under it, not as something
		// the person typed.
		back := "clear their store and keep your model."
		if next["store_id"] != "" {
			back = "put back store " + safeText(next["store_id"]) + " with your model."
		}
		if slices.ContainsFunc(keys, func(key string) bool {
			return key != "store_id" && key != "model_id" && mine(key) && next[key] != now[key]
		}) {
			back = "write yours over it and " + back
		}
		said += " Save again to " + back
	case len(over) > 0:
		said += " Save again to write yours over it."
	case kept || len(lost) == 0:
		said += " Save again to keep your change."
	}
	if len(lost) > 0 {
		said += " What you typed for " + strings.Join(lost, ", ") + " was not kept; " +
			"set the sign-in back and type it again."
	}

	m.profileBase, m.profileAuthMethod, m.profileTyped = current, method, typed
	m.form = m.newProfileForm(false, method, m.formWidth(m.formKind))
	m.fitForm()
	pre := make([]string, len(keys))
	for i, key := range keys {
		pre[i] = next[key]
	}
	m.form.SetValues(pre)
	m.form.MarkDirty()
	m.setFormErr(said + again)
}

// shownValue is the value of a profile's field as a message may show it: without
// the secrets of an address.
func shownValue(key, v string) string {
	if key == "api_url" || key == "token_url" || strings.Contains(v, "://") {
		return safeURL(v)
	}
	return safeText(v)
}

// profileGone closes the edit of a profile that another program removed.
func (m *Model) profileGone(name string) tea.Cmd {
	m.formKind = formNone
	m.populateProfiles()
	return m.wbStatus(toast.Error, "profile "+safeText(name)+" was removed by another program; your edit was not saved")
}

// shellWord is name as it can be typed in a command.
func shellWord(name string) string {
	plain := func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	if strings.IndexFunc(name, func(r rune) bool { return !plain(r) }) < 0 {
		return name
	}
	return "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
}
