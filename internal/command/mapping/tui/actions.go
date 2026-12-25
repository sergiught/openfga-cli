package tui

// The hints a component lists in Keys are its actions: the key, the name, and,
// by being there at all, that it applies now. The status row, the buttons, the
// palette and ? are all drawn from them, and choosing one sends its key.

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// action is one thing a key does.
type action struct{ key, name, words string }

// searchWords are what an action is also found by, by the first word of its
// name.
var searchWords = map[string]string{
	"Accept": "done", "Add": "new create", "Apply": "write send",
	"Cancel": "stop close", "Delete": "remove", "Discard": "delete remove drop",
	"Edit": "change", "Expect": "negative nothing", "Insert": "expression",
	"Load": "file import", "Open": "edit view show", "Paste": "import",
	"Plan": "preview dry run", "Quit": "exit close", "Remove": "delete",
	"Reset": "update expectations", "Resume": "continue retry", "Save": "write",
	"Help": "keys shortcuts", "Filter": "search find", "Undo": "restore",
	"Model": "check against", "Tests": "test",
}

func newAction(key, label string) action {
	r, n := utf8.DecodeRuneInString(label)
	name := string(unicode.ToUpper(r)) + label[n:]
	first, _, _ := strings.Cut(name, " ")
	return action{key: key, name: name, words: searchWords[first]}
}

// hintAction is the action of a hint, and whether its key can be sent: "↑↓
// move" names a way to move and no key to press. Of several keys for one thing
// it takes esc.
func hintAction(hint string) (action, bool) {
	key, label := splitHint(hint)
	switch {
	case strings.Contains(key, " / "):
		key = "esc"
	case strings.HasSuffix(key, "↵"): // alt+↵ too
		key = strings.TrimSuffix(key, "↵") + "enter"
	case key == "ctrl+c/q":
		key = "ctrl+c"
	}
	if _, ok := regionKey("key:" + key); !ok || label == "" {
		return action{}, false
	}
	return newAction(key, label), true
}

// button draws a as something to press.
func (a action) button() widget.Button {
	return widget.Button{
		Label:  a.name,
		Key:    a.key,
		Danger: throwsAway(a.name),
	}
}

// throwsAway is whether the action of this name loses work.
func throwsAway(name string) bool {
	for _, verb := range []string{"Delete", "Discard", "Drop", "Reload", "Save over"} {
		if strings.HasPrefix(name, verb) {
			return true
		}
	}
	return false
}

// titleRegion starts the region of a button of the heading, before its key.
const titleRegion = "do:act-"

// titleButtons are the pane's actions in the order of its hints, for the
// heading. The way out, the help and the filter have their own places.
func (w *workspace) titleButtons() []widget.Button {
	if w.paneHidden() && w.loadErr == nil || w.covered() {
		return nil
	}
	// Under a dialog the heading keeps the buttons of what the dialog is over.
	hints := slices.Clone(w.keysOf(w.behind(w.active)))
	// Closed, the preview has nothing on screen to open it with. It goes before
	// the ways to other screens, which a narrow heading drops first.
	if st := w.stacks[w.active]; w.active == paneRules && !w.previewShown() && (!st.Typing() || st.FilterTyping()) {
		at := slices.IndexFunc(hints, func(h string) bool { return h == "t tests" || h == "m model" })
		if at < 0 {
			at = len(hints)
		}
		hints = slices.Insert(hints, at, "v preview")
	}
	var out []widget.Button
	for _, hint := range hints {
		a, ok := hintAction(hint)
		switch {
		case !ok, a.key == "esc", a.key == "?", a.key == "/", a.key == "tab", a.key == "u":
			continue
		}
		b := a.button()
		b.ID = titleRegion + a.key
		b.Main = len(out) == 0
		out = append(out, b)
	}
	return out
}

// paneActions is everything a key does where the user is, for the palette.
func (w *workspace) paneActions() []action {
	var out []action
	// Over the list, only the preview is in reach.
	hints := []string{w.previewHint(), "esc close"}
	if !w.covered() {
		hints = w.paneKeys()
	}
	for _, hint := range hints {
		if a, ok := hintAction(hint); ok && a.key != "?" && a.key != "tab" && a.name != "Sidebar" {
			out = append(out, a)
		}
	}
	// As saveKey has it: ctrl+s does nothing but complain otherwise.
	if w.loadErr == nil && (w.file == nil || w.file.Editable) && !w.applying {
		out = append(out, newAction("ctrl+s", "save"))
	}
	if w.undoable() && !w.covered() && !has(out, "u") {
		out = append(out, newAction("u", "undo delete"))
	}
	if w.active == paneRules && !w.covered() {
		a, _ := hintAction(w.previewHint())
		out = append(out, a)
	}
	if w.previewShown() {
		out = append(out, newAction("pgup", "page preview up"), newAction("pgdown", "page preview down"))
		if other, ok := w.preview.Switch(); ok {
			out = append(out, newAction("ctrl+t", "preview "+other))
		}
	}
	if w.width >= minWidth && w.sh.SidebarShown() != shell.SidebarOver {
		out = append(out, newAction("ctrl+b", "open or close the sidebar"))
	}
	out = append(out, newAction("?", "help"))
	if !has(out, "ctrl+c") { // while applying it is there as Stop
		out = append(out, newAction("ctrl+c", "quit"))
	}
	return out
}

func has(acts []action, key string) bool {
	for _, a := range acts {
		if a.key == key {
			return true
		}
	}
	return false
}
