package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// helpSections is the help's rows with the columns closed up: the first block,
// which is the heading and keys of what is in front, and the whole of it.
func helpSections(h *wsHarness) (first []string, all string) {
	h.t.Helper()
	var rows []string
	for _, l := range h.w.helpLines(100) {
		rows = append(rows, strings.Join(strings.Fields(plain(l)), " "))
	}
	end := slices.Index(rows, "")
	if end < 0 {
		end = len(rows)
	}
	return rows[:end], strings.Join(rows, "\n")
}

// wantHelp checks the help starts with name and exactly rows, with GLOBAL after.
func wantHelp(t *testing.T, h *wsHarness, name string, rows ...string) {
	t.Helper()
	first, all := helpSections(h)
	if want := append([]string{name}, rows...); !slices.Equal(first, want) {
		t.Errorf("the help starts with %q, want %q:\n%s", first, want, all)
	}
	if !strings.Contains(all, "\n\nGLOBAL\n") {
		t.Errorf("GLOBAL does not follow %s:\n%s", name, all)
	}
}

func TestHelpStartsWithTheKeysInFront(t *testing.T) {
	at := Focus{Rule: 0}
	push := func(p pane, c func(*Session) component) func(*wsHarness) {
		return func(h *wsHarness) {
			h.w.show(p)
			h.w.stacks[p].push(c(h.w.sess))
		}
	}
	over := func(c func(*wsHarness) component) func(*wsHarness) {
		return func(h *wsHarness) { h.w.openOverlay(newStack(h.w.sess, c(h)), nil) }
	}
	check := func(h *wsHarness) {
		h.w.doc.Rules[0].Name = ""
		h.w.runCheck()
		h.press("2")
	}
	applying := func(h *wsHarness) {
		h.press("4")
		h.w.stacks[paneApply].items[0].(*applyView).applying = true
	}
	for _, tc := range []struct {
		name string
		open func(*wsHarness)
		rows []string
	}{
		{"RULES", func(*wsHarness) {}, []string{"↵ open", "a add", "d delete", "/ filter", "m model", "t tests"}},
		{"CHECK", func(h *wsHarness) { h.press("2") }, []string{"m model"}},
		{"CHECK", check, []string{"↵ open", "/ filter", "m model"}},
		{"APPLY", func(h *wsHarness) { h.press("4") }, []string{"space select", "p plan", "v paste", "o load", "d remove", "/ filter"}},
		{"APPLY", applying, []string{"ctrl+c/q stop"}},
		{"TESTS", func(h *wsHarness) { h.press("3") }, []string{"↵ open", "a add", "d delete", "r run", "e rule", "/ filter"}},
		{"RULE", push(paneRules, func(s *Session) component { return newRuleSpoke(s, at) }), []string{"↑↓ move", "↵ open"}},
		{"ACTION", push(paneRules, func(s *Session) component { return newActionPick(s, at) }), []string{"↑↓ move", "↵ select"}},
		{"TUPLES", push(paneRules, func(s *Session) component { return newTupleList(s, at) }), []string{"↵ edit", "a add", "d delete"}},
		{"TUPLE FILTERS", push(paneRules, func(s *Session) component { return newFilterList(s, at) }), []string{"a add"}},
		{"VARIABLES", push(paneRules, func(s *Session) component { return newVarList(s, at) }), []string{"a add"}},
		{"ITERATOR", push(paneRules, func(s *Session) component { return newIterHub(s, at) }), []string{"↑↓ move", "↵ select"}},
		{"TEST", push(paneTests, func(s *Session) component { return newTestEditor(s, at, 0) }), []string{"↵ edit", "a add tuple", "r reset", "n expect nothing"}},
		// The keys part of a hint can hold several words.
		{"DISCARD", over(func(h *wsHarness) component { return newConfirm(h.w.sess, "Discard", "Discard?", "discard") }), []string{"y discard", "esc cancel"}},
		{"DELETE THIS RULE?", push(paneRules, func(s *Session) component { return newConfirmDelete(s, 0) }), []string{"y delete", "esc cancel"}},
		{"SAVE BEFORE YOU QUIT?", over(func(h *wsHarness) component { return newQuitPrompt(h.w.sess, h.w.path) }), []string{"s save", "d discard", "esc cancel"}},
		{"CHECK AGAINST A MODEL", func(h *wsHarness) { h.press("m") }, []string{"↑↓ choose", "↵ select", "esc keep current"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// With a store, so Apply is not blocked.
			h := applyWs(t, twoRules, &fakeStore{})
			tc.open(h)
			h.press("?")
			if !h.w.help {
				t.Fatal("? did not open the help")
			}
			wantHelp(t, h, tc.name, tc.rows...)
		})
	}
}

func TestHelpKeepsKeysTheFooterDrops(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(60, 16)
	h.press("3") // Tests has more keys than the row holds
	rows := strings.Split(h.view(), "\n")
	if footer := rows[len(rows)-1]; !strings.Contains(footer, "↵ open") || strings.Contains(footer, "/ filter") {
		t.Fatalf("the footer drops nothing, so this proves nothing: %s", footer)
	}
	h.press("?")
	if _, all := helpSections(h); !strings.Contains(all, "\n/ filter\n") {
		t.Errorf("the help lacks a key the footer drops:\n%s", all)
	}
	if h.w.helpOff != 0 {
		t.Errorf("the help opens at row %d, want the top", h.w.helpOff)
	}
}

// From the sidebar the help still says what the pane beside it takes.
func TestHelpFromTheSidebarListsThePaneKeys(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("esc", "?")
	wantHelp(t, h, "RULES", "↵ open", "a add", "d delete", "/ filter", "m model", "t tests")
}

// A kept filter changes what esc does, so it is no longer GLOBAL's esc.
func TestHelpListsEscWhenItClearsTheFilter(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("/")
	h.typeText("member")
	h.press("enter")
	h.run()
	h.press("?")
	wantHelp(t, h, "RULES", "↵ open", "a add", "d delete", "/ filter", "m model", "t tests", "esc clear filter")
}

// A file that does not load leaves only what still works.
func TestHelpListsOnlyLiveKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mapping.yaml")
	if err := os.WriteFile(path, []byte("rules: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := openPath(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	h := newWsHarness(t, o, Options{})
	h.press("1", "?")
	wantHelp(t, h, "RULES", "e editor")

	// Apply with no store shows a message and takes no keys of its own.
	h = loadedWs(t, twoRules)
	h.press("4", "?")
	first, all := helpSections(h)
	if len(first) < 2 || first[0] != "APPLY" || !strings.HasPrefix(first[1], "Apply runs") {
		t.Errorf("a blocked Apply must list no keys:\n%s", all)
	}
}

// While a form is open ctrl+k is the field's own, so the command bar does not
// name it.
func TestTheCommandBarGoesQuietUnderAForm(t *testing.T) {
	for _, size := range [][2]int{{174, 32}, {100, 30}, {80, 24}, {60, 16}} {
		h := applyWs(t, twoRules, &fakeStore{})
		h.resize(size[0], size[1])
		last := func() string {
			rows := strings.Split(plain(h.w.View()), "\n")
			return rows[len(rows)-1]
		}
		if row := last(); !strings.Contains(row, "ctrl+k") {
			t.Errorf("%v: the bar misses its key: %q", size, row)
		}
		forms["trigger"](h)
		if row := last(); strings.Contains(row, "ctrl+k") {
			t.Errorf("%v: the bar names a key the form takes: %q", size, row)
		}
	}
}

// GLOBAL lists only the keys that work where the person is.
func TestHelpGlobalListsOnlyTheKeysThatWorkThere(t *testing.T) {
	everywhere := []string{"1 2 3 4", "tab / shift+tab", "ctrl+k or :", "ctrl+b"}
	preview := []string{"v", "ctrl+t", "pgup / pgdown"}
	for _, tc := range []struct {
		name      string
		open      []string
		has, lack []string
	}{
		{"rules", nil, slices.Concat(everywhere, preview), nil},
		{"check", []string{"2"}, everywhere, preview},
		{"the model dialog", []string{"m"}, []string{"ctrl+s", "?", "ctrl+c"}, slices.Concat(everywhere, preview, []string{"ctrl+d / ctrl+u"})},
	} {
		h := applyWs(t, twoRules, &fakeStore{})
		h.press(tc.open...)
		h.press("?")
		_, all := helpSections(h)
		_, global, _ := strings.Cut(all, "\n\nGLOBAL\n")
		global, _, _ = strings.Cut(global, "\n\n")
		listed := func(key string) bool {
			return slices.ContainsFunc(strings.Split(global, "\n"), func(row string) bool {
				return strings.HasPrefix(row, key+" ")
			})
		}
		for _, k := range tc.has {
			if !listed(k) {
				t.Errorf("%s: GLOBAL lacks %q:\n%s", tc.name, k, global)
			}
		}
		for _, k := range tc.lack {
			if listed(k) {
				t.Errorf("%s: GLOBAL lists %q, which does nothing there:\n%s", tc.name, k, global)
			}
		}
	}
}

// The mouse is captured, and ? says how to select text all the same.
func TestHelpSaysHowToSelectText(t *testing.T) {
	h := applyWs(t, twoRules, &fakeStore{})
	start := newStartScreen(context.Background(), Options{})
	for name, help := range map[string]string{
		"workspace": strings.Join(h.w.helpLines(60), "\n"),
		"start":     start.helpBody(60, 30),
	} {
		if !strings.Contains(strings.Join(strings.Fields(plain(help)), " "), "MOUSE shift+drag selects text (macOS: option or fn)") {
			t.Errorf("%s:\n%s", name, plain(help))
		}
	}
}
