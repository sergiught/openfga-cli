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
	runID   = "do:action:Run the query"
	whyID   = "do:action:Why: show the resolution"
	saveID  = "do:action:Save as assertion"
	copyID  = "do:action:Copy the answer"
	closeID = "do:action:Close the tree"
	pathID  = "do:action:Show the granting path only"
	fullID  = "do:action:Show the full tree"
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
				assert.Contains(t, seen(asked), "Running", at...)
				assert.NotContains(t, regionIDs(asked), runID, at...)

				got := reply(t, m, answerFor(mode))
				set(&got)
				got = clickID(t, got, copyID)
				assert.False(t, got.editing, at...)
				assert.Equal(t, vals, got.qform.Values()[:len(vals)], at...)
				assert.Contains(t, got.status, "copied", at...)
				if mode != "check" {
					assert.NotContains(t, regionIDs(got), whyID, at...)
					assert.NotContains(t, regionIDs(got), saveID, at...)
					continue
				}

				why := reply(t, m, answerFor(mode))
				set(&why)
				why = clickID(t, why, whyID)
				require.Equal(t, vals, why.qform.Values()[:len(vals)], at...)
				tree, _ := why.Update(resolutionMsg{storeID: why.storeID, modelID: why.modelID, gen: why.resGen, root: &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}})
				why = tree.(Model)
				require.True(t, why.showRes, at...)
				for range 2 {
					was, id := why.resPathOnly, pathID
					if was {
						id = fullID
					}
					why = clickID(t, why, id)
					assert.NotEqual(t, was, why.resPathOnly, at...)
				}
				set(&why)
				why.editing = false
				why = clickID(t, why, closeID)
				assert.False(t, why.showRes, at...)

				save := reply(t, m, answerFor(mode))
				set(&save)
				save = clickID(t, save, saveID)
				assert.False(t, save.editing, at...)
				assert.Equal(t, vals, save.qform.Values()[:len(vals)], at...)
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
			screen := seen(m)
			for _, want := range []string{"Run ctrl+s", "Copy"} {
				if want == "Run ctrl+s" && m.wideQuery() {
					want = "Run"
				}
				assert.Contains(t, screen, want, "%s at %v", mode, size)
			}
			if mode != "check" {
				continue
			}
			assert.Contains(t, screen, "ALLOWED", "%v", size)
			assert.Contains(t, screen, "Save assertion", "%v", size)
		}
		m := inMode(t, size[0], size[1], "check", buttonQueries["check"]...)
		m = reply(t, m, answerFor("check"))
		root := &fga.ResNode{Name: "document:roadmap#viewer", Granted: true}
		for _, user := range repos(80) {
			root.Children = append(root.Children, &fga.ResNode{Name: user, Granted: true})
		}
		m = clickID(t, m, whyID)
		tree, _ := m.Update(resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: root})
		m = tree.(Model)
		for range 100 {
			m = press(t, m, "down")
		}
		screen := seen(m)
		assert.True(t, m.resVP.AtBottom(), "%v", size)
		lines := strings.Split(strings.TrimRight(ansi.Strip(m.resVP.View()), " \n"), "\n")
		assert.Contains(t, screen, strings.TrimSpace(lines[len(lines)-1]), "%v: the tree's end", size)
		assert.Contains(t, screen, "Close", "%v", size)
	}
}
