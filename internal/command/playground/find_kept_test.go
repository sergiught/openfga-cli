package playground

import (
	"strings"
	"testing"
)

// down and tab leave a find with no hit on screen, still being typed.
func TestAFindWithNoHitSurvivesDownAndTab(t *testing.T) {
	m := sectionOf(sizedModel(t, 110, 32), secTuples)
	m = typed(t, m, "/", "z", "z", "q")
	m.tuplesList.ResyncFilter() // the list matches in the background
	m = typed(t, m, "down", "tab")
	if v := plainView(m); !strings.Contains(v, "/ zzq") || !m.filterTyping() {
		t.Errorf("typing %v:\n%s", m.filterTyping(), v)
	}
}
