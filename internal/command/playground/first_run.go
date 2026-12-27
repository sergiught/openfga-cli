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
	sandboxHint  = "Press 3 to see a model, 6 to ask a question, ? for help."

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
// when the stores it speaks of have been listed, or could not be.
func (m *Model) firstRunNotice(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		m.toasts.Drop(hintToast)
	}
	if !m.hintDue || !m.storesLoaded && m.loadErr[secStores] == nil {
		return nil
	}
	m.hintDue = false
	text := m.sandboxGreeting() + " " + sandboxHint
	if m.hintNotice != "" {
		text = m.hintNotice + " " + text
	}
	cmd := m.pushHint(icons.ASCII(text))
	// A bare digit in a sentence does not read as a key without its colour.
	m.toasts.Light(hintToast, "3", "6", "?")
	return cmd
}

// sandboxGreeting says what this is, and that it holds sample data only when a
// sample store was listed: a kept sandbox may have none left.
func (m Model) sandboxGreeting() string {
	for _, s := range m.stores {
		if _, ok := m.sandboxWorkspaces[s.Name]; ok {
			return "This is a sandbox with sample data."
		}
	}
	return "This is a sandbox."
}
