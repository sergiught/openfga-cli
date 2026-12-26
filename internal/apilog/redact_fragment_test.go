package apilog

import "testing"

func TestRedactTextHidesSecretsInAFragment(t *testing.T) {
	for in, want := range map[string]string{
		"to https://h/cb#access_token=SEC: redirects are off": "to https://h/cb#access_token=****** redirects are off",
		"https://h/cb#state=1&id_token=SEC":                   "https://h/cb#state=1&id_token=******",
		"https://h/cb?a=1#token=SEC":                          "https://h/cb?a=1#token=******",
		"see document:1#viewer and issue #12":                 "see document:1#viewer and issue #12",
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}
