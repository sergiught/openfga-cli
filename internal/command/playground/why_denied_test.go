package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// deniedWhy is Why opened on a denied check of user:zed, answered with tree.
func deniedWhy(t *testing.T, width, height int, tree *fga.ResNode, cut bool) Model {
	t.Helper()
	vals := [3]string{"user:zed", "reader", "document:roadmap"}
	m := queryAt(t, width, height, false, vals[0], vals[1], vals[2])
	m, _ = send(t, m, queryResultMsg{badge: true, mode: "check", vals: vals, ms: 3})
	m, _ = send(t, m, key("ctrl+w"))
	reply := treeReply(m)
	reply.root, reply.cut = tree, cut
	m, _ = send(t, m, reply)
	require.True(t, m.showRes)
	return m
}

func readerTree(children ...*fga.ResNode) *fga.ResNode {
	return &fga.ResNode{Name: "document:roadmap#reader", Op: fga.ResUnion, Children: children}
}

func TestDeniedWhySaysTheAnswerInOneSentence(t *testing.T) {
	const name = "document:roadmap#reader"
	nobody := readerTree(&fga.ResNode{Name: name, Users: []string{"user:anne"}})
	// One side of an "and" holds, or the user is listed where the tuple does not count.
	held := readerTree(&fga.ResNode{Name: name, Users: []string{"user:zed"}, Granted: true})
	listed := readerTree(&fga.ResNode{Name: name, Users: []string{"user:zed"}})
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		for tree, want := range map[*fga.ResNode]string{
			nobody: "user:zed is in none of these.",
			held:   "None of these branches gives user:zed reader.",
			listed: "None of these branches gives user:zed reader.",
		} {
			m := deniedWhy(t, size[0], size[1], tree, false)
			seen := plainView(m)
			assert.Contains(t, seen, want, "at %v", size)
			// The line has the blank row's place, so the tree keeps its rows.
			assert.Contains(t, seen, "direct", "at %v", size)
			_, h := m.sh.MainSize()
			assert.Equal(t, h-2, m.resVP.Height(), "at %v", size)
		}
	}
}

// What was not all checked may still hold the user.
func TestPartlyCheckedWhyDoesNotSayNone(t *testing.T) {
	m := deniedWhy(t, 141, 38, readerTree(&fga.ResNode{Users: []string{"user:anne"}}), true)
	assert.NotContains(t, plainView(m), "none of these")
	assert.NotContains(t, plainView(m), "None of these")
}

func TestAllowedWhyHasNoVerdictLine(t *testing.T) {
	m := afterRun(whyModel(t))
	m, _ = send(t, m, key("w"))
	m, _ = send(t, m, treeReply(m))
	assert.NotContains(t, plainView(m), "none of these")
	assert.Contains(t, plainView(m), resTogglePath)
}

func TestDeniedWhyOffersNoGrantingPath(t *testing.T) {
	m := deniedWhy(t, 141, 38, readerTree(&fga.ResNode{Users: []string{"user:anne"}}), false)
	assert.NotContains(t, plainView(m), resTogglePath)
	assert.NotContains(t, strings.ToLower(strings.Join(offered(m), "\n")), "granting path")
	m, _ = send(t, m, key("p"))
	assert.False(t, m.resPathOnly, "p switched to a path there is not")
	m, _ = send(t, m, key("?"))
	assert.NotContains(t, strings.ToLower(ansi.Strip(plainView(m))), "granting path")
}

func TestWhyKeyHelpIsInPlainWords(t *testing.T) {
	m := afterRun(whyModel(t))
	// Tall enough for ? to show every key at once.
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 141, Height: 70})
	for _, actions := range [][]action{queryActions(), assertionActions()} {
		var help []string
		for _, a := range actions {
			if a.help[0] == "w" && a.label == "why" {
				help = append(help, a.help[1])
			}
		}
		require.Len(t, help, 1)
		assert.True(t, strings.HasPrefix(help[0], "why it was answered this way"), help[0])
	}
	m, _ = send(t, m, key("?"))
	assert.Contains(t, ansi.Strip(plainView(m)), "why it was answered this way")
}
