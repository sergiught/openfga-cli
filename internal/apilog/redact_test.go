package apilog

import (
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
