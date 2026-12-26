package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The coverage of one file says which file it counted.
func TestCoverageOfOneFileNamesIt(t *testing.T) {
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m = ran(t, m, key("T"))
	m = feed(t, m, key("c"))
	out := seen(m)
	name := wbFileLabel(m.wb.workspace, m.wb.files[0])
	if !strings.Contains(out, "Coverage of "+name) {
		t.Fatalf("no heading for %s:\n%s", name, out)
	}

	narrow := ansi.Strip(renderCoverageOf(m.wb.coverage, strings.Repeat("long", 30)+".test.yaml", 30))
	head, _, _ := strings.Cut(narrow, "\n")
	if !strings.HasPrefix(head, "Coverage of long") || !strings.Contains(head, "…") || ansi.StringWidth(head) > 30 {
		t.Fatalf("heading not shortened to fit: %q", head)
	}

	// The whole suite keeps the plain heading.
	m = feed(t, m, key("c"))
	m = ran(t, m, key("t"))
	m = feed(t, m, key("c"))
	if out := seen(m); !strings.Contains(out, coverageHeading) || strings.Contains(out, "Coverage of") {
		t.Fatalf("whole run:\n%s", out)
	}
}
