package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// A path that goes through no added tuple does not depend on them.
func TestAStoredPublicTupleStillSaysEveryoneHasIt(t *testing.T) {
	m := askedWithAdded(t, [3]string{"user:anne", "public_viewer", "document:1"},
		map[string]map[string]any{"document:1#public_viewer": usersNode("document:1#public_viewer", "user:*")},
		[]string{"user:* public_viewer document:1"},
		openfga.TupleKey{User: "user:bob", Relation: "viewer", Object: "document:2"})
	wantSaid(t, m, "Every user has this: user:* public_viewer document:1.", "tuples you added")
}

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

// The user is in the first side of a "but not", so "none of these branches
// gives" it would be false.
func TestDeniedWhyOfAButNotSaysWhatTakesItAway(t *testing.T) {
	const name = "document:roadmap#reader"
	side := func(granted bool, rel string, users ...string) *fga.ResNode {
		return &fga.ResNode{Name: name, Computed: "document:roadmap#" + rel, Granted: granted,
			Children: []*fga.ResNode{{Name: "document:roadmap#" + rel, Users: users, Granted: granted}}}
	}
	butNot := func(base, taken *fga.ResNode) *fga.ResNode {
		return &fga.ResNode{Name: name, Op: fga.ResExclusion, Children: []*fga.ResNode{base, taken}}
	}
	direct := &fga.ResNode{Name: name, Users: []string{"user:zed"}, Granted: true}
	public := &fga.ResNode{Name: name, Users: []string{"user:*"}, Granted: true}
	parent := &fga.ResNode{Name: name, TTUFrom: "document:roadmap#parent", TTUTo: []string{"folder:f#blocked"}, Granted: true}
	both := &fga.ResNode{Name: name, Op: fga.ResUnion, Granted: true,
		Children: []*fga.ResNode{side(true, "banned", "user:zed"), side(false, "suspended")}}

	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		for tree, want := range map[*fga.ResNode]string{
			butNot(direct, side(true, "banned", "user:zed")): "user:zed would be a reader, but banned takes that away.",
			butNot(public, side(true, "banned", "user:zed")): "user:zed would be a reader, but banned takes that away.",
			butNot(direct, parent):                           "user:zed would be a reader, but blocked from parent takes that away.",
			butNot(direct, both):                             "user:zed would be a reader, but the rule takes that away.",
			// A public tuple that nothing takes away, on the other side of an "and".
			readerTree(&fga.ResNode{Name: name, Users: []string{"user:*"}}): "None of these branches gives user:zed reader.",
			// The first side does not give it, so there is nothing to take away.
			butNot(&fga.ResNode{Name: name, Users: []string{"user:anne"}}, side(true, "banned", "user:zed")): "None of these branches gives user:zed reader.",
		} {
			seen := plainView(deniedWhy(t, size[0], size[1], tree, false))
			assert.Contains(t, seen, want, "at %v", size)
			assert.Equal(t, 1, strings.Count(seen, "takes that away")+strings.Count(seen, "None of these"), "at %v: said once", size)
		}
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

// The key is not parted from what it does, wherever the message wraps, and still
// reads as a key.
func TestFirstMessageKeepsTheHelpKeyWithItsWords(t *testing.T) {
	on, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(style.Primary).Render("x"), "x")
	for _, size := range [][2]int{{141, 38}, {80, 24}, {60, 16}} {
		// A notice ahead of the message moves the wrap one cell at a time.
		m := hinted(t, size[0], size[1], SandboxOptions{}, samples)
		for n := range 20 {
			m.toasts.Drop(hintToast)
			m.hintDue, m.hintNotice = true, "Kept"+strings.Repeat("!", n)
			m.firstRunNotice(nil)
			said := strings.ReplaceAll(ansi.Strip(m.toasts.View()), "\u00a0", " ")
			assert.Contains(t, said, "? for help.", "at %v after %d", size, n)
			assert.Contains(t, m.toasts.View(), on+"?", "at %v after %d: the key is lit", size, n)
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

// The server checks a direct box by the whole relation, so under a "but not" it
// reads as missing though the tuple is there. The tuples say what is true.
func TestDeniedWhyOfAServerTreeSaysWhatTakesItAway(t *testing.T) {
	const doc = "document:1"
	held := key3("user:anne", "viewer", doc)
	banned := key3("user:anne", "banned", doc)
	timed := key3("user:anne", "gated", doc)
	timed.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
	for _, c := range []struct {
		relation string
		tuple    openfga.TupleKey
		want     string
	}{
		{"viewer", held, "user:anne would be a viewer, but banned takes that away."},
		// Its condition does not hold, so nothing says anne would have it.
		{"gated", timed, "None of these branches gives user:anne gated."},
	} {
		m := deniedModel(t, [3]string{"user:anne", c.relation, doc}, c.tuple, banned)
		m, _ = send(t, m, key("w"))
		reply := treeReply(m)
		ref := doc + "#" + c.relation
		reply.root = &fga.ResNode{Name: ref, Op: fga.ResExclusion, Children: []*fga.ResNode{
			{Name: ref, Users: []string{"user:anne"}},
			{Name: ref, Computed: doc + "#banned", Granted: true},
		}}
		m, _ = send(t, m, reply)
		require.True(t, m.showRes)
		assert.Contains(t, plainView(m), c.want)
	}
}
