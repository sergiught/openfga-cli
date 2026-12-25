package tui

// The palette is the menu over the command bar: what a key does here, the
// panes and the rules in the file, searched as it is typed.

import (
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

const (
	paletteTitle  = "Go to or run"
	palettePrompt = "type to search"
)

// paletteRow is one choice: the text it is found by, and its picker item,
// whose Value is "key:<key>", "nav:<pane>" or "rule:<index>".
type paletteRow struct {
	item  picker.Item
	words string
}

type palette struct {
	input textinput.Model
	rows  []paletteRow // as they were when it opened
	pick  *picker.Picker
	shown pickerView
}

// canOpenPalette is whether nothing open needs the keys: no help, no dialog and
// no form. A list's filter keeps what is typed in it, so it does not count.
func (w *workspace) canOpenPalette() bool {
	if w.help || w.pal != nil {
		return false
	}
	if _, st := w.dialog(); st != nil {
		return false
	}
	return !w.typing() || w.stacks[w.active].FilterTyping()
}

func (w *workspace) openPalette() tea.Cmd {
	if w.over {
		w.closeOver()
	}
	w.setHover("")
	p := &palette{input: field.NewInput(palettePrompt), rows: w.paletteRows()}
	cmd := p.input.Focus()
	p.search()
	w.pal = p
	return cmd
}

func (w *workspace) paletteRows() []paletteRow {
	var rows []paletteRow
	add := func(group, title, key, value, words string) {
		rows = append(rows, paletteRow{
			item:  picker.Item{Group: group, Title: title, Key: key, Value: value},
			words: strings.ToLower(title + " " + words),
		})
	}
	for _, a := range w.paneActions() {
		add(paneNames[w.active], a.name, shortcut(a.key), "key:"+a.key, a.name+" "+a.words+" "+a.key)
	}
	for p := range paneCount {
		if p != w.active {
			n := strconv.Itoa(int(p) + 1)
			add("Go to", paneNames[p], n, "nav:"+strconv.Itoa(int(p)), paneNames[p])
		}
	}
	if w.loadErr == nil {
		for i, r := range w.doc.Rules {
			name := style.SanitizeTerminal(r.Name)
			if name == "" {
				name = "rule " + strconv.Itoa(i+1)
			}
			add("Rules in the file", name, "", "rule:"+strconv.Itoa(i), name)
		}
	}
	return rows
}

// shortcut is how a key stands beside an action.
func shortcut(key string) string {
	switch key {
	case "enter":
		return "↵"
	case "pgdown":
		return "pgdn"
	}
	return key
}

// search keeps the rows that have every word typed.
func (p *palette) search() {
	words := strings.Fields(strings.ToLower(p.input.Value()))
	var items []picker.Item
rows:
	for _, r := range p.rows {
		for _, word := range words {
			if !strings.Contains(r.words, word) {
				continue rows
			}
		}
		items = append(items, r.item)
	}
	p.pick = picker.New(items)
	p.pick.SetName("palette")
	p.pick.Find = words
	p.shown = pickerView{}
}

// update takes what is typed or pasted into the command bar.
func (p *palette) update(msg tea.Msg) tea.Cmd {
	was := p.input.Value()
	input, cmd := p.input.Update(msg)
	p.input = input
	if input.Value() != was {
		p.search()
	}
	return cmd
}

// paletteKey is a key while the palette is open.
func (w *workspace) paletteKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+k":
		w.pal = nil
	case "enter":
		return w.choose()
	case "up", "ctrl+p":
		w.pal.pick.Move(-1)
	case "down", "ctrl+n", "tab":
		w.pal.pick.Move(1)
	case "shift+tab":
		w.pal.pick.Move(-1)
	case "pgup":
		w.pal.pick.Page(-1)
	case "pgdown":
		w.pal.pick.Page(1)
	default:
		return w.pal.update(k)
	}
	return nil
}

// pressPalette is a press while the palette is open: a row chooses at once, and
// a press beside it closes it.
func (w *workspace) pressPalette(h hit.Hit) tea.Cmd {
	switch {
	case w.pal.pick.Press(h):
		return w.choose()
	case h.ID == "do:menu-outside" || h.ID == "bar":
		w.pal = nil
	case h.ID == "key:enter":
		return w.choose()
	case h.ID == "key:esc":
		w.pal = nil
	}
	return nil
}

// choose does what the selected row says: an action's key goes the way the
// keyboard's would.
func (w *workspace) choose() tea.Cmd {
	value := w.pal.pick.Selected().Value
	if value == "" {
		return nil
	}
	w.pal = nil
	// A filter being typed is kept first, or an action's key would be typed
	// into it. enter and esc are the filter's own.
	var kept tea.Cmd
	if w.stacks[w.active].FilterTyping() && value != "key:enter" && value != "key:esc" {
		kept = w.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	kind, what, _ := strings.Cut(value, ":")
	switch kind {
	case "nav":
		i, _ := strconv.Atoi(what)
		return tea.Batch(kept, w.show(pane(i)))
	case "rule":
		i, _ := strconv.Atoi(what)
		w.previewUp = false
		return tea.Batch(kept, w.jump(Jump{Rule: i}))
	}
	k, ok := regionKey(value)
	if !ok {
		return kept
	}
	// The action is the pane's, wherever the keys were.
	w.focus = shell.FocusPanel
	if what == "?" {
		w.openHelp()
		return kept
	}
	return tea.Batch(kept, w.key(k))
}

// drawPalette sets the command bar, and the menu over it while it is open.
func (w *workspace) drawPalette() {
	w.sh.SetMenu("")
	if w.pal == nil {
		_, st := w.dialog()
		typing := w.typing() && !w.stacks[w.active].FilterTyping()
		w.sh.SetCommandBar(shell.CommandBar{Prompt: paletteTitle, Key: "ctrl+k", Dim: w.help || st != nil || typing})
		return
	}
	mw, mh := w.sh.MenuSize()
	w.pal.input.SetWidth(w.sh.InputWidth())
	w.sh.SetCommandBar(shell.CommandBar{Typing: true, Input: w.pal.input.View()})
	note := ""
	if w.pal.pick.Len() == 0 {
		note = "No command matches."
	}
	w.sh.SetMenu(picker.Menu(&w.pal.shown, w.pal.pick, paletteTitle, note, mw, w.height/2, mh))
}
