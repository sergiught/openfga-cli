package playground

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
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

// Results of an edited model stay so when the open model no longer loads.
func TestTheNoteDoesNotClaimAModelThatIsNotLoaded(t *testing.T) {
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m.ephemeralProfile, m.profile = "seeded", "seeded"
	m.wb.ranModel = "model\n  schema 1.1\ntype user\n"
	m.modelDSL = m.wb.ranModel
	m.wb.results = failingTestResults()
	m.modelDSL = "" // the model did not load again
	if note := m.testModelNote(); strings.Contains(note, "open store's model") {
		t.Fatalf("modelDSL %q, note %q", m.modelDSL, note)
	}
}

// Outside the sandbox the tests run with the files' model, so a new test file
// is written for that one, whatever is open.
func TestNewTestFollowsTheModelTheRunUses(t *testing.T) {
	root := copyDocsWorkspace(t)
	writeFile(t, filepath.Join(root, "model.fga"), "model\n  schema 1.1\ntype user\ntype folder\n  relations\n    define keeper: [user]\n")
	writeFile(t, filepath.Join(root, "openfga.test.yaml"), "model: model.fga\ntest_files:\n  - tests/**/*.test.yaml\n")
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	m.graph = *dslGraph(t, "type report\n  relations\n    define reader: [user]\n")
	t.Setenv("EDITOR", "true")

	m = feed(t, m, key("a"))
	m.wb.newPromptInput = "mine"
	m.submitWorkbenchNewPrompt()
	body, err := os.ReadFile(filepath.Join(root, "tests", "mine.test.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "keeper: true") || strings.Contains(string(body), "report") {
		t.Fatalf("template is not for the files' model:\n%s", body)
	}
}

// The reply to a write loads the version it made, so a model picked meanwhile
// would be dropped: the picker says so instead.
func TestAModelPickedWhileOneIsWrittenIsAnswered(t *testing.T) {
	m := sized(t, newTestModel().(Model), 150, 42)
	m.section, m.modelPicking = secModel, true
	m.models = []openfga.AuthorizationModel{{ID: "01JOLDOLDOLDOLDOLDOLDOLDOL"}}
	m.populateModels()
	m.modelApplying = true
	gen := m.modelGen

	nm, _ := m.Update(key("enter"))
	m = nm.(Model)
	if m.modelGen != gen || !m.modelPicking {
		t.Fatalf("a load was started (gen %d → %d, picking %v)", gen, m.modelGen, m.modelPicking)
	}
	if out := strings.Join(strings.Fields(seen(m)), " "); !strings.Contains(out, "Pick it again once") {
		t.Fatalf("nothing says why:\n%s", seen(m))
	}
}
