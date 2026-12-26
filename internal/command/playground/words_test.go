package playground

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOneFailureMakesOneToast(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("500")
	m := s.model(t, 110, 32)
	for _, sc := range loadedSections {
		tm, _ := m.Update(loadCmd(m, sc.sec)())
		m = tm.(Model)
	}
	if n := len(m.toasts.Levels()); n != 1 {
		t.Errorf("toasts = %d: %s", n, ansi.Strip(m.toasts.View()))
	}
}

