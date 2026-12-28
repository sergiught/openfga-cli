package apilog

import "testing"

// A parameter named in a sentence has no value to hide; one with a value, or in
// a URL, still does.
func TestAParameterNamedInASentenceIsLeftAlone(t *testing.T) {
	for _, s := range []string{
		"the callback needs ?code= and &key= to be set",
		"add `?code=` or `&key=` to the address",
		`it ends in "?token=", then (&secret=).`,
		"?code=",
		"what?code=...",
	} {
		if got := RedactText(s); got != s {
			t.Errorf("RedactText(%q) = %q", s, got)
		}
	}
	for in, want := range map[string]string{
		"open https://a.example/cb?code=s3cret and sign in": "open https://a.example/cb?code=****** and sign in",
		`Get "https://a.example/s?page=2&key=s3cret": EOF`:  `Get "https://a.example/s?page=2&key=******": EOF`,
		"the server (https://a.example/?token=s3cret) said": "the server (https://a.example/?token=****** said",
		"the address [a.example/s?sig=s3cret] is wrong":     "the address [a.example/s?sig=****** is wrong",
		"asked for ?code=s3cret":                            "asked for ?code=******",
		"nothing after https://a.example/cb?code=":          "nothing after https://a.example/cb?code=******",
		"nothing after /cb?key=`":                           "nothing after /cb?key=******",
		"nothing after localhost:8080?key=":                 "nothing after localhost:8080?key=******",
		"set &password=!!!!":                                "set &password=******",
		"set &password=..........":                          "set &password=******",
		"two: a=1&password=!@#$":                            "two: a=1&password=******#$",
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}
