package playground

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const passingTest = "tests:\n  - name: added\n    check:\n      - user: user:anne\n        object: document:1\n        assertions: {viewer: false}\n"

// ran sends msg and lands the run it starts.
func ran(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	tm, cmd := m.Update(msg)
	m = tm.(Model)
	if !m.wb.running || cmd == nil {
		t.Fatalf("%v should start a run", msg)
	}
	done, ok := runSuiteCmd(m.ctx, m.wb.workspace, m.testModel(), "", m.wb.runGen)().(testsRanMsg)
	if !ok {
		t.Fatal("want testsRanMsg")
	}
	tm, _ = m.Update(done)
	return tm.(Model)
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunRereadsTheFiles(t *testing.T) {
	root := copyDocsWorkspace(t)
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	m = ran(t, m, key("t"))
	files, total := len(m.wb.files), len(m.wb.results)
	broken := m.wb.files[0].Path
	good, err := os.ReadFile(broken)
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, broken, "tests: [\n")
	added := filepath.Join(filepath.Dir(broken), "zz.test.yaml")
	writeFile(t, added, passingTest)
	m = ran(t, m, key("t"))
	if len(m.wb.files) != files+1 {
		t.Fatalf("files = %d, want the added one too", len(m.wb.files))
	}
	var failed, passed int
	for _, r := range m.wb.results {
		if r.Passed {
			passed++
		} else {
			failed++
			if !strings.Contains(r.Error, "yaml:") {
				t.Fatalf("error = %q, want the parser's sentence", r.Error)
			}
		}
	}
	if failed != 1 || passed == 0 {
		t.Fatalf("passed %d failed %d, want the broken file red and the others run", passed, failed)
	}

	writeFile(t, broken, string(good))
	if err := os.Remove(added); err != nil {
		t.Fatal(err)
	}
	m = ran(t, m, key("t"))
	if len(m.wb.files) != files || len(m.wb.results) != total || strings.Contains(seen(m), "zz.test.yaml") {
		t.Fatalf("a fixed file should go green and a removed one go away: %+v", m.wb.results)
	}
	for _, r := range m.wb.results {
		if !r.Passed {
			t.Fatalf("still failing: %+v", r)
		}
	}
}

func TestDeleteWorksBesideABrokenFile(t *testing.T) {
	root := copyDocsWorkspace(t)
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	first := m.wb.files[0].Path
	other := filepath.Join(filepath.Dir(first), "zz.test.yaml")
	writeFile(t, other, "tests: [\n")
	m = ran(t, m, key("t"))

	tm, _ := m.Update(key("d"))
	m = tm.(Model)
	if m.confirm == nil {
		t.Fatal("d should ask")
	}
	m.confirm.run(&m)
	m.confirm = nil
	done := runSuiteCmd(m.ctx, m.wb.workspace, m.testModel(), "", m.wb.runGen)()
	m = feed(t, m, done)
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("file not deleted")
	}
	for _, tf := range m.wb.files {
		if tf.Path == first {
			t.Fatal("deleted file still listed")
		}
	}
	if !strings.Contains(seen(m), "zz.test.yaml") {
		t.Fatal("broken file should stay listed")
	}
}

func TestSandboxTestsRunWithTheEditedModel(t *testing.T) {
	ws, err := modeltest.LoadWorkspace(copyDocsWorkspace(t))
	if err != nil {
		t.Fatal(err)
	}
	m, _, _ := newTestSandbox(t)
	m = sized(t, m, 150, 42)
	m.sandboxWorkspaces = map[string]*modeltest.Workspace{"docs": ws}
	m.selectStore(openfga.Store{ID: "s1", Name: "docs"})
	m.section, m.focus = secTestResults, shell.FocusPanel

	// The model as edited and applied: nobody is a viewer by owning.
	m.modelDSL = "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define owner: [user]\n    define viewer: [user]\n"
	m = ran(t, m, key("t"))
	if len(m.wb.results) != 2 || m.wb.results[0].Passed == m.wb.results[1].Passed {
		t.Fatalf("the owner test should fail under the edited model, the other pass: %+v", m.wb.results)
	}
	if !strings.Contains(seen(m), "with the open store's model") {
		t.Fatalf("the section should say which model:\n%s", seen(m))
	}

	m.profile = "other"
	m.sandboxWorkspaces = nil
	m.profile, m.ephemeralProfile = "seeded", "seeded"
	m = ran(t, m, key("t"))
	if !m.wb.results[0].Passed || !m.wb.results[1].Passed || !strings.Contains(seen(m), "with the model the files name") {
		t.Fatalf("a seeded run keeps the files' model:\n%s", seen(m))
	}
}
