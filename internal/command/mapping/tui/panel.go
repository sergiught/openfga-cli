package tui

// The preview is the Rules pane's side panel: beside the list when the window
// is wide, over it when it is not.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

func (w *workspace) previewShown() bool {
	// A file that did not load has nothing to preview: the panel would show an
	// empty mapping as though it were the file.
	if w.active != paneRules || w.loadErr != nil {
		return false
	}
	if w.sh.SideBySide() {
		return !w.previewShut
	}
	return w.previewUp
}

// covered is whether the preview stands over the list, and so has the keys.
func (w *workspace) covered() bool { return w.previewShown() && !w.sh.SideBySide() }

// previewHint is the hint of v, which hides and shows the preview.
func (w *workspace) previewHint() string {
	if w.previewShown() {
		return "v hide preview"
	}
	return "v show preview"
}

func (w *workspace) openPreview() {
	w.previewShut, w.previewUp, w.panelOff = false, !w.sh.SideBySide(), 0
}

// closePreview is ×: beside the list it stays closed until asked for, over it
// it is only put away.
func (w *workspace) closePreview() {
	if w.sh.SideBySide() {
		w.previewShut = true
		return
	}
	w.previewUp = false
}

// coveredKey is a key while the preview is over the list: nothing typed may
// reach what cannot be seen.
func (w *workspace) coveredKey(s string) tea.Cmd {
	switch s {
	case "esc", "q":
		w.previewUp = false
	case "up", "k":
		w.scrollPanel(-1)
	case "down", "j":
		w.scrollPanel(1)
	case "?":
		w.openHelp()
	case "1", "2", "3", "4":
		return w.show(pane(s[0] - '1'))
	case "tab":
		return w.show((w.active + 1) % paneCount)
	case "shift+tab":
		return w.show((w.active + paneCount - 1) % paneCount)
	}
	return nil
}

// panelKeys are the status hints while the preview is over the list.
func (w *workspace) panelKeys() []string {
	return append(w.preview.Keys(), w.previewHint(), "esc close", "? help")
}

// sidePanel gives the frame an empty panel to measure by, nil with none.
func (w *workspace) sidePanel() *shell.Panel {
	if !w.previewShown() {
		return nil
	}
	p := &shell.Panel{Closable: true}
	w.sh.SetPanel(p)
	return p
}

// fillPanel puts the preview in p: the notes on the section, which switch it
// when pressed, over the section and what the sample evaluates to.
func (w *workspace) fillPanel(p *shell.Panel) {
	if p == nil {
		return
	}
	pw, ph := w.sh.PanelSize()
	body := w.preview.View(pw, max(ph-1, 1))
	head, notes := w.preview.Heading()
	if head == "" {
		head = "Preview"
	}
	note := ""
	for _, n := range notes {
		if n != "" && ansi.StringWidth(n) <= pw {
			note = style.Faint.Render(n)
			break
		}
	}
	if _, ok := w.preview.Switch(); ok && note != "" {
		note = hit.Mark("key:ctrl+t", note)
	}
	p.Title, p.Body = head, note+"\n"+strings.TrimRight(body, "\n")
	w.panelOff = min(w.panelOff, w.sh.PanelMaxScroll(p))
	p.Scroll = w.panelOff
}

// scrollPanel scrolls the section on show, or the whole panel when what stands
// under the section is taller than the panel by itself.
func (w *workspace) scrollPanel(rows int) {
	if w.preview.maxOff > 0 {
		w.preview.scroll(rows)
		return
	}
	w.panelOff = max(w.panelOff+rows, 0)
}

// pagePanel is scrollPanel for the page keys. The section on show pages itself.
func (w *workspace) pagePanel(k tea.KeyPressMsg) {
	if w.preview.maxOff > 0 {
		w.preview.Update(k)
		return
	}
	_, h := w.sh.PanelSize()
	rows := max(h-1, 1)
	if k.String() == "pgup" {
		rows = -rows
	}
	w.scrollPanel(rows)
}

// dragTo moves what the dragged scrollbar belongs to, to row y of it.
func (w *workspace) dragTo(st *Stack, y int) {
	if w.drag == "scrollbar:preview" {
		w.preview.dragTo(y)
		return
	}
	scrollBar(st.top(), w.drag, y)
}
