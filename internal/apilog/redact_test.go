package apilog

import (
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
	if got := redactURL(u); strings.Contains(got, "tok") {
		t.Fatalf("redactURL = %q", got)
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
	if got := redactURL(u); strings.Contains(got, "SEC") || !strings.Contains(got, "Page=2") {
		t.Fatalf("redactURL = %q", got)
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
	const raw = "admin:SEC@h:8080/path?next=https://example.com"
	if !UnreadableUserinfo(raw) {
		t.Fatalf("UnreadableUserinfo(%q) = false", raw)
	}
}

// "TOKEN:@h" names a user that is a token, with an empty password.
func TestAnEmptyPasswordDoesNotLeaveTheUser(t *testing.T) {
	if got, want := RedactText(`Get "https://SEC:@h/x": EOF`), `Get "https://xxxxx@h/x": EOF`; got != want {
		t.Errorf("RedactText = %q, want %q", got, want)
	}
	u, err := url.Parse("https://SEC:@h/x")
	if err != nil {
		t.Fatal(err)
	}
	if got := redactURL(u); strings.Contains(got, "SEC") {
		t.Errorf("redactURL = %q", got)
	}
}

func TestRedactURLMasksTheFragment(t *testing.T) {
	u, err := url.Parse("https://h/x?token=SEC1#access_token=SEC2&state=1")
	if err != nil {
		t.Fatal(err)
	}
	if got := redactURL(u); strings.Contains(got, "SEC") || !strings.HasSuffix(got, "#access_token=******&state=1") {
		t.Fatalf("redactURL = %q", got)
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
		if got := redactURL(u); !strings.HasSuffix(got, "=******") {
			t.Errorf("redactURL(%q) = %q", raw, got)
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
