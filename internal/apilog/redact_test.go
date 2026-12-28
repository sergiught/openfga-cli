package apilog

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestMaskURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://h:8080/stores/1": "https://h:8080/stores/1",
		"https://u:SEC@h/x":       "https://xxxxx@h/x",
		"https://u:S@EC@h/x":      "https://xxxxx@h/x",
		// The user may be a token, with any password or none.
		"https://SEC:x-oauth-basic@h/x": "https://xxxxx@h/x",
		"https://SEC@h/x":               "https://xxxxx@h/x",
		"https://SEC:@h/x":              "https://xxxxx@h/x",
		"//u:SEC@h/x":                   "//xxxxx@h/x",
		// Only the OpenFGA API's own parameters are known to be harmless.
		"https://h/stores?page_size=5&continuation_token=eyJ%3D&name=a+b":  "https://h/stores?page_size=5&continuation_token=eyJ%3D&name=a+b",
		"https://h/1/changes?type=doc&start_time=2026-01-01T00%3A00%3A00Z": "https://h/1/changes?type=doc&start_time=2026-01-01T00%3A00%3A00Z",
		"https://h/x?page_size=5&token=SEC&other=1&type=doc":               "https://h/x?page_size=5&******&******&type=doc",
		"https://h/x?X-Amz-Signature=SEC":                                  "https://h/x?******",
		"h:8080/x?token=PRE SEC":                                           "h:8080/x?******",
		"https://h/x?U0VD=":                                                "https://h/x?******",
		"https://h/cb#id_token=PRE%26type=SEC":                             "https://h/cb#******",
		"https://h/x?page_size=5&k=1#a%26name=SEC ":                        "https://h/x?page_size=5&******",
		"https://h/x?SEC":                                                  "https://h/x?******",
		"https://h/x?%74oken=SEC":                                          "https://h/x?******",
		"https://h/x?page_size=5;token=SEC":                                "https://h/x?******",
		"https://h/x?name=https://u:SEC@idp":                               "https://h/x?******",
		"https://h/cb#access_token=SEC&state=1":                            "https://h/cb#******",
		"https://h/x?page_size=5#access_token=SEC":                         "https://h/x?******",
		// An address in the path or behind the "#", and a password with a "/".
		"https://h/https://u:SEC@idp":           HiddenURL,
		"https://h/https%3A%2F%2Fu%3ASEC%40idp": HiddenURL,
		"https://h//SEC@idp":                    HiddenURL,
		"https://h/%2F%2fSEC%40idp":             HiddenURL,
		"https://h/cb%3Ftoken%3DSEC":            HiddenURL,
		"https://h/https%3A%2F%2Fi%23t%3DSEC":   HiddenURL,
		"https://h/cb%23SEC":                    HiddenURL,
		"https://h/cb;token=SEC":                HiddenURL,
		"https://h/https://u:SEC?x=1@idp":       HiddenURL,
		"https://h/https://SEC#x@idp":           HiddenURL,
		"https://h//stores":                     "https://h//stores",
		"https://h:80/x?name=a@b":               "https://h:80/x?******",
		"https://u:12/SEC@h":                    HiddenURL,
		"https://h/cb#https://u:SEC@idp":        "https://h/cb#******",
		"https://h/cb#u%3ASEC%40idp":            "https://h/cb#******",
		"https://h/x%20y/document%3A1":          "https://h/x%20y/document%3A1",
		// An anchor, a relation and somebody's name.
		"https://h/docs#section":             "https://h/docs#section",
		"https://idp/groups/eng#member":      "https://idp/groups/eng#member",
		"https://idp|anne@example.com":       "https://idp|anne@example.com",
		"https://idp/users/anne@example.com": "https://idp/users/anne@example.com",
	} {
		if got := MaskURL(in); got != want {
			t.Errorf("MaskURL(%q) = %q, want %q", in, got, want)
		}
		if u, err := url.Parse(in); err == nil && u.Host != "" && u.User == nil {
			if got := RedactURL(u); got != want {
				t.Errorf("RedactURL(%q) = %q, want %q", in, got, want)
			}
		}
	}
}

func TestRedactText(t *testing.T) {
	for in, want := range map[string]string{
		`Get "https://u:SEC@h/x?page_size=5&key=SEC": EOF`:  `Get "https://xxxxx@h/x?page_size=5&******": EOF`,
		"open https://h/cb?code=SEC and sign in":            "open https://h/cb?****** and sign in",
		`open "https://h?code=SEC" and then "sign in" here`: `open "https://h?******" and then "sign in" here`,
		`{"url":"https://h?token=SEC","by":"me@x"}`:         `{"url":"https://h?******","by":"me@x"}`,
		// A "/" in the password of a proxy: "u:pa" is read as the server.
		`proxy "http://u:pa/SEC@h:1": parse "http://u:pa/SEC@h:1": invalid port`: `proxy "<malformed URL hidden>": parse "<malformed URL hidden>": invalid port`,
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{
		"the callback needs ?code= and &key= to be set",
		"what?code=...",
		"see document:1#viewer and issue #12",
		"mail me@example.com, see https://h",
		"see https://fga.example.com, mail anne@example.com",
		"user:https://idp.example.com|anne@example.com",
		`tuple "user:https://idp.example.com|anne@example.com" exists`,
		"group:https://idp.example.com/eng#member",
		`{"url":"https://h","user":"user:anne@example.com"}`,
		`{\"url\":\"https://h\",\"user\":\"user:anne@example.com\"}`,
	} {
		if got := RedactText(s); got != s {
			t.Errorf("RedactText(%q) = %q, want it as it was", s, got)
		}
	}
}

// Nothing decides by the look of a value whether it is a secret, or where it
// ends, so its look makes no difference.
func TestNoSecretIsShownWhateverItHolds(t *testing.T) {
	for _, value := range []string{
		"SEC", "PRE SEC", "PRE'SEC", `PRE"SEC`, `PRE\"SEC`, `PRE\SEC`, `PRE".SEC`, "PRE#SEC", "PRE?SEC", "PRE;SEC", "PRE=SEC", "PRE|SEC", "PRE@SEC", ":***@SEC", "PRE\nSEC", "...SEC",
		"https://svc:SEC@idp/token", "https://svc:PRE SEC@idp", `https://svc:PRE"SEC@idp`, "//SEC@idp", "/cb?token=SEC", "a=1;code=SEC",
		"https%3A%2F%2Fsvc%3ASEC%40idp", "https%253A%252F%252Fsvc%253ASEC%2540idp",
	} {
		for _, start := range []string{
			"https://h/in?next=", "https://h/in?page_size=5&token=", "https://h/bad path%zz?key=", "https://h/in?", "https://h/cb#id_token=", "https://h/cb#a=1&", "https://u:p@h/?k=", "https://h/in?SEC=",
		} {
			for _, end := range []string{"", "&page_size=5", "#access_token=SEC", "?token=SEC"} {
				in := start + value + end
				got := map[string]string{
					"MaskURL":    MaskURL(in),
					"RedactText": RedactText("failed: " + (&url.Error{Op: "Get", URL: in, Err: errors.New("EOF")}).Error()),
				}
				if u, err := url.Parse(in); err == nil {
					got["RedactURL"] = RedactURL(u)
				}
				for name, text := range got {
					if strings.Contains(text, "SEC") || !strings.Contains(text, "******") && !strings.Contains(text, HiddenURL) {
						t.Errorf("%s(%q) = %q", name, in, text)
					}
				}
			}
		}
	}
}

// Nor can a parameter that is shown hold an address or another parameter.
func TestAShownParameterCannotHoldAnAddress(t *testing.T) {
	for _, name := range []string{"page_size", "continuation_token", "name", "type", "start_time"} {
		for _, value := range []string{"https://svc:SEC@idp/token", "svc:SEC@idp", "//SEC@idp", "/cb?token=SEC", "token=SEC", "a&token=SEC", "a#token=SEC"} {
			for range 4 {
				in := "https://h/x?" + name + "=" + value
				if got := MaskURL(in); strings.Contains(got, "SEC") {
					t.Errorf("MaskURL(%q) = %q", in, got)
				}
				value = url.QueryEscape(value)
			}
		}
	}
}

// net/http's errors show the user decoded, so that it may hold any character.
func TestATokenAsTheUserIsHiddenInAClientError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, user := range []string{"SEC", "SEC/tail", "SEC:tail", "SEC?a=1", "SEC#tail", "SEC@tail", "SEC tail", `SEC"tail`, `SEC\tail`, "SEC|tail", "a&b/SEC", ":***@SEC", "SEC:***@a|b"} {
		u := url.URL{Scheme: "https", User: url.UserPassword(user, ""), Host: "issuer", Path: "/token"}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), ":***@issuer") {
			t.Fatalf("the error of net/http has changed: %v", err)
		}
		want := `Get "https://xxxxx@issuer/token": context canceled`
		if strings.ContainsAny(user, "/?#") {
			want = `Get "<malformed URL hidden>": context canceled`
		}
		if got := RedactText(err.Error()); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", err, got, want)
		}
	}
}

// An "@" that is a value in the query, behind a server with no port, is not the
// end of a password. Without a scheme in front, a "://" in the query leaves
// "admin:" to be read as one, and the password as an opaque address.
func TestUnreadableUserinfo(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://issuer/token?login_hint=anne@example.com": false,
		"https://issuer/token#login_hint=anne@example.com": false,
		"https://u:12?a=SEC@h":                             true,
		"https://u:12/x?a=SEC@h":                           true,
		"https://tok/en@h":                                 true,
		"https://tok?en@h":                                 true,
		"https://tok/a=b@h":                                true,
		"admin:SEC@h:8080/path?next=https://example.com":   true,
		"//admin:SEC@h/path?next=https://example.com":      true,
	} {
		if got := UnreadableUserinfo(raw); got != want {
			t.Errorf("UnreadableUserinfo(%q) = %t, want %t", raw, got, want)
		}
	}
}

// The SDK's errors have the address unquoted, and a query may hold a quote.
func TestRedactTextMasksAnUnquotedQueryPastAQuote(t *testing.T) {
	const in, want = `GET https://h/t?client_secret=PRE"SEC: 400 validation_error no`, `GET https://h/t?****** 400 validation_error no`
	if got := RedactText(in); got != want {
		t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
	}
}

// A user or an object is quoted with its type in front.
func TestRedactTextMasksAQuotedAddressBehindAType(t *testing.T) {
	for in, want := range map[string]string{
		`user "user:https://h/?token=PRE SEC" must be in the form type:id`: `user "user:https://h/?******" must be in the form type:id`,
		`got user="user:https://u:SEC@h/a b" relation="" object="doc:1"`:   `got user="user:https://xxxxx@h/a b" relation="" object="doc:1"`,
		`object "group:https://idp/eng#member" is not there`:               `object "group:https://idp/eng#member" is not there`,
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}
