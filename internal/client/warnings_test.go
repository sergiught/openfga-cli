package client

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/config"
)

func TestHeldWarningsWaitForTheProgramAndPrintOtherwise(t *testing.T) {
	var out bytes.Buffer
	prev := warnOut
	warnOut = &out
	t.Cleanup(func() { warnOut = prev })
	r := config.Resolved{APIURL: "http://fga.invalid", Auth: config.Auth{Method: config.AuthAPIToken, Token: "t"}}

	release := HoldWarnings()
	for range 2 { // switching back to the profile says it again
		if _, err := New(r); err != nil {
			t.Fatal(err)
		}
		got := TakeWarnings()
		if len(got) != 1 || !strings.HasPrefix(got[0], "sending credentials over plaintext http to fga.invalid") {
			t.Fatalf("held = %q", got)
		}
	}
	if out.Len() != 0 {
		t.Fatalf("printed while held: %q", out.String())
	}
	Warn("warning: never taken")
	release()
	if out.String() != "warning: never taken\n" {
		t.Fatalf("after release printed %q", out.String())
	}
	out.Reset()
	Warn("warning: plain command")
	if out.String() != "warning: plain command\n" {
		t.Fatalf("plain command printed %q", out.String())
	}
}
