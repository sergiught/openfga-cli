package playground

import (
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// editorNotice is how long the way back out of an editor nobody chose stays on
// screen before the editor takes it over.
const editorNotice = 1500 * time.Millisecond

// openEditorMsg opens the editor once its way out has been read.
type openEditorMsg struct {
	run tea.Cmd
	gen int // the workbench editorGen it was asked for under
}

// cancelEditor calls off an editor that has not opened yet.
func (m *Model) cancelEditor() {
	m.wb.editorOpening = false
	m.wb.editorGen++
}

// editFile hands the screen to the editor for the test file at path. created is
// set for a file that has just been made. With neither VISUAL nor EDITOR set the
// editor may be one the reader does not know, so how to leave it is said first.
func (m Model) editFile(editor string, args []string, path string, created bool) (tea.Model, tea.Cmd) {
	run := tea.ExecProcess(exec.Command(editor, append(args, path)...), func(err error) tea.Msg {
		return testFileEditedMsg{path: path, created: created, err: err}
	})
	if strings.TrimSpace(os.Getenv("VISUAL")) != "" || strings.TrimSpace(os.Getenv("EDITOR")) != "" {
		return m, run
	}
	leave := ":q"
	if editor == "nano" {
		leave = "ctrl+x"
	}
	m.wb.editorOpening = true
	gen := m.wb.editorGen
	note := m.wbStatus(toast.Info, "Opening "+editor+", "+leave+" to come back")
	return m, tea.Batch(note, tea.Tick(editorNotice, func(time.Time) tea.Msg { return openEditorMsg{run, gen} }))
}
