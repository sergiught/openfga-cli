package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const (
	// firstRunHint is the one-time startup toast for a new config, and
	// sandboxHint ends the one for the sandbox.
	firstRunHint = "1–9 sections · ctrl+k commands · ? help"
	sandboxHint  = "Press 3 to see the model, 6 to ask a question, ? for help."

	hintToast = "first-run"
	// hintStaysFrom is the screen height from which the hint can stay without
	// hiding most of what it speaks about.
	hintStaysFrom = 16
)

// pushHint shows the first-run hint, which stays until a key or a click. On a
// small screen it expires like any other toast.
func (m *Model) pushHint(text string) tea.Cmd {
	if m.height > 0 && m.height < hintStaysFrom {
		return m.toasts.PushKeyed(hintToast, toast.Info, text)
	}
	m.toasts.PushSticky(hintToast, toast.Info, text)
	return nil
}

// firstRunNotice takes the hint down once the person acts, and shows the sandbox's
// when the stores it counts have been listed, or could not be.
func (m *Model) firstRunNotice(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		m.toasts.Drop(hintToast)
	}
	if !m.hintDue || !m.storesLoaded && m.loadErr[secStores] == nil {
		return nil
	}
	m.hintDue = false
	text := sandboxHint
	if m.storesLoaded {
		text = m.sandboxStores() + ". " + text
	}
	if m.hintNotice != "" {
		text = m.hintNotice + " " + text
	}
	cmd := m.pushHint(icons.ASCII(text))
	// A bare digit in a sentence does not read as a key without its colour.
	m.toasts.Light(hintToast, "3", "6", "?")
	return cmd
}

// sandboxStores counts the stores listed, calling them samples only when every
// one of them is.
func (m Model) sandboxStores() string {
	kind := "sample store"
	for _, s := range m.stores {
		if _, ok := m.sandboxWorkspaces[s.Name]; !ok {
			kind = "store"
		}
	}
	switch len(m.stores) {
	case 0:
		return "Sandbox with no stores"
	case 1:
		return "Sandbox with 1 " + kind
	}
	return "Sandbox with " + itoa(len(m.stores)) + " " + kind + "s"
}
