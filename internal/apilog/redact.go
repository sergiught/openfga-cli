package apilog

import "regexp"

var (
	secretParam = regexp.MustCompile(`(?i)([?&](?:client_secret|access_token|refresh_token|id_token|client_assertion|assertion|private_key|token|api_key|apikey|key|secret|password|signature|sig|code)=)[^&#\s"']*`)
	urlUserinfo = regexp.MustCompile(`(://[^/@\s"':]*:)[^/@\s"']+@`)
)

// MaskQuery hides the secrets among a URL's query values and leaves the rest of
// the text as it was, unlike redactURL, which encodes the query again.
func MaskQuery(s string) string { return secretParam.ReplaceAllString(s, "${1}******") }

// RedactText hides the passwords and secret query values of the URLs in s, such
// as an error message that quotes the request.
func RedactText(s string) string { return MaskQuery(urlUserinfo.ReplaceAllString(s, "${1}xxxxx@")) }
