package tui

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping/auth0"
)

func TestOnlyAPickThatWritesTuplesPromisesThem(t *testing.T) {
	s := loadedWs(t, explainSrc).w.sess
	if v := plain(newEventPick(s, Focus{}, false).View(80, 40)); strings.Contains(v, "tuple") {
		t.Errorf("the pick for a rule's trigger promises tuples:\n%s", v)
	}
	if v := plain(newEventPick(s, Focus{}, true).View(80, 40)); !strings.Contains(v, "tuple") {
		t.Errorf("the pick for a new rule does not say what it gets:\n%s", v)
	}
}

func TestARecipesParagraphsStayApart(t *testing.T) {
	for _, e := range auth0.Catalog() {
		if e.Type != "user.updated" {
			continue
		}
		v := spaced(plain(newRecipeView(loadedWs(t, explainSrc).w.sess, e).body(100)))
		if strings.Contains(v, "everywhere.If") {
			t.Errorf("the paragraphs ran together:\n%s", v)
		}
	}
}
