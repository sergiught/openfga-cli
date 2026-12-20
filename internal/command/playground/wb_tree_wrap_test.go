package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// wrapTreeModel is a 60x12 Tests panel with one file named file and one
// passing result per name.
func wrapTreeModel(t *testing.T, file string, names ...string) Model {
	t.Helper()
	m := testsPanel(t)
	m = resizedTo(m, 60, 12)
	m.wb.files = []*modeltest.TestFile{{Path: file}}
	stem := modeltest.FileStem(file)
	m.wb.results = nil
	for _, n := range names {
		m.wb.results = append(m.wb.results, modeltest.TestResult{Name: stem + "/" + n, Passed: true})
	}
	m.wb.treeSel = 0
	return m
}

func treeBodyRows(m Model) []string {
	w, h := m.contentSize()
	treeH, _ := m.wbLayout(h)
	return strings.Split(stripANSIView(m.wbTreeBody(w, h)), "\n")[:max(treeH, 1)]
}

// A wrapped test selected at the bottom of the tree shows every one of its rows.
func TestWorkbenchTreeKeepsWrappedSelectionInView(t *testing.T) {
	const tail = "ZZTAILMARK"
	long := "an-extremely-long-test-name-that-cannot-fit-the-pane-width-at-all-" + tail
	names := []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", long}
	m := wrapTreeModel(t, "/w/tests/a.test.yaml", names...)
	for i := 0; i < len(names); i++ {
		m.wb.treeSel = i + 1
		if m.wb.treeSel > len(names) {
			break
		}
		body := strings.Join(treeBodyRows(m), "\n")
		if m.wb.treeSel == len(names) && !strings.Contains(body, tail) {
			t.Fatalf("selected wrapped test lost its continuation row:\n%s", body)
		}
	}
	m.wb.treeSel = len(names)
	if body := strings.Join(treeBodyRows(m), "\n"); !strings.Contains(body, tail) {
		t.Fatalf("selected wrapped test lost its continuation row:\n%s", body)
	}
}
