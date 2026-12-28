package apilog

import (
	"cmp"
	"encoding/hex"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	// querySegment is one "&"-separated piece of a query or a fragment. Nothing else
	// ends it: a second "#" or "?" may be part of a secret. A quote belongs to it
	// unless nothing but punctuation follows up to a space, "&" or the end, which is
	// how the quote closing a quoted URL looks.
	querySegment = regexp.MustCompile(`[?&#](?:[^&\s"']|["'][.,:;!?)\]}'"]*[^&\s"'.,:;!?)\]}])*`)
	// rawSegment is querySegment for a text that is a URL and nothing else, where
	// spaces and quotes are part of a value.
	rawSegment = regexp.MustCompile(`[?&#][^&]*`)
	// quotedURL is an address in double quotes, as an error quotes one: a URL, or
	// a text such as a path that has no space up to its "?" or "#".
	quotedURL = regexp.MustCompile(`"(?:[A-Za-z][A-Za-z0-9+.-]*://|[^\s"\\]*[?#])(?:\\.|[^"\\])*"`)
	// urlUserinfo takes all up to the last "@" of the authority, since a
	// password may hold one. It ends at "|", a quote or a backslash: no address
	// that parses has them there, and what follows is often somebody's name.
	urlUserinfo = regexp.MustCompile(`://[^/?#\s"|\\]*@`)

	// clientUserinfo is how net/http's errors show a user with a password, even an
	// empty one: the user is decoded, so it may hold any character.
	clientUserinfo = regexp.MustCompile(`"[A-Za-z][A-Za-z0-9+.-]*://(?:\\.|[^"\\])*:\*\*\*@|://[^\s"\\]*:\*\*\*@`)

	secretNames = []string{
		"client_secret", "access_token", "refresh_token", "id_token", "client_assertion", "assertion",
		"private_key", "token", "api_key", "apikey", "key", "secret", "password", "signature", "sig", "code",
	}

	// nestedUser and nestedName find a secret in a value that is an address or a
	// query of its own.
	nestedUser  = regexp.MustCompile(`//[^\s"]*@`)
	nestedName  = regexp.MustCompile(`(?i)[?&;#=](?:` + strings.Join(secretNames, "|") + `)=`)
	plainName   = regexp.MustCompile(`^[?&#][\w.~-]+=`)
	encodedByte = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
)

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

// MaskQuery hides the secrets among a URL's query values and leaves the rest of
// the text as it was.
func MaskQuery(s string) string { return maskSegments(querySegment, s) }

// MaskURL is MaskQuery for a text that is a URL and nothing else.
func MaskURL(s string) string { return maskSegments(rawSegment, s) }

func maskSegments(segment *regexp.Regexp, s string) string {
	var out strings.Builder
	done := 0
	for _, at := range segment.FindAllStringIndex(s, -1) {
		out.WriteString(s[done:at[0]])
		out.WriteString(maskSegment(s[:at[0]], s[at[0]:at[1]]))
		done = at[1]
	}
	out.WriteString(s[done:])
	return out.String()
}

// maskSegment masks the value of a secret parameter in seg, a piece of the text
// that follows before.
func maskSegment(before, seg string) string {
	if nestedSecret(seg) {
		// Without a name of its own, what is before a "=" may be the secret.
		return cmp.Or(plainName.FindString(seg), seg[:1]) + "******"
	}
	for i := 0; i < len(seg); i++ {
		// ";" and a second "?" separate parameters for some servers, "#" opens a
		// fragment, where a redirect puts its token, and a value may be a query.
		if !strings.ContainsRune("?&;#=", rune(seg[i])) {
			continue
		}
		name, value, ok := strings.Cut(seg[i+1:], "=")
		if !ok {
			break
		}
		if decoded, err := url.QueryUnescape(name[strings.LastIndexAny(name, ";?")+1:]); err == nil &&
			slices.Contains(secretNames, strings.ToLower(decoded)) {
			// A sentence that only names the parameter has nothing to hide. A
			// longer run of punctuation may be a secret.
			if utf8.RuneCountInString(value) <= 3 && strings.Trim(value, "`.,:;!?)]}…") == "" && !inURL(before+seg[:i]) {
				return seg
			}
			// The rest of the piece goes too: it may be part of the value.
			return seg[:i+1+len(name)+1] + "******"
		}
	}
	return seg
}

// nestedSecret reports whether seg holds an address with a user, or, once it is
// decoded, a secret parameter. An address that is a value, such as a "next"
// page, is encoded, and once more for each address around it.
func nestedSecret(seg string) bool {
	if nestedUser.MatchString(seg) {
		return true
	}
	for range 5 {
		decoded := encodedByte.ReplaceAllStringFunc(seg, func(m string) string {
			b, _ := hex.DecodeString(m[1:])
			return string(b)
		})
		if decoded == seg {
			return false
		}
		seg = decoded
		_, address, _ := strings.Cut(seg, "//")
		if strings.Contains(address, "@") || nestedName.MatchString(seg) {
			return true
		}
	}
	// Nothing sensible is encoded this often.
	return true
}

// inURL reports whether the word that ends text looks like part of an address.
func inURL(text string) bool {
	word := text[strings.LastIndexAny(text, " \t\r\n\"'`([{<")+1:]
	return strings.ContainsAny(word, "/.:=")
}

// MaskUserinfo is u with its secret replaced by mask: the password, or, when
// there is none or an empty one, the user, which is then a token.
func MaskUserinfo(u *url.Userinfo, mask string) *url.Userinfo {
	if password, _ := u.Password(); password != "" {
		return url.UserPassword(u.Username(), mask)
	}
	if u.Username() == "" {
		return u
	}
	return url.User(mask)
}

// RedactText hides the passwords and secret query values of the URLs in s, such
// as an error message that quotes the request.
func RedactText(s string) string {
	s = clientUserinfo.ReplaceAllStringFunc(s, func(m string) string {
		// Whether the password was empty, so that the user is a token, isn't shown.
		scheme, _, _ := strings.Cut(m, "://")
		return scheme + "://xxxxx@"
	})
	s = urlUserinfo.ReplaceAllStringFunc(s, func(m string) string {
		info := m[len("://") : len(m)-1]
		if info == "" {
			return m
		}
		if user, password, _ := strings.Cut(info, ":"); password != "" {
			return "://" + user + ":xxxxx@"
		}
		return "://xxxxx@"
	})
	// First the quoted URLs, whose end is known.
	s = quotedURL.ReplaceAllStringFunc(s, func(m string) string {
		return `"` + MaskURL(m[1:len(m)-1]) + `"`
	})
	return MaskQuery(s)
}
