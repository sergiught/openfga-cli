package playground

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// TestGraphViewFitsPane renders every bundled sample model in the model
// section at main-pane widths 44-160 and requires every visible graph line
// (pinned legend and viewport rows) to fit the pane, and the frame to too.
func TestGraphViewFitsPane(t *testing.T) {
	graphs := map[string]fga.Graph{"sample": sampleGraph(), "large": largeGraph()}
	files, err := filepath.Glob("../../fga/testdata/*.fga")
	if err != nil {
		t.Fatal(err)
	}
	samples, err := filepath.Glob("../../sandbox/samples/*/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, samples...)
	if len(files) == 0 {
		t.Fatal("no sample models found")
	}
	for _, f := range files {
		dsl, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := transformer.TransformDSLToJSON(string(dsl))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var model openfga.AuthorizationModel
		if err := json.Unmarshal([]byte(raw), &model); err != nil {
			t.Fatal(err)
		}
		graphs[filepath.Base(filepath.Dir(f))+"/"+filepath.Base(f)] = fga.ParseModel(&model)
	}
	for name, g := range graphs {
		for _, variant := range []string{"base", "pan", "weighted", "panall"} {
			for _, w := range []int{44, 60, 80, 120, 160} {
				t.Run(fmt.Sprintf("%s/%s/%d", name, variant, w), func(t *testing.T) {
					t.Parallel()
					m := newTestModel()
					m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 45})
					m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: g})
					m, _ = m.Update(key("3"))
					switch variant {
					case "base":
					case "pan":
						m, _ = m.Update(key("enter"))
						for range 80 {
							m, _ = m.Update(key("right"))
						}
					case "weighted":
						m, _ = m.Update(key("enter"))
						m, _ = m.Update(key("v"))
					case "panall":
						m, _ = m.Update(key("enter"))
						m, _ = m.Update(key("E"))
						for range 20 {
							m, _ = m.Update(key("right"))
						}
					}
					mm := m.(Model)
					pw, _ := mm.contentSize()
					check := func(what, s string) {
						for i, l := range strings.Split(s, "\n") {
							if got := ansi.StringWidth(l); got > pw {
								t.Errorf("%s w=%d %s line %d is %d cells, pane %d: %q", name+"/"+variant, w, what, i, got, pw, ansi.Strip(l))
								return
							}
						}
					}
					check("header", mm.graphHeader)
					check("viewport", mm.graphVP.View())
					for i, l := range strings.Split(mm.viewString(), "\n") {
						if got := ansi.StringWidth(l); got != w {
							t.Errorf("%s w=%d frame row %d is %d cells", name+"/"+variant, w, i, got)
							break
						}
					}
				})
			}
		}
	}
}

func TestGraphAnimFitsPane(t *testing.T) {
	prev := motion.Enable(true)
	defer motion.Enable(prev)
	for _, w := range []int{80, 120, 150, 160} {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 45})
		m, _ = m.Update(key("3"))
		m, _ = m.Update(modelLoadedMsg{modelID: "m2", graph: stressGraph(t)})
		mm := m.(Model)
		pw, _ := mm.contentSize()
		for _, l := range strings.Split(mm.graphVP.View(), "\n") {
			if got := ansi.StringWidth(l); got > pw {
				t.Errorf("w=%d viewport line %d > pane %d: %q", w, got, pw, ansi.Strip(l))
				break
			}
		}
		for i, l := range strings.Split(mm.viewString(), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("w=%d frame row %d is %d", w, i, got)
				break
			}
		}
	}
}
