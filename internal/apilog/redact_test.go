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
