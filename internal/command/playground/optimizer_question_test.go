package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// ctrl+c over the Write dialog asks in front of it: what is read is what the
// keys and the pointer answer, and Cancel returns to the dialog.
func TestOptimizer_QuitQuestionCoversTheWriteDialog(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {40, 10}} {
		m := sized(t, review(t, referenceDSL(t)).(Model), size[0], size[1])
		m = feed(t, m, key("a"))
		m = feed(t, m, key("w"))
		if !m.opt.dialog {
			t.Fatalf("%v: no write dialog", size)
		}
		before := seen(m)

		asked := feed(t, m, key("ctrl+c"))
		out := seen(asked)
		if !strings.Contains(out, "Quit and lose") || strings.Contains(out, "Write optimized model?") {
			t.Fatalf("%v: the question is not what is drawn:\n%s", size, out)
		}
		back := clickID(t, asked, "type:esc")
		if back.confirm != nil || seen(back) != before {
			t.Errorf("%v: Cancel did not bring the dialog back:\n%s", size, seen(back))
		}
		x, y := regionAt(t, asked, "type:y")
		asked.guard = m.guard
		_, cmd := asked.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if cmd == nil {
			t.Errorf("%v: a press on Quit did nothing", size)
		}
	}
}
