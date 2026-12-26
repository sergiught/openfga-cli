package apilog

import (
	"regexp"
	"strings"
)

var (
	secretParam = regexp.MustCompile(`(?i)([?&](?:client_secret|access_token|refresh_token|id_token|client_assertion|assertion|private_key|token|api_key|apikey|key|secret|password|signature|sig|code)=)[^&#\s"']*`)
	// urlUserinfo takes all up to the last "@" of the authority, since a
	// password may hold one. A quote belongs to it only where the error
	// message escaped it.
	urlUserinfo = regexp.MustCompile(`://(?:\\"|[^/?#\s"])*@`)
)

// MaskQuery hides the secrets among a URL's query values and leaves the rest of
// the text as it was, unlike redactURL, which encodes the query again.
func MaskQuery(s string) string { return secretParam.ReplaceAllString(s, "${1}******") }

// RedactText hides the passwords and secret query values of the URLs in s, such
// as an error message that quotes the request.
func RedactText(s string) string {
	s = urlUserinfo.ReplaceAllStringFunc(s, func(m string) string {
		info := m[len("://") : len(m)-1]
		if info == "" {
			return m
		}
		if user, _, ok := strings.Cut(info, ":"); ok {
			return "://" + user + ":xxxxx@"
		}
		return m
	})
	return MaskQuery(s)
}
