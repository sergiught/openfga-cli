package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

func TestAMissingFileSaysSoAndItsEmptyRuleBearsNoVerdict(t *testing.T) {
	o := opened{path: filepath.Join(t.TempDir(), "typo.yaml"), doc: &mapping.Document{Rules: []mapping.Rule{{}}}}
	h := newWsHarness(t, o, Options{})
	h.resize(100, 30)
	v := spaced(h.view())
	if !strings.Contains(v, "typo.yaml does not exist yet; it is created") {
		t.Errorf("nothing says the file is new:\n%s", h.view())
	}
	if strings.Count(v, "✓") > 1 { // the Tests entry has one
		t.Errorf("an empty rule is ticked:\n%s", h.view())
	}
	h.press("enter")
	if v := h.view(); strings.Contains(v, "✗") || !strings.Contains(v, "add a tuple or a filter") {
		t.Errorf("the empty rule's page does not guide:\n%s", v)
	}
}

func TestTheBudgetLineIsPlain(t *testing.T) {
	got := plain(budgetLine(mapping.Preview{}, 80))
	if got != "0 tuples. One event may write up to 40." {
		t.Errorf("budget line = %q", got)
	}
}

func TestASaveThatRelaysAHandWrittenFileSaysSoOnce(t *testing.T) {
	// Spaces before a comment do not survive a save.
	h := loadedWs(t, strings.Replace(explainSrc, `version: "1"`, `version: "1"    # by hand`, 1))
	h.press("enter", "enter")
	h.w.doc.Rules[0].Name = "renamed"
	h.w.changed()
	h.resize(150, 42)
	h.w.save()
	if v := spaced(h.view()); strings.Count(v, "tidied") != 1 {
		t.Errorf("the first save does not say the layout changed:\n%s", h.view())
	}
	h.w.doc.Rules[0].Name = "again"
	h.w.changed()
	h.w.save()
	if v := spaced(h.view()); strings.Count(v, "tidied") != 1 {
		t.Errorf("the second save says it again:\n%s", h.view())
	}
}

func TestApplySaysWhatItDoesAndItsKey(t *testing.T) {
	h := loadedWs(t, explainSrc)
	c := newApplyView(h.w.sess, t.TempDir())
	c.setSamples(mapping.Events(&h.w.doc))
	if v := plain(c.View(80, 20)); !strings.Contains(v, "p plans the writes; a writes them, after asking") {
		t.Errorf("Apply does not say what p does:\n%s", v)
	}
}
