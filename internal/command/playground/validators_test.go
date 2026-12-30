package playground

import "testing"

func TestVType(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"  ", ""},
		{"repo", ""},
		{" repo ", ""},
		{"team#member", ""},
		{"repo:", "type only, e.g. team"},
		{"repo:api", "type only, e.g. team"},
	}
	for _, tc := range tests {
		got := ""
		if err := vType("team")(tc.in); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("vType(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
