package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
)

// A store whose creation is answered while something is being typed leaves the
// typing alone: the letters that follow must not act as commands.
func TestAStoreCreatedLateDoesNotEndTheTyping(t *testing.T) {
	for _, s := range []section{secProfiles, secStores, secTuples, secChanges, secAssertions, secQuery} {
		m := sectionOf(sizedModel(t, 130, 34), s)
		start, want := "/", "/ de"
		if s == secQuery {
			start, want = "enter", "de"
		}
		m = typed(t, m, start, "d")
		m, _ = send(t, m, storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), store: openfga.Store{ID: "store-new", Name: "new"}})
		m = typed(t, m, "e")
		if v := plainView(m); !strings.Contains(v, want) || m.confirm != nil || m.formKind != formNone {
			t.Errorf("%s: no %q on screen, form %v, question %v:\n%s", sectionNames[s], want, m.formKind, m.confirm != nil, v)
		}
	}
}
