package playground

import (
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"strings"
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

func TestAServerThatFailedSaysWhereToLook(t *testing.T) {
	const want = "The server failed. r tries again; details in 9 API Logs."
	s := newLoadServer(t)
	s.mode.Store("500")
	m := reload(t, s.model(t, 110, 32), secTuples)
	if got := bodyText(m); !strings.Contains(got, want) {
		t.Errorf("body: %s", got)
	}
	// A write keeps the server's own words.
	m.toasts = toast.New()
	m.toastErr("delete store", &openfga.ErrorResponse{Message: "it broke"})
	if got := ansi.Strip(m.toasts.View()); !strings.Contains(got, "it broke") {
		t.Errorf("toast: %s", got)
	}
}
