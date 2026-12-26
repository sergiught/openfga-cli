package apilog

import (
	"errors"
	"net/url"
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
	var parts []string
	address, userinfo := e.URL, ""
	if u, err := url.Parse(e.URL); err == nil && u.User != nil {
		// curl asks for no password where the colon ends the value.
		userinfo = `"$USERNAME:"`
		if _, ok := u.User.Password(); ok {
			userinfo = shellQuote(u.User.Username()) + `:"$PASSWORD"`
		}
		u.User = nil
		address = u.String()
	}
	// The query's mask is written as it reads everywhere else.
	address = strings.ReplaceAll(address, url.QueryEscape("******"), "******")
	parts = append(parts, "curl -X "+e.Method+" "+shellQuote(address))
	if userinfo != "" {
		parts = append(parts, "-u "+userinfo)
	}
	names := make([]string, 0, len(e.ReqHeaders))
	for name := range e.ReqHeaders {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		for _, v := range e.ReqHeaders[name] {
			switch {
			case name == "Authorization" && userinfo != "":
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

// Masked names what was masked in e's query and body. Curl has nowhere to take
// those values from, so the user has to fill them in.
func Masked(e Entry) []string {
	var names []string
	if u, err := url.Parse(e.URL); err == nil {
		for name, values := range u.Query() {
			if slices.Contains(values, "******") {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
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
