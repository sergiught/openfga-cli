package playground

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// While the panel has the keys, the footer says how to get back to the list.
func TestAFocusedPanelNamesTheWayBack(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {110, 32}} {
		for _, sec := range []section{secProfiles, secStores, secTuples, secChanges, secAssertions, secTestResults} {
			configtest.Isolate(t)
			m := onSectionAt(t, sec, size[0], size[1])
			wbSeedDocuments(&m)
			if sec == secTestResults {
				m = press(t, m, "v")
			}
			m = press(t, m, "tab")
			if !m.panelFocused() {
				continue // this section has no panel at this size
			}
			keys := m.statusKeys()
			assert.Contains(t, keys, "esc list", "%s %v", sectionNames[sec], size)
			assert.Contains(t, strings.Split(seen(m), "\n")[size[1]-1], "esc list", "%s %v", sectionNames[sec], size)
			assert.Len(t, slices.DeleteFunc(keys, func(k string) bool { return !strings.HasPrefix(k, "esc ") }), 1,
				"%s %v: one esc", sectionNames[sec], size)
		}
	}
}
