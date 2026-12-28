package apilog

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// HiddenURL stands for an address that may hold a password nobody can locate.
const HiddenURL = "<malformed URL hidden>"

var (
	// harmless is a query parameter to show with its value: one of the OpenFGA
	// API's own, in the form the API gives it. None of them can hold an address
	// or another parameter, encoded or not.
	harmless = regexp.MustCompile(`^(?:page_size=\d*|continuation_token=[\w-]*(?:=|%3D)*|(?:name|type)=[\w.~+-]*|start_time=(?:[\dTZ.:+-]|%3A|%2B)*)$`)
	// anchor is a fragment to show: the name of a section, or a relation as in
	// "group:https://idp/eng#member", with what may follow it in a sentence.
	anchor = regexp.MustCompile(`^#[\w.,;:!)'-]*$`)
	// nested is a server and path with a user or a query inside, encoded or not,
	// or with the rest of a password that has a "/" in it: "u:12/SEC@h". The "@"
	// of an address in the path may be behind a "?" or "#" of its password.
	nested = regexp.MustCompile(`(?is)^[^?#]*(?:(?::|%3a)[^?#]*(?:@|%40)|(?:/|%2f){2}.*(?:@|%40)|=|%(?:3f|23|3d|25))`)
	// address is an address in a text: up to the closing quote where one is
	// quoted as %q does, which is how errors quote it, else up to a space. A
	// query, unlike what is in front of it, may hold a quote of its own. A quoted
	// one may come behind a type: "user:https://idp/anne".
	address = regexp.MustCompile(`"[^\s"\\]*://(?:\\.|[^"\\])*"|://[^\s"?]*(?:\?\S*)?`)
)

// MaskURL is an address with only its harmless parts: the scheme, the server, the
// path and the OpenFGA API's own parameters. A user may be a token, and so may
// the name of a parameter, as in "?dG9rZW4=". An address that can be read in two
// ways, or has a user or a query in its path, is hidden whole.
func MaskURL(raw string) string {
	head, rest := "", raw
	if i := strings.Index(raw, "//"); i >= 0 && !strings.ContainsAny(raw[:i], "/?#") {
		head, rest = raw[:i+2], raw[i+2:]
		// net/http's errors show a password as "***", even an empty one, and the
		// user decoded. Where that holds a "/", "?" or "#", nothing says which
		// part is the server.
		decoded := strings.LastIndex(rest, ":***@")
		if decoded >= 0 && strings.ContainsAny(rest[:decoded], "/?#") {
			return HiddenURL
		}
		// Else no address has a "|" up to its path, but a user ID may:
		// "https://idp|anne@example.com".
		end := strings.IndexAny(rest[decoded+1:], "/?#|")
		server := rest
		if end >= 0 {
			server = rest[:decoded+1+end]
		}
		if at := strings.LastIndex(server, "@"); at >= 0 {
			head, rest = head+"xxxxx@", rest[at+1:]
		}
	}
	i := strings.IndexAny(rest, "?#")
	if i < 0 {
		i = len(rest)
	}
	switch {
	case nested.MatchString(rest):
		return HiddenURL
	case i == len(rest) || anchor.MatchString(rest[i:]):
		return head + rest
	case rest[i] == '#':
		return head + rest[:i+1] + "******"
	}
	query, _, cut := strings.Cut(rest[i+1:], "#")
	params := strings.Split(query, "&")
	for j, param := range params {
		// A "#" may be a part of the value in front of it.
		if param != "" && !harmless.MatchString(param) || cut && j == len(params)-1 {
			params[j] = "******"
		}
	}
	return head + rest[:i+1] + strings.Join(params, "&")
}

// RedactText is s with every address in it masked, such as an error that quotes
// the request. An address is known by its "://": one without it must not be
// quoted in the first place.
func RedactText(s string) string {
	return address.ReplaceAllStringFunc(s, func(m string) string {
		if m[0] != '"' {
			return MaskURL(m)
		}
		masked := MaskURL(m[1 : len(m)-1])
		// What is left of a password that ended the server's name too early.
		if _, err := url.Parse(masked); err != nil && strings.Contains(masked, "@") {
			masked = HiddenURL
		}
		return `"` + masked + `"`
	})
}

// UnreadableUserinfo reports an address that may hold a password where none can
// be told apart: it has an "@" and no "://", doesn't parse, or has the "@" after
// the server, as "https://u:12/x@host" does, which reads with u:12 as the
// server. An "@" in a query value behind a server with no port is data. Such an
// address is not to be quoted, and neither is its parse error, which quotes it.
func UnreadableUserinfo(raw string) bool {
	if !strings.Contains(raw, "@") {
		return false
	}
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return true
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		if before, _, found := strings.Cut(rest[i:], "@"); found {
			q := strings.IndexAny(before, "?#")
			// A ":" before the "/" may be the one between a user and a password.
			if strings.Contains(rest[:i], ":") || q < 0 || !strings.Contains(before[q:], "=") {
				return true
			}
		}
	}
	// Without a scheme and a host, the "://" was one further on.
	u, err := url.Parse(raw)
	return err != nil || u.Scheme == "" || u.Host == ""
}

// ParseReason is the reason in the URL parser's error, alone and up to what it
// quotes: the whole error quotes the address, and the reason a piece of it.
func ParseReason(err error) string {
	reason := err.Error()
	var bad *url.Error
	if errors.As(err, &bad) {
		reason = bad.Err.Error()
	}
	reason, _, _ = strings.Cut(reason, ` "`)
	return reason
}
