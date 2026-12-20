package cli

import "testing"

func TestColorDisabledByEnv(t *testing.T) {
	for _, tc := range []struct {
		name              string
		noColor, term, fc string
		want              bool
	}{
		{"nothing set", "", "xterm", "", false},
		{"NO_COLOR", "1", "xterm", "", true},
		{"TERM=dumb", "", "dumb", "", true},
		{"FORCE_COLOR=1 overrides NO_COLOR", "1", "xterm", "1", false},
		{"FORCE_COLOR=1 overrides dumb", "", "dumb", "1", false},
		{"FORCE_COLOR=0 turns colour off", "", "xterm", "0", true},
		{"FORCE_COLOR=off turns colour off", "", "xterm", "off", true},
		{"FORCE_COLOR=0 does not force colour over NO_COLOR", "1", "xterm", "0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tc.noColor)
			t.Setenv("TERM", tc.term)
			t.Setenv("FORCE_COLOR", tc.fc)
			if got := ColorDisabledByEnv(); got != tc.want {
				t.Errorf("ColorDisabledByEnv() = %v, want %v", got, tc.want)
			}
		})
	}
}
