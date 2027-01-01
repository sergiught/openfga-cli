package configcmd

import (
	"strings"
	"testing"
)

func TestTheStoreStepSaysHowToMakeTheFirstStore(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	send(m, key("enter"))
	send(m, key("enter"))
	m.authPick.SetCursor(3) // None
	send(m, key("enter"))
	send(m, storesMsg{attempt: m.attempt, stores: nil})
	send(m, key("enter"))
	if out := sized(m, 90, 40); m.step != stepStore || !strings.Contains(out, "no stores yet") || !strings.Contains(out, "ofga stores create") {
		t.Errorf("step %d says nothing about making a store:\n%s", m.step, out)
	}
}
