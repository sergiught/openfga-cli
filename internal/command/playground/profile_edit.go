package playground

import "github.com/sergiught/openfga-cli/internal/config"

// editedAuth is the sign-in an edit leaves behind. With the method unchanged it
// is the stored one with only the form's fields replaced, so that what the form
// does not show (key_id, a private_key_jwt's scopes) is not lost. A new method
// takes nothing over: no secret follows from one flow to another.
func editedAuth(prev, form config.Auth) config.Auth {
	if form.Method != prev.Method && (form.Method != config.AuthNone || prev.Method != "") {
		return form
	}
	// A blank secret field means "keep the current secret": they are never
	// pre-filled into the form.
	preserveProfileSecrets(&form, prev)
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
