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
