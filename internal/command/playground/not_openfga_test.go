package playground

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestAnAnswerThatIsNotAListOfStoresIsNotAnEmptyServer(t *testing.T) {
	configtest.Isolate(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mdl := newModel(context.Background(), cli.New(log.New(io.Discard), config.New(), "test"), cl, "", "")
	var m tea.Model = mdl
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m, _ = m.Update(loadStoresCmd(context.Background(), cl, mdl.storesGen)())
	mm := m.(Model)
	mm.section = secStores
	body := strings.Join(strings.Fields(ansi.Strip(mm.sectionBody())), " ")
	for _, want := range []string{"The stores could not be read", "not like an OpenFGA server", "Is the API URL right?"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q: %s", want, body)
		}
	}
	if l := mm.topBar().ConnLabel; l != "server error" {
		t.Errorf("pill = %q", l)
	}
}
