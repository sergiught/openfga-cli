package apilog

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Curl writes e's request as a curl command for a POSIX shell. What was masked
// in the capture is written as a shell variable for the user to set, so the
// command never holds a credential.
func Curl(e Entry) (string, error) {
	if e.ReqCut {
		return "", errors.New("the request body is too long to keep whole")
	}
	if e.URL == HiddenURL {
		return "", errors.New("the address is hidden, as it may hold a password")
	}
	address := strings.Replace(e.URL, "//xxxxx@", "//", 1)
	parts := []string{"curl -X " + e.Method + " " + shellQuote(address)}
	inAddress := address != e.URL
	if inAddress {
		parts = append(parts, `-u "$USERNAME:$PASSWORD"`)
	}
	names := make([]string, 0, len(e.ReqHeaders))
	for name := range e.ReqHeaders {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		for _, v := range e.ReqHeaders[name] {
			switch {
			case name == "Authorization" && inAddress:
				// -u makes it.
			case name == "Authorization":
				parts = append(parts, `-H "Authorization: Bearer $TOKEN"`)
			case v == "******":
				parts = append(parts, `-H "`+inQuotes.Replace(name)+": $"+variable(name)+`"`)
			case name == "User-Agent" || name == "Content-Length" || name == "Accept-Encoding":
				// curl sends its own.
			default:
				parts = append(parts, "-H "+shellQuote(name+": "+v))
			}
		}
	}
	if len(e.ReqBody) > 0 {
		// --data-raw reads no file where the body starts with "@".
		parts = append(parts, "--data-raw "+shellQuote(string(e.ReqBody)))
	}
	return strings.Join(parts, " \\\n  "), nil
}

// maskedInBody finds a body field that Transport masked, as JSON or as a form.
var maskedInBody = func() *regexp.Regexp {
	field := "(" + strings.Join(sensitiveBodyFields, "|") + ")"
	return regexp.MustCompile(`(?i)(?:"` + field + `":"|(?:^|&)` + field + `=)\*{6}`)
}()

// Masked names what was masked in e's address and body. Curl has nowhere to take
// those values from, so the user has to fill them in.
func Masked(e Entry) []string {
	var names []string
	if strings.Contains(e.URL, "******") {
		names = append(names, "the address")
	}
	for _, m := range maskedInBody.FindAllSubmatch(e.ReqBody, -1) {
		if name := string(m[1]) + string(m[2]); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// shellQuote makes s one word that a shell takes as it is.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// inQuotes escapes what a shell acts on between double quotes; a header name
// may hold "$" and "`".
var inQuotes = strings.NewReplacer(`\`, `\\`, "$", `\$`, "`", "\\`", `"`, `\"`)

// variable is the shell variable for a header's value. The prefix keeps a
// header such as "Home" from sending a variable the shell already has.
func variable(header string) string {
	return "HEADER_" + strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, strings.ToUpper(header))
}
