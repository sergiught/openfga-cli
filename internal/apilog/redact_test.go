package apilog

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestRedactTextHidesTheWholePassword(t *testing.T) {
	for in, want := range map[string]string{
		`Get "https://u:p@ss@h/x": EOF`:      `Get "https://u:xxxxx@h/x": EOF`,
		`parse "https://u:pa'ss@h": bad`:     `parse "https://u:xxxxx@h": bad`,
		`Get "https://tok@h/x": EOF`:         `Get "https://xxxxx@h/x": EOF`,
		`mail me@example.com, see https://h`: `mail me@example.com, see https://h`,
		`{"url":"https://h","by":"me@x"}`:    `{"url":"https://h","by":"me@x"}`,
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactTextSeesDisguisedQueryNames(t *testing.T) {
	for _, in := range []string{
		"https://h?%74oken=SEC",
		"https://h?a=1;token=SEC",
		"https://h?client_secret=ab;SEC",
		"https://h?a=1&client_secret=ab'SEC",
	} {
		if got := RedactText(in); strings.Contains(got, "SEC") || !strings.Contains(got, "******") {
			t.Errorf("RedactText(%q) = %q", in, got)
		}
	}
	const plain = `Get 'https://h?a=1;b=2': refused`
	if got := RedactText(plain); got != plain {
		t.Errorf("changed %q to %q", plain, got)
	}
}

func TestRedactURLHidesAUserThatIsAToken(t *testing.T) {
	u, err := url.Parse("https://tok@h/x")
	if err != nil {
		t.Fatal(err)
	}
	if got := RedactURL(u); strings.Contains(got, "tok") {
		t.Fatalf("RedactURL = %q", got)
	}
}

func TestRedactTextHidesAValueThatHoldsAQuote(t *testing.T) {
	for _, value := range []string{"ab'_SEC", "ab''SEC", "ab'.SEC", "ab'-'SEC", `ab"SEC`, `ab\"SEC`} {
		in := `Post "https://h?client_secret=` + value + `": refused`
		want := `Post "https://h?client_secret=******": refused`
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
	// The quote that closes a quoted address stays.
	for in, want := range map[string]string{
		"see 'https://h?token=SEC'.":       "see 'https://h?token=******'.",
		"(at 'https://h?token=SEC'), then": "(at 'https://h?token=******'), then",
		`{"url":"https://h?token=SEC"}`:    `{"url":"https://h?token=******"}`,
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactURLMatchesQueryNamesInAnyCase(t *testing.T) {
	u, err := url.Parse("https://h/x?apiKey=SEC1&API_KEY=SEC2&Client_Secret=SEC3&Page=2")
	if err != nil {
		t.Fatal(err)
	}
	if got := RedactURL(u); strings.Contains(got, "SEC") || !strings.Contains(got, "Page=2") {
		t.Fatalf("RedactURL = %q", got)
	}
}

func TestRedactHidesAValueThatHoldsASpace(t *testing.T) {
	const raw = "https://h/token?client_secret=PRE SEC&a=1"
	if got, want := MaskURL(raw), "https://h/token?client_secret=******&a=1"; got != want {
		t.Errorf("MaskURL(%q) = %q, want %q", raw, got, want)
	}
	for in, want := range map[string]string{
		`Post "https://h?client_secret=PRE SEC": refused`:   `Post "https://h?client_secret=******": refused`,
		`Post "https://h?token=PRE \"SEC&a=1": refused`:     `Post "https://h?token=******&a=1": refused`,
		`open "https://h?code=SEC" and then "sign in" here`: `open "https://h?code=******" and then "sign in" here`,
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}

// An "@" that is a value in the query, behind a server with no port, is not the
// end of a password.
func TestUnreadableUserinfoAllowsAnAtInAQueryValue(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://issuer/token?login_hint=anne@example.com": false,
		"https://issuer/token#login_hint=anne@example.com": false,
		"https://u:12?a=SEC@h":                             true,
		"https://u:12/x?a=SEC@h":                           true,
		"https://tok/en@h":                                 true,
		"https://tok?en@h":                                 true,
		"https://tok/a=b@h":                                true,
	} {
		if got := UnreadableUserinfo(raw); got != want {
			t.Errorf("UnreadableUserinfo(%q) = %t, want %t", raw, got, want)
		}
	}
}

// Without a scheme in front, a "://" in the query leaves "admin:" to be read as
// one, and the password as an opaque address.
func TestUnreadableUserinfoSeesAnOpaqueAddress(t *testing.T) {
	for _, raw := range []string{
		"admin:SEC@h:8080/path?next=https://example.com",
		"//admin:SEC@h/path?next=https://example.com",
	} {
		if !UnreadableUserinfo(raw) {
			t.Errorf("UnreadableUserinfo(%q) = false", raw)
		}
	}
}

// "TOKEN:@h" names a user that is a token, with an empty password.
func TestAnEmptyPasswordDoesNotLeaveTheUser(t *testing.T) {
	// net/http writes the empty password as "***".
	for _, in := range []string{`Get "https://SEC:@h/x": EOF`, `Get "https://SEC:***@h/x": EOF`} {
		if got, want := RedactText(in), `Get "https://xxxxx@h/x": EOF`; got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
	u, err := url.Parse("https://SEC:@h/x")
	if err != nil {
		t.Fatal(err)
	}
	if got := RedactURL(u); strings.Contains(got, "SEC") {
		t.Errorf("RedactURL = %q", got)
	}
}

func TestRedactURLMasksTheFragment(t *testing.T) {
	u, err := url.Parse("https://h/x?page=2#access_token=SEC&state=1")
	if err != nil {
		t.Fatal(err)
	}
	if got := RedactURL(u); strings.Contains(got, "SEC") || !strings.HasSuffix(got, "?page=2#access_token=******&state=1") {
		t.Fatalf("RedactURL = %q", got)
	}
}

// An error quotes a path, or an address with no scheme, as it does a full URL.
func TestRedactTextHidesASpacedSecretInAQuotedPath(t *testing.T) {
	for in, want := range map[string]string{
		`parse "/bad%zz?client_secret=PRE SEC": invalid URL escape`: `parse "/bad%zz?client_secret=******": invalid URL escape`,
		`Post "/token?client_secret=PRE SEC": unsupported protocol`: `Post "/token?client_secret=******": unsupported protocol`,
		`Post "idp/token?client_secret=PRE SEC": refused`:           `Post "idp/token?client_secret=******": refused`,
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactURLMasksAFragmentOfPunctuation(t *testing.T) {
	for _, raw := range []string{"https://h/#access_token=...", "https://h/#client_secret=AbCd'!?"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := RedactURL(u); !strings.HasSuffix(got, "=******") {
			t.Errorf("RedactURL(%q) = %q", raw, got)
		}
	}
}

// An "@" further along is somebody's name, not the end of a password.
func TestRedactTextStopsAtTheEndOfTheAddress(t *testing.T) {
	for _, s := range []string{
		"user:https://idp.example.com|anne@example.com",
		`{\"url\":\"https://fga.example.com\",\"user\":\"user:anne@example.com\"}`,
		`{"url":"https://fga.example.com","user":"user:anne@example.com"}`,
		"see https://fga.example.com, mail anne@example.com",
		"https://fga.example.com/users/anne@example.com",
		"https://fga.example.com?user=anne@example.com",
		"https://fga.example.com#anne@example.com",
	} {
		if got := RedactText(s); got != s {
			t.Errorf("RedactText(%q) = %q, want it as it was", s, got)
		}
	}
}

// Only "&" ends a value: what follows a second "#" or "?" may still be secret,
// and an address that is a value of its own may hold one.
func TestASecretEndsOnlyAtTheNextParameter(t *testing.T) {
	for in, want := range map[string]string{
		"https://h/cb#access_token=PRE#SEC":                        "https://h/cb#access_token=******",
		"https://h/cb?token=PRE#SEC":                               "https://h/cb?token=******",
		"https://h/cb?token=PRE?SEC&page=2":                        "https://h/cb?token=******&page=2",
		"https://h/in?next=https%3A%2F%2Fa%2F%3Ftoken%3DSEC&p=2":   "https://h/in?next=******&p=2",
		"https://h/in?next=https%3A%2F%2Fa%2F%3Fpage%3D2#section2": "https://h/in?next=https%3A%2F%2Fa%2F%3Fpage%3D2#section2",
	} {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string]string{"MaskURL": MaskURL(in), "RedactText": RedactText(in), "RedactURL": RedactURL(u)} {
			if got != want {
				t.Errorf("%s(%q) = %q, want %q", name, in, got, want)
			}
		}
	}
}

// Whatever the shape, however often it is encoded, a nested secret is hidden.
func TestASecretInANestedAddressIsHidden(t *testing.T) {
	for _, nested := range []string{
		"https://svc:SEC@idp/token", "https://SEC@idp/token", "https://SEC:@idp", "//svc:SEC@idp", "https://svc:a/SEC@idp",
		"/cb?token=SEC", "https://a/?page=2&Client_Secret=SEC", "https://a/#access_token=SEC", "a=1;code=SEC", "token=SEC&a=1",
		"100%?token=SEC",
	} {
		for _, start := range []string{
			"https://h/in?next=", "https://h/in?page=2&next=", "https://h/in?", "https://h/cb#", "https://h/cb#next=",
		} {
			// A secret parameter may follow that isn't encoded, or not as often.
			for _, end := range []string{"", "?token=x", ";code=x", "#access_token=x", "%3Ftoken%3Dx"} {
				value := nested
				for times := range 8 {
					in := start + value + end
					got := map[string]string{"MaskURL": MaskURL(in), "RedactText": RedactText("Get " + in + " or \"" + in + "\": EOF")}
					if u, err := url.Parse(in); err == nil {
						got["RedactURL"] = RedactURL(u)
					}
					for name, text := range got {
						if strings.Contains(text, "SEC") {
							t.Errorf("%s(%q), encoded %d times = %q", name, in, times, text)
						}
					}
					value = url.QueryEscape(value)
				}
			}
		}
	}
}

// net/http's errors show the user decoded, so that it may hold any character.
func TestATokenAsTheUserIsHiddenInAClientError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, user := range []string{"SEC", "SEC/tail", "SEC:tail", "SEC?a=1", "SEC#tail", "SEC@tail", "SEC tail", `SEC"tail`, `SEC\tail`, "SEC|tail", "a&b/SEC", ":***@SEC"} {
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
		if got, want := RedactText(err.Error()), `Get "https://xxxxx@issuer/token": context canceled`; got != want {
			t.Errorf("RedactText(%q) = %q, want %q", err, got, want)
		}
	}
}

func TestANestedAddressWithoutASecretIsKept(t *testing.T) {
	for _, in := range []string{
		"https://h/in?next=https%3A%2F%2Fa%2F%3Fpage%3D2",
		"https://h/in?mail=me%40example.com&page=2",
		"https://h/in?continuation_token=eyJwayI6Ik%3D%3D",
		"https://h/in?name=100%25",
	} {
		if got := MaskURL(in); got != in {
			t.Errorf("MaskURL(%q) = %q", in, got)
		}
	}
}
