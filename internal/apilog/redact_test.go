package apilog

import (
	"strings"
	"testing"
)

func TestRedactTextHidesTheWholePassword(t *testing.T) {
	for in, want := range map[string]string{
		`Get "https://u:p@ss@h/x": EOF`:      `Get "https://u:xxxxx@h/x": EOF`,
		`parse "https://u:pa'ss@h": bad`:     `parse "https://u:xxxxx@h": bad`,
		`parse "https://u:pa\"ss@h": bad`:    `parse "https://u:xxxxx@h": bad`,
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
