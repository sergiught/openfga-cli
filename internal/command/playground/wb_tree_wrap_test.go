package playground

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/modeltest"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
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

// A long file name wraps under the name, every row maps to the file's node, and
// the body never outgrows the tree height.
func TestWorkbenchTreeWrapsLongFileName(t *testing.T) {
	file := "/w/tests/" + strings.Repeat("longfilename-", 6) + "x.test.yaml"
	m := wrapTreeModel(t, file, "t1", "t2")
	w, h := m.contentSize()
	treeH, _ := m.wbLayout(h)
	lines, _, nodeIdx := m.wbTreeRowNodes()

	first := -1
	for i, l := range lines {
		if strings.Contains(stripANSIView(l), "longfilename-") {
			first = i
			break
		}
	}
	if first < 0 || first+1 >= len(lines) || nodeIdx[first+1] != nodeIdx[first] {
		t.Fatalf("file name did not wrap onto a second row of the same node:\n%s", stripANSIView(strings.Join(lines, "\n")))
	}
	p0, p1 := stripANSIView(lines[first]), stripANSIView(lines[first+1])
	col0 := lipgloss.Width(p0[:strings.Index(p0, "longfilename-")])
	col1 := lipgloss.Width(p1[:strings.Index(p1, "longfilename-")])
	if col1 != col0 {
		t.Errorf("continuation starts at column %d, want %d (under the name):\n%s\n%s", col1, col0, p0, p1)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("row wider than the %d-column pane: %q", w, stripANSIView(l))
		}
	}

	// The row below the wrapped file is the first test, and a click there selects it.
	rowsOfFile := 0
	for _, n := range nodeIdx {
		if n == 0 {
			rowsOfFile++
		}
	}
	below := first + rowsOfFile
	if below >= treeH {
		t.Fatalf("test setup: row %d is below the %d-row tree", below, treeH)
	}
	_, regions := hit.Scan(m.wbTreeBody(w, h), "", nil)
	if got, ok := regions.Press(0, below); !ok || got.ID != "do:node:1" {
		t.Errorf("row %d = %q, %v; want node 1 (the first test)", below, got.ID, ok)
	}
	if rows := treeBodyRows(m); len(rows) > treeH {
		t.Errorf("tree body has %d rows, taller than treeH %d", len(rows), treeH)
	}
	if body := m.wbTreeBody(w, h); strings.Count(body, "\n")+1 > h {
		t.Errorf("tree body %d rows exceeds pane height %d", strings.Count(body, "\n")+1, h)
	}
}
