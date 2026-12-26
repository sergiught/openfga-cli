package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const (
	runID    = "do:action:Run the query"
	fieldWhy = "type:ctrl+w"
)

var buttonQueries = map[string][]string{
	"check":          {"user:anne", "viewer", "document:roadmap"},
	"list-objects":   {"user:anne", "viewer", "document"},
	"list-users":     {"user", "viewer", "document:roadmap"},
	"list-relations": {"user:anne", "document:roadmap"},
}

func answerFor(mode string) queryResultMsg {
	v := buttonQueries[mode]
	msg := queryResultMsg{mode: mode, vals: [3]string{v[0], v[1]}, lines: []string{"document:roadmap"}}
	if len(v) > 2 {
		msg.vals[2] = v[2]
	}
	if mode == "check" {
		msg.badge, msg.ok, msg.lines = true, true, nil
	}
	return msg
}

// usePalette runs the palette row title, which works from a field too.
func usePalette(t *testing.T, m Model, title string) Model {
	t.Helper()
	m = press(t, m, "ctrl+k")
	for _, r := range title {
		m = press(t, m, string(r))
	}
	return press(t, m, "enter")
}

// Run has a button and the answer's actions are in the status row: each is there
// to press, from wherever the keys are, and does what its key does.
func TestQueryButtonsArePressedFromAnywhere(t *testing.T) {
	froms := map[string]func(*Model){
		"panel":   func(*Model) {},
		"sidebar": func(m *Model) { m.focus = shell.FocusSidebar },
		"a field": func(m *Model) { m.enterQueryEdit() },
	}
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for _, mode := range queryModes {
			for from, set := range froms {
				at := []any{"%s from %s at %v", mode, from, size}
				vals := buttonQueries[mode]
				m := inMode(t, size[0], size[1], mode, vals...)

				asked := m
				set(&asked)
				asked = clickID(t, asked, runID)
				require.NotZero(t, asked.queryPendingGen, "%v %v", asked.result.err, asked.status)
				assert.Equal(t, vals, asked.qform.Values()[:len(vals)], at...)
				assert.Contains(t, seen(asked), "asking", at...)
				assert.NotContains(t, regionIDs(asked), runID, at...)

				got := reply(t, m, answerFor(mode))
				set(&got)
				why, save := "key:w", "key:a"
				switch from {
				case "a field":
					why = fieldWhy
					got = usePalette(t, got, "Copy the answer")
				case "panel":
					got = press(t, got, "y")
				}
				if from != "sidebar" { // y and a are the panel's
					assert.Equal(t, from == "a field", got.editing, at...) // letters stay where they were
					assert.Equal(t, vals, got.qform.Values()[:len(vals)], at...)
					assert.Contains(t, got.status, "copied", at...)
				}

				answered := reply(t, m, answerFor(mode))
				set(&answered)
				if mode != "check" {
					assert.NotContains(t, regionIDs(answered), why, at...)
					assert.NotContains(t, regionIDs(answered), save, at...)
					continue
				}

				explained := clickID(t, answered, why)
				require.Equal(t, vals, explained.qform.Values()[:len(vals)], at...)
				tree, _ := explained.Update(resolutionMsg{storeID: explained.storeID, modelID: explained.modelID, gen: explained.resGen, root: &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}})
				explained = tree.(Model)
				require.True(t, explained.showRes, at...)
				for range 2 {
					was := explained.resPathOnly
					explained = clickID(t, explained, "key:p")
					assert.NotEqual(t, was, explained.resPathOnly, at...)
				}
				set(&explained)
				explained.editing = false
				shuts := []string{"key:w", "key:esc"}
				if from == "sidebar" { // esc is the sidebar's own there
					shuts = shuts[:1]
				}
				for _, shut := range shuts {
					assert.False(t, clickID(t, explained, shut).showRes, "%s: %s from %s at %v", shut, mode, from, size)
				}

				saved := answered
				switch from {
				case "sidebar":
					assert.NotContains(t, regionIDs(saved), save, at...)
					continue
				case "a field":
					saved = usePalette(t, saved, "Save as assertion")
				default:
					saved = clickID(t, saved, save)
				}
				assert.True(t, saved.assertionsWriting, at...)
				assert.Equal(t, from == "a field", saved.editing, at...)
				assert.Equal(t, vals, saved.qform.Values()[:len(vals)], at...)
			}
		}
	}
}

func TestQueryButtonsStayUnderALongAnswer(t *testing.T) {
	for _, size := range [][2]int{{60, 16}, {80, 24}, {100, 30}, {150, 42}} {
		for _, mode := range queryModes {
			m := inMode(t, size[0], size[1], mode, buttonQueries[mode]...)
			msg := answerFor(mode)
			if mode != "check" {
				msg.lines = repos(300)
			}
			m = reply(t, m, msg)
			ids := regionIDs(m)
			assert.Contains(t, ids, runID, "%s at %v", mode, size)
			assert.Contains(t, seen(m), "Run", "%s at %v", mode, size)
			assert.Contains(t, ids, "key:?", "%s at %v", mode, size)
			_, copies := paletteRow(m, "Copy the answer")
			assert.True(t, copies, "%s at %v", mode, size)
			if mode != "check" {
				continue
			}
			assert.Contains(t, seen(m), "ALLOWED", "%v", size)
			assert.Contains(t, ids, "key:w", "%v", size)
			// A narrow row drops the last hints whole, and "?" has them.
			if size[0] >= 80 {
				assert.Contains(t, ids, "key:a", "%v", size)
			}
			_, saves := paletteRow(m, "Save as assertion")
			assert.True(t, saves, "%v", size)
		}
		m := inMode(t, size[0], size[1], "check", buttonQueries["check"]...)
		m = reply(t, m, answerFor("check"))
		root := &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}
		for _, user := range repos(80) {
			root.Children = append(root.Children, &fga.ResNode{Name: user, Granted: true})
		}
		m = clickID(t, m, "key:w")
		tree, _ := m.Update(resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: root})
		m = tree.(Model)
		for range 100 {
			m = press(t, m, "down")
		}
		screen := seen(m)
		assert.True(t, m.resVP.AtBottom(), "%v", size)
		lines := strings.Split(strings.TrimRight(ansi.Strip(m.resVP.View()), " \n"), "\n")
		assert.Contains(t, screen, strings.TrimSpace(lines[len(lines)-1]), "%v: the tree's end", size)
		assert.Contains(t, screen, "esc close", "%v", size)
		assert.Contains(t, regionIDs(m), "key:w", "%v: the header's way out", size)
	}
}

// The two views of the tree are tabs, each pressed to show it.
func TestPathTabsSwitchTheView(t *testing.T) {
	m := inMode(t, 150, 42, "check", buttonQueries["check"]...)
	m = press(t, reply(t, m, answerFor("check")), "w")
	const node = "document:roadmap#viewer"
	root := &fga.ResNode{Name: node, Op: fga.ResUnion, Granted: true, Children: []*fga.ResNode{
		{Name: node, Users: []string{"user:carl"}},
		{Name: node, Users: []string{"user:anne"}, Granted: true, Via: "user:anne"},
	}}
	tree, _ := m.Update(resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: root})
	m = tree.(Model)
	require.True(t, m.showRes)

	m = clickID(t, m, "do:path:acl")
	assert.True(t, m.resPathOnly)
	assert.NotContains(t, seen(m), "user:carl")
	m = clickID(t, m, "do:path:full")
	assert.False(t, m.resPathOnly)
	assert.Contains(t, seen(m), "user:carl")
}
