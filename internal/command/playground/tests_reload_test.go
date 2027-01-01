package playground

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const passingTest = "tests:\n  - name: added\n    check:\n      - user: user:anne\n        object: document:1\n        assertions: {viewer: false}\n"

// landed runs cmd, unpacking batches, and returns the run it carried.
func landed(cmd tea.Cmd) (testsRanMsg, bool) {
	if cmd == nil || isTimer(cmd) {
		return testsRanMsg{}, false
	}
	switch msg := cmd().(type) {
	case testsRanMsg:
		return msg, true
	case tea.BatchMsg:
		for _, c := range msg {
			if done, ok := landed(c); ok {
				return done, true
			}
		}
	}
	return testsRanMsg{}, false
}

// ran sends msg and lands the run it starts.
func ran(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	tm, cmd := m.Update(msg)
	done, ok := landed(cmd)
	if !ok {
		t.Fatalf("%v should start a run", msg)
	}
	tm, _ = tm.(Model).Update(done)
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
	if !m.wb.results[0].Passed || !m.wb.results[1].Passed || !strings.Contains(seen(m), "Model: the one each test file names") {
		t.Fatalf("a seeded run keeps the files' model:\n%s", seen(m))
	}
}

func TestNewTestStartsFromTheModel(t *testing.T) {
	root := copyDocsWorkspace(t)
	writeFile(t, filepath.Join(root, "model.fga"), "model\n  schema 1.1\ntype user\ntype folder\n  relations\n    define keeper: [user]\n")
	writeFile(t, filepath.Join(root, "openfga.test.yaml"), "model: model.fga\ntest_files:\n  - tests/**/*.test.yaml\n")
	if err := os.RemoveAll(filepath.Join(root, "tests")); err != nil {
		t.Fatal(err)
	}
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	m.graph = *dslGraph(t, "type folder\n  relations\n    define keeper: [user]\n")
	t.Setenv("EDITOR", "true")

	m = feed(t, m, key("a"))
	m.wb.newPromptInput = "mine"
	tm, cmd := m.submitWorkbenchNewPrompt()
	m = tm.(Model)
	path := filepath.Join(root, "tests", "mine.test.yaml")
	body, err := os.ReadFile(path)
	if err != nil || cmd == nil {
		t.Fatalf("no new file: %v", err)
	}
	for _, want := range []string{"name: my-test", "user: user:anne", "object: folder:1", "keeper: true"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("template lacks %q:\n%s", want, body)
		}
	}
	m = ran(t, m, testFileEditedMsg{path: path, created: true})
	if _, name := m.selectedTest(); name != "mine/my-test" || len(m.wb.results) != 1 || !m.wb.results[0].Passed {
		t.Fatalf("selected %q, results %+v", name, m.wb.results)
	}
}

func TestAFailedTestSaysWhy(t *testing.T) {
	root := copyDocsWorkspace(t)
	writeFile(t, filepath.Join(root, "tests", "documents.test.yaml"), "tests:\n  - name: wrong\n    tuples:\n      - {user: user:anne, relation: owner, object: document:1}\n    check:\n      - user: user:anne\n        object: document:1\n        assertions: {viewer: false}\n")
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	m = ran(t, m, key("t"))
	m = feed(t, m, key("down"))
	panel := testsSidePanel(m, 36, 40)
	body := ansi.Strip(panel.Body)
	said := strings.Index(body, "expected denied, got allowed")
	if said < 0 || strings.Index(body, "viewer [") < said {
		t.Fatalf("the answer should come above its reason:\n%s", body)
	}
	for _, line := range strings.Split(body, "\n") {
		if lipgloss.Width(line) > 36 {
			t.Errorf("line wider than the panel: %q", line)
		}
	}
}

func TestAReasonWrapsUnderItsBranch(t *testing.T) {
	got := ansi.Strip(hangTree("├─ one two three four five six seven\n└─ last", 16))
	want := "├─ one two three\n│  four five six\n│  seven\n└─ last"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestAPassedTestSaysWhatItChecked(t *testing.T) {
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m = ran(t, m, key("t"))
	m = feed(t, m, key("down"))
	body := ansi.Strip(testsSidePanel(m, 60, 40).Body)
	for _, want := range []string{"passed", "user:anne owner document:1: allowed", "user:anne viewer document:1: allowed"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q:\n%s", want, body)
		}
	}
}

// A playground started by "model test --playground" has results but no
// coverage yet.
func TestCheckFromATestAfterPlaygroundStart(t *testing.T) {
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m.wb.results = []modeltest.TestResult{{Name: "documents/owner-is-viewer", File: "tests/documents.test.yaml", Passed: true}}
	m = ran(t, m, key("c"))
	if !m.coverageShown() {
		t.Fatalf("c should show the coverage:\n%s", seen(m))
	}
}

// clickRuns clicks on text and returns the run the click started.
func clickRuns(t *testing.T, m Model, text string) (Model, testsRanMsg) {
	t.Helper()
	x, y := screenAt(t, m, text)
	for _, msg := range []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}} {
		tm, cmd := m.Update(msg)
		m = tm.(Model)
		if done, ok := landed(cmd); ok {
			return m, done
		}
	}
	t.Fatalf("a click on %q should start a run", text)
	return m, testsRanMsg{}
}

func TestUntriedTestsOpenOnClick(t *testing.T) {
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m.section, m.focus = secTestResults, shell.FocusPanel
	m, done := clickRuns(t, m, "stranger-denied")
	m = feed(t, m, done)
	if _, name := m.selectedTest(); name != "documents/stranger-denied" || !m.wb.verbose {
		t.Fatalf("selected %q, verbose %v:\n%s", name, m.wb.verbose, seen(m))
	}
}

func TestEditorNoticeNamesVim(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "vim"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m.section, m.focus = secTestResults, shell.FocusPanel
	m = feed(t, m, key("e"))
	if !strings.Contains(seen(m), "Opening vim, :q to come back") {
		t.Fatalf("no way out said:\n%s", seen(m))
	}
	if _, cmd := m.Update(key("e")); cmd != nil {
		t.Fatal("a second e should not open a second editor")
	}
	if _, cmd := m.Update(openEditorMsg{run: func() tea.Msg { return nil }, gen: m.wb.editorGen}); cmd == nil {
		t.Fatal("the editor should open after the notice")
	}
}

func TestRunAllIsTheMainButton(t *testing.T) {
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	mains := func(m Model) (keys []string) {
		for _, a := range testActions() {
			if a.at == inTitle && a.main && a.when(m) {
				keys = append(keys, a.key)
			}
		}
		return keys
	}
	if got := mains(m); !slices.Equal(got, []string{"t"}) {
		t.Fatalf("with files the main button is %v", got)
	}
	m.wb.files = nil
	if got := mains(m); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("without files the main button is %v", got)
	}
}

func TestCoverageUsesWords(t *testing.T) {
	cov := &modeltest.Coverage{
		Types: []modeltest.TypeCov{{Type: "document", Total: 7, Relations: []modeltest.RelCov{{
			Relation: "viewer", Total: 6,
			Missed: []string{"direct:user", "direct:organization", "wildcard:user", "computed:owner", "ttu:parent/viewer", "but-not:banned", "condition:fresh=false"},
		}}}},
		Total:       6,
		Unreachable: []string{"document#ghost"},
	}
	got := strings.Join(strings.Fields(ansi.Strip(renderWorkbenchCoverage(cov, 400))), " ")
	for _, want := range []string{
		"Ways to get access that the tests tried",
		"not tried: given to a user, given to an organization, given to every user, through owner, through viewer from parent, taken away by banned, condition fresh not met",
		"no way to get: document#ghost",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

// Results stay on screen across a change of model or store, so they must not be
// taken for the model that is open now.
func TestResultsAreNotTakenForAnotherModel(t *testing.T) {
	ws, err := modeltest.LoadWorkspace(copyDocsWorkspace(t))
	if err != nil {
		t.Fatal(err)
	}
	m, _, _ := newTestSandbox(t)
	m = sized(t, m, 150, 42)
	m.sandboxWorkspaces = map[string]*modeltest.Workspace{"docs": ws}
	m.selectStore(openfga.Store{ID: "s1", Name: "docs"})
	m.section, m.focus = secTestResults, shell.FocusPanel
	model := "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define owner: [user]\n    define viewer: owner\n"
	m.modelDSL = model
	m = ran(t, m, key("t"))

	// A run still going when the store changes must not write its results.
	late, cmd := m.Update(key("t"))
	m = late.(Model)
	done, ok := landed(cmd)
	if !ok {
		t.Fatal("t should start a run")
	}
	m.selectStore(openfga.Store{ID: "s2", Name: "other"})
	next, _ := m.Update(done)
	if m = next.(Model); len(m.wb.results) != 0 {
		t.Fatal("the late run wrote over the new store")
	}
	m.selectStore(openfga.Store{ID: "s1", Name: "docs"})
	m.section, m.focus, m.modelDSL = secTestResults, shell.FocusPanel, model
	m = ran(t, m, key("t"))

	m.modelDSL = strings.Replace(model, "viewer: owner", "viewer: [user]", 1)
	if view := seen(m); !strings.Contains(view, "with another model, t runs them again") || strings.Contains(view, "open store's model") {
		t.Fatalf("results of the model before should say so:\n%s", view)
	}

	// At 40 columns the key and what it does are still both there.
	narrow := sized(t, m, 40, 30)
	narrow.panelFocus = false
	if view := strings.Join(strings.Fields(seen(narrow)), " "); !strings.Contains(view, "with another model, t runs them") || !strings.Contains(view, "again") {
		t.Fatalf("the note is cut at 40 columns:\n%s", seen(narrow))
	}

	m.selectStore(openfga.Store{ID: "s2", Name: "other"})
	m.selectStore(openfga.Store{ID: "s1", Name: "docs"})
	if len(m.wb.results) != 0 || m.wb.savedPath != "" || m.wb.selectPath != "" {
		t.Fatalf("another store's results stayed: %+v", m.wb.results)
	}
}

// The file "new test" writes has to pass as it is, whatever the first relation
// needs.
func TestTheNewTestFilePasses(t *testing.T) {
	const cond = "condition c(x: int) {\n  x > 0\n}\n"
	for name, tc := range map[string]struct{ types, want string }{
		"and":           {"type doc\n  relations\n    define a: [user] and b\n    define b: [user]\n", "b: true"},
		"condition":     {"type doc\n  relations\n    define a: [user with c]\n" + cond, "a: false"},
		"both kinds":    {"type doc\n  relations\n    define a: [user, user with c]\n" + cond, "a: true"},
		"computed only": {"type doc\n  relations\n    define a: b\n    define b: [user]\n", "b: true"},
		"wildcard":      {"type doc\n  relations\n    define a: [user:*]\n", "a: false"},
		"userset":       {"type doc\n  relations\n    define a: [team#member]\ntype team\n  relations\n    define member: [user]\n", "member: true"},
		"but not":       {"type doc\n  relations\n    define a: [user] but not b\n    define b: [user]\n", "a: true"},
		"or":            {"type doc\n  relations\n    define a: [user] or b\n    define b: [user]\n", "a: true"},
	} {
		t.Run(name, func(t *testing.T) {
			body := newTestFile(*dslGraph(t, tc.types))
			if !strings.Contains(body, tc.want) {
				t.Errorf("want %q in:\n%s", tc.want, body)
			}
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "ofga.yaml"), "version: 1\nmodel: model.fga\ntests:\n  - new.test.yaml\n")
			writeFile(t, filepath.Join(root, "model.fga"), "model\n  schema 1.1\ntype user\n"+tc.types)
			writeFile(t, filepath.Join(root, "new.test.yaml"), body)
			ws, err := modeltest.LoadWorkspace(root)
			if err != nil {
				t.Fatal(err)
			}
			done := runSuiteCmd(t.Context(), ws, "", "", 0)().(testsRanMsg)
			if done.err != nil {
				t.Fatal(done.err)
			}
			if r := done.results.Tests; len(r) != 1 || !r[0].Passed {
				t.Fatalf("does not pass: %+v\n%s", r, body)
			}
		})
	}
}

// A click on a test that has not run costs its own file's tests, not all.
func TestAClickRunsOnlyThatFile(t *testing.T) {
	root := copyDocsWorkspace(t)
	writeFile(t, filepath.Join(root, "tests", "more.test.yaml"), passingTest)
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	m.section, m.focus = secTestResults, shell.FocusPanel
	_, done := clickRuns(t, m, "stranger-denied")
	if r := done.results.Tests; done.err != nil || len(r) != 2 {
		t.Fatalf("want the two tests of documents, got %v %+v", done.err, r)
	}
}

// The test that was clicked is remembered by its name, and forgotten when the
// run fails.
func TestTheClickedTestIsFollowedByName(t *testing.T) {
	root := copyDocsWorkspace(t)
	m := sized(t, seedWorkbenchModel(t, root), 150, 42)
	m.section, m.focus = secTestResults, shell.FocusPanel
	clicked, done := clickRuns(t, m, "stranger-denied")

	failed := done
	failed.err = errors.New("no engine")
	if got := feed(t, clicked, failed); got.wb.selectPath != "" || got.wb.explainSelected {
		t.Fatalf("a failed run keeps the click: %q", got.wb.selectPath)
	}

	// The file gains a test above the clicked one before the run reads it.
	path := filepath.Join(root, "tests", "documents.test.yaml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.Replace(string(body), "tests:\n", "tests:\n  - name: newcomer\n    check:\n      - user: user:anne\n        object: document:1\n        assertions: {viewer: false}\n", 1))
	clicked, done = clickRuns(t, m, "stranger-denied")
	got := feed(t, clicked, done)
	if _, name := got.selectedTest(); name != "documents/stranger-denied" {
		t.Fatalf("selected %q", name)
	}
}

// While the way out of the editor is on screen, its file cannot be deleted, and
// a change of store calls the editor off.
func TestAPendingEditorIsGuarded(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "vim"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m.section, m.focus = secTestResults, shell.FocusPanel
	m = feed(t, m, key("e"))
	if got := feed(t, m, key("d")); got.confirm != nil {
		t.Fatal("d should wait for the editor")
	}
	pending := openEditorMsg{run: func() tea.Msg { return nil }, gen: m.wb.editorGen}
	m.selectStore(openfga.Store{ID: "s2", Name: "other"})
	if _, cmd := m.Update(pending); cmd != nil || m.wb.editorOpening {
		t.Fatal("the editor of the store before should not open")
	}
}

// Only the tally says how well a relation is covered; the ways not tried are
// read beside it, not warned about.
func TestCoverageWaysNotTriedAreMuted(t *testing.T) {
	cov := &modeltest.Coverage{Types: []modeltest.TypeCov{{Type: "document", Total: 1, Relations: []modeltest.RelCov{{
		Relation: "viewer", Total: 2, Covered: 1, Missed: []string{"direct:user"},
	}}}}, Total: 2, Covered: 1}
	got := renderWorkbenchCoverage(cov, 200)
	assert.Contains(t, got, style.Warn.Render("1/2"))
	assert.Contains(t, got, style.Subtitle.Render("not tried: given to a user"))
}
