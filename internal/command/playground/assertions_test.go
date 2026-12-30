package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestAssertionEditWhileWriteInFlightDoesNothing(t *testing.T) {
	configtest.Isolate(t)
	tm := newTestModel()
	for _, k := range []string{"7", "d", "y"} { // delete; the reply has not landed
		tm, _ = tm.Update(key(k))
	}
	if !tm.(Model).assertionsWriting {
		t.Fatal("setup: no write in flight")
	}
	tm, _ = tm.Update(key("e"))
	m := tm.(Model)
	if m.form != nil {
		t.Fatal("e opened a form while a write was in flight")
	}
	if !strings.Contains(m.status, "Wait for it to finish.") {
		t.Fatalf("status = %q, want it to say to wait", m.status)
	}
}
