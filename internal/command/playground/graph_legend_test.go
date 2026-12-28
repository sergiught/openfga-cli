package playground

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	transformer "github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// A legend that takes a row per group keeps the colours of both rows: only the
// cost view has a note under its legend.
func TestTwoRowDiagramLegendKeepsItsColours(t *testing.T) {
	configtest.Isolate(t)
	dsl, err := os.ReadFile("../../fga/testdata/docs_model.fga")
	if err != nil {
		t.Fatal(err)
	}
	js, err := transformer.TransformDSLToJSON(string(dsl))
	if err != nil {
		t.Fatal(err)
	}
	var docs openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(js), &docs); err != nil {
		t.Fatal(err)
	}
	tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	tm, _ = tm.Update(modelLoadedMsg{modelID: "m", graph: fga.ParseModel(&docs)})
	tm, _ = tm.Update(key("3"))
	m := tm.(Model)
	m.graphVP.SetContent(m.renderGraph())

	rows := strings.Split(m.graphHeader, "\n")
	if len(rows) != 2 {
		t.Fatalf("legend rows = %d, want 2:\n%s", len(rows), ansi.Strip(m.graphHeader))
	}
	want := []string{"cost", "takes its own type"}
	for i, row := range rows {
		if !strings.Contains(ansi.Strip(row), want[i]) {
			t.Errorf("row %d = %q, want %q in it", i, ansi.Strip(row), want[i])
		}
	}
	// The marks of the second row are in their own colours, not one faint note.
	note := style.Faint.Render(ansi.Strip(rows[1]))
	if rows[1] == note {
		t.Errorf("the second legend row lost its colours: %q", rows[1])
	}
}
