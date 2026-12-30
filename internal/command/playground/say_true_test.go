package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// There is no second view of a denied check, so there is nothing to switch.
func TestDeniedWhyDrawsNoTab(t *testing.T) {
	for _, cut := range []bool{false, true} {
		m := deniedWhy(t, 80, 24, readerTree(&fga.ResNode{Users: []string{"user:anne"}}), cut)
		head, regions := hit.Scan(m.resHeader(), "", nil)
		vis := ansi.Strip(head)
		assert.NotContains(t, vis, resToggleFull)
		assert.NotContains(t, vis, resTogglePath)
		assert.Contains(t, vis, "user:zed")
		assert.Equal(t, cut, strings.Contains(vis, whyNote), vis)
		assert.True(t, strings.HasSuffix(strings.TrimRight(vis, " "), "×"), vis)
		w, _ := m.sh.MainSize()
		assert.Equal(t, w, lipgloss.Width(vis))
		_, ok := regions.Find("key:w")
		assert.True(t, ok, "× can be clicked")
		_, ok = regions.Find("do:path:full")
		assert.False(t, ok)
	}
}

// Both groups of keys share their columns, the keys and what they do.
func TestHelpGroupsShareColumns(t *testing.T) {
	for _, sec := range []section{secStores, secModel, secTuples, secQuery, secAPILogs} {
		for _, size := range [][2]int{{141, 38}, {80, 24}} {
			m := sized(t, inPanelOf(t, sec, size[0]), size[0], size[1])
			front, global := m.helpRows()
			body := ansi.Strip(m.helpBody())
			// startsOf is the columns the descriptions of rows are drawn from.
			startsOf := func(rows [][2]string) map[int]bool {
				out := map[int]bool{}
				for _, r := range rows {
					first, _, _ := strings.Cut(r[1], " ")
					for _, l := range strings.Split(body, "\n") {
						key := strings.Index(l, r[0]+" ")
						if key < 0 {
							continue
						}
						if at := strings.Index(l[key+len(r[0]):], " "+first); at >= 0 {
							out[lipgloss.Width(l[:key+len(r[0])+at+1])] = true
							break
						}
					}
				}
				return out
			}
			// The descriptions of the first column start in one place in both.
			first := startsOf(global[:(len(global)+1)/2])
			assert.Len(t, first, 1, "section %v at %v\n%s", sec, size, body)
			if len(front) > 0 { // API Logs has no keys of its own
				assert.Equal(t, first, startsOf(front[:(len(front)+1)/2]), "section %v at %v\n%s", sec, size, body)
			}
			// A wide window has room for a second column, a narrow one has none
			// in GLOBAL.
			columns := 1
			// The view's keys keep their second one all the same.
			if size[0] == 80 && (sec == secStores || sec == secTuples) {
				assert.Len(t, startsOf(front), 2, "section %v at %v\n%s", sec, size, body)
			}
			if size[0] == 141 {
				columns = 2
				if sec != secQuery { // its front group is one column
					assert.Len(t, startsOf(append(front, global...)), 2, "section %v at %v\n%s", sec, size, body)
					if len(front) > 0 {
						assert.Len(t, startsOf(front), 2, "section %v at %v\n%s", sec, size, body)
					}
				}
			}
			assert.Len(t, startsOf(global), columns, "section %v at %v\n%s", sec, size, body)
		}
	}
}

// Keys 3 and 6 can show nothing without a store.
func TestFirstMessageWithoutAStoreList(t *testing.T) {
	m := hinted(t, 80, 24, SandboxOptions{}, func(m Model) tea.Msg {
		return storesLoadedMsg{gen: m.storesGen, err: errors.New("boom")}
	})
	assert.Contains(t, chipWords(t, m), "This is a sandbox. Press ? for help.")
	assert.NotContains(t, chipWords(t, m), "Press 3")
}
