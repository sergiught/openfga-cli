package playground

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/extedit"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// wbNodeKind distinguishes the two selectable row kinds in the Tests
// navigator tree: a test file, or one of its tests nested under it.
type wbNodeKind int

const (
	wbNodeFile wbNodeKind = iota
	wbNodeTest
)

// wbNode is a single visible, selectable row in the navigator tree.
// fileIdx indexes m.wb.files; for a test node, testIdx indexes that file's
// results (wbFileTests order).
type wbNode struct {
	kind    wbNodeKind
	fileIdx int
	testIdx int
}

// wbVisibleNodes flattens the navigator tree into the ordered list of
// selectable rows: each test file, followed (when not collapsed) by its
// tests. The tests-dir header rendered above is a non-selectable label and is
// not represented here. m.wb.treeSel indexes into this list.
func (m Model) wbVisibleNodes() []wbNode {
	return m.wbVisibleNodesIdx(m.wbResultsByStem())
}

// wbVisibleNodesIdx is wbVisibleNodes for a caller that already built a
// wbResultsByStem index (the hot render path — see wbTreeBody), so walking the
// tree looks up each file's tests in O(1) instead of every node independently
// rescanning all of m.wb.results.
func (m Model) wbVisibleNodesIdx(byStem map[string][]modeltest.TestResult) []wbNode {
	var nodes []wbNode
	for fi, tf := range m.wb.files {
		nodes = append(nodes, wbNode{kind: wbNodeFile, fileIdx: fi})
		if m.wb.collapsed[tf.Path] {
			continue
		}
		for ti := range wbFileTestsIdx(byStem, m.wb.workspace, tf) {
			nodes = append(nodes, wbNode{kind: wbNodeTest, fileIdx: fi, testIdx: ti})
		}
	}
	return nodes
}

// clampWbTreeSel keeps m.wb.treeSel within the visible-node list's bounds.
func (m *Model) clampWbTreeSel() {
	n := len(m.wbVisibleNodes())
	if n == 0 {
		m.wb.treeSel = 0
		return
	}
	if m.wb.treeSel < 0 {
		m.wb.treeSel = 0
	}
	if m.wb.treeSel >= n {
		m.wb.treeSel = n - 1
	}
}

// wbSelectedNode returns the currently selected tree node, or false when the
// tree is empty / the cursor is out of range.
func (m Model) wbSelectedNode() (wbNode, bool) {
	nodes := m.wbVisibleNodes()
	if m.wb.treeSel < 0 || m.wb.treeSel >= len(nodes) {
		return wbNode{}, false
	}
	return nodes[m.wb.treeSel], true
}

// wbSelectedFile returns the test file the selected node belongs to — the file
// itself for a file node, or the owning file for a test node — with its index
// into m.wb.files. Used by T (run file), e (edit) and d (delete), which all
// operate on a whole file regardless of which row within it is selected.
func (m Model) wbSelectedFile() (*modeltest.TestFile, int, bool) {
	node, ok := m.wbSelectedNode()
	if !ok || node.fileIdx < 0 || node.fileIdx >= len(m.wb.files) {
		return nil, 0, false
	}
	return m.wb.files[node.fileIdx], node.fileIdx, true
}

// wbToggleCollapse flips whether path's tests are hidden, lazily initialising
// the map. Files are expanded by default (absent key == not collapsed).
func (m *Model) wbToggleCollapse(path string) {
	if m.wb.collapsed == nil {
		m.wb.collapsed = map[string]bool{}
	}
	m.wb.collapsed[path] = !m.wb.collapsed[path]
}

// wbNodeForTest returns the visible-node index of the test whose result name
// is resultName, or 0 (the first node) when no such visible test exists.
func (m Model) wbNodeForTest(resultName string) int {
	byStem := m.wbResultsByStem()
	for i, n := range m.wbVisibleNodesIdx(byStem) {
		if n.kind != wbNodeTest {
			continue
		}
		tests := wbFileTestsIdx(byStem, m.wb.workspace, m.wb.files[n.fileIdx])
		if n.testIdx < len(tests) && tests[n.testIdx].Name == resultName {
			return i
		}
	}
	return 0
}

// wbFileStem derives a test file's logical identity — the part of a result's
// "<stem>/<test-name>" Name that names the file — from ws, not from tf.Path
// alone: modeltest.Workspace.TestFileID gives the stable workspace-relative
// identifier (which may itself contain "/" for a nested test file) that
// modeltest.Run's TestResult.Name is built from. Falls back to the bare
// basename stem when ws is nil (e.g. a file referenced before any workspace
// has loaded), which can't disagree with TestFileID for a root-level file.
func wbFileStem(ws *modeltest.Workspace, tf *modeltest.TestFile) string {
	if ws != nil {
		return ws.TestFileID(tf)
	}
	return modeltest.FileStem(tf.Path)
}

func wbFileLabel(ws *modeltest.Workspace, tf *modeltest.TestFile) string {
	if ws == nil {
		return filepath.Base(tf.Path)
	}
	rel, err := filepath.Rel(ws.Root, tf.Path)
	if err != nil {
		return filepath.Base(tf.Path)
	}
	label := filepath.ToSlash(rel)
	return strings.TrimPrefix(label, strings.TrimSuffix(filepath.ToSlash(wbTestsDir(ws)), "/")+"/")
}

// wbResultsByStem groups results by their owning file in one linear pass.
// Source paths are authoritative; the name-prefix fallback supports stale or
// synthetic results that predate source-aware model-test output.
func (m Model) wbResultsByStem() map[string][]modeltest.TestResult {
	if m.drawnResults != nil {
		return m.drawnResults
	}
	if m.testsTree != nil {
		m.testsTree.indexed++
	}
	stems := make(map[string]bool, len(m.wb.files))
	sourceToStem := make(map[string]string, len(m.wb.files)*2)
	for _, tf := range m.wb.files {
		stem := wbFileStem(m.wb.workspace, tf)
		stems[stem] = true
		sourceToStem[filepath.ToSlash(tf.Path)] = stem
		if m.wb.workspace != nil {
			if rel, err := filepath.Rel(m.wb.workspace.Root, tf.Path); err == nil {
				sourceToStem[filepath.ToSlash(rel)] = stem
			}
		}
	}
	byStem := make(map[string][]modeltest.TestResult, len(m.wb.files))
	for _, r := range m.wb.results {
		stem, ok := sourceToStem[filepath.ToSlash(r.File)]
		if !ok {
			stem = wbStemOfResultName(r.Name, stems)
		}
		byStem[stem] = append(byStem[stem], r)
	}
	// A run reports in its own order; the rows keep the file's, so they do not
	// jump under the cursor when the results arrive.
	for _, tf := range m.wb.files {
		stem := wbFileStem(m.wb.workspace, tf)
		pos := make(map[string]int, len(tf.Tests))
		for i, t := range tf.Tests {
			if _, dup := pos[stem+"/"+t.Name]; !dup {
				pos[stem+"/"+t.Name] = i
			}
		}
		rank := func(r modeltest.TestResult) int {
			if i, ok := pos[r.Name]; ok {
				return i
			}
			return len(pos) // unknown names (stale results) after the file's own
		}
		slices.SortStableFunc(byStem[stem], func(a, b modeltest.TestResult) int { return rank(a) - rank(b) })
	}
	return byStem
}

// wbStemOfResultName returns the file-stem prefix of a "<stem>/<test-name>"
// result name, matched against stems (the workspace's known file stems)
// rather than guessed from slash position. Falls back to the segment before
// the first "/" for a result whose file no longer matches any known stem
// (e.g. stale results from a file since renamed or removed), so it still
// buckets somewhere instead of being silently dropped.
func wbStemOfResultName(name string, stems map[string]bool) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '/' && stems[name[:i]] {
			return name[:i]
		}
	}
	if i := strings.IndexByte(name, '/'); i >= 0 {
		return name[:i]
	}
	return name
}

// wbFileTestsIdx is wbFileTests for a caller that already built a
// wbResultsByStem index, an O(1) lookup instead of an O(len(results)) rescan.
func wbFileTestsIdx(byStem map[string][]modeltest.TestResult, ws *modeltest.Workspace, tf *modeltest.TestFile) []modeltest.TestResult {
	return byStem[wbFileStem(ws, tf)]
}

// wbFileTests returns tf's results from m.wb.results (those named
// "<tf's stem>/..."), in the order they appear in m.wb.results.
func (m Model) wbFileTests(tf *modeltest.TestFile) []modeltest.TestResult {
	return wbFileTestsIdx(m.wbResultsByStem(), m.wb.workspace, tf)
}

// After a run the results appear one at a time, testReveal apart, and all of
// them within testRevealMax. A result not yet shown counts nowhere.
const (
	testReveal    = 160 * time.Millisecond
	testRevealMax = 2 * time.Second
	testRevealID  = "tests"
)

func wbResultKey(r modeltest.TestResult) string { return r.File + "\x00" + r.Name }

// snapReveal takes what the reveal has reached, for everything drawn until the
// next call: the clock moves while a frame is drawn, so it is read only here.
func (m *Model) snapReveal() {
	total := len(m.wb.results)
	shown := int(math.Ceil(m.clock.Linear(testRevealID) * float64(total)))
	m.wb.unshown, m.wb.hidden = total-shown, nil
	if shown == total {
		return
	}
	m.wb.hidden = make(map[string]bool, total-shown)
	for _, r := range m.wb.results[shown:] {
		m.wb.hidden[wbResultKey(r)] = true
	}
}

// wbUnshown is how many results at the end of m.wb.results are not shown yet,
// and their wbResultKeys. With motion off there are none.
func (m Model) wbUnshown() (int, map[string]bool) {
	if !motion.Enabled() {
		return 0, nil
	}
	return m.wb.unshown, m.wb.hidden
}

// wbFileStatusFrom reports how many of tests passed and how many are shown,
// given an already-resolved test slice (e.g. from wbFileTestsIdx) so a caller
// walking every file in a loop doesn't rebuild the results index per file.
func wbFileStatusFrom(tests []modeltest.TestResult, hidden map[string]bool) (pass, shown int) {
	for _, r := range tests {
		if hidden[wbResultKey(r)] {
			continue
		}
		shown++
		if r.Passed {
			pass++
		}
	}
	return pass, shown
}

// wbFileStatus reports how many of tf's tests passed and how many are shown of
// the last run. Both are 0 when the file hasn't been run yet.
func (m Model) wbFileStatus(tf *modeltest.TestFile) (pass, shown int) {
	_, hidden := m.wbUnshown()
	return wbFileStatusFrom(m.wbFileTests(tf), hidden)
}

// runSuite starts a hermetic run — a fresh embedded engine each time, never
// the seeded/live server this playground session is otherwise connected to
// (see runSuiteCmd) — filtered by filter (modeltest.Options.Run): "" runs the
// whole workspace, "<file stem>/*" runs a single file. No-ops when there's no
// workspace loaded, or a run is already in flight.
func (m *Model) runSuite(filter string) (tea.Model, tea.Cmd) {
	if m.wb.workspace == nil {
		return *m, nil
	}
	if m.wb.running {
		return *m, nil
	}
	m.wb.running = true
	m.wb.runGen++
	m.beginLoad()
	m.status = "running tests…"
	return *m, runSuiteCmd(m.ctx, m.wb.workspace, m.testModel(), filter, m.wb.runGen)
}

// filteredFile is the label of the test file a run with filter was for, or ""
// for a run of the whole suite.
func filteredFile(ws *modeltest.Workspace, files []*modeltest.TestFile, filter string) string {
	for _, tf := range files {
		if filter == wbFileStem(ws, tf)+"/**" {
			return wbFileLabel(ws, tf)
		}
	}
	return ""
}

// templateGraph is the model a new test file is written for: the one its run
// will use. A files' model that can't be read gives the template for none.
func (m Model) templateGraph() fga.Graph {
	if m.testModel() != "" {
		return m.graph
	}
	lm, err := m.wb.workspace.DefaultModel()
	if err != nil {
		return fga.Graph{}
	}
	return fga.ParseModel(lm.SDK)
}

// testModel is the DSL of the model the tests run with, or "" for the model the
// files name. In the sandbox it is the open store's, so that the tests answer
// for the model as it was edited; each test still has its own tuples.
func (m Model) testModel() string {
	if m.sandboxWorkspaces == nil || m.profile != m.ephemeralProfile {
		return ""
	}
	return m.modelDSL
}

// filesModelNote is the note for a run with the models of the test files.
const filesModelNote = "Model: the one each test file names"

// testModelNote says which model the results on screen, or the next run, are
// for. It is "" where there is no other model to take them for.
func (m Model) testModelNote() string {
	if m.ephemeralProfile == "" || m.profile != m.ephemeralProfile {
		return ""
	}
	open := m.testModel()
	ran := open
	if len(m.wb.results) > 0 {
		ran = m.wb.ranModel
	}
	// Before a run nothing stands beside it, so it is a sentence.
	if len(m.wb.results) == 0 {
		if ran == "" {
			return filesModelNote
		}
		return "Tests run with the open store's model."
	}
	switch {
	case ran == "":
		return filesModelNote
	case open != "" && ran != open:
		return "with another model, t runs them again"
	}
	if open == "" {
		// The open model is gone, so it can't be named for these results.
		return "with the model loaded when they ran"
	}
	return "with the open store's model"
}

// rerunSuite runs the whole suite after its files changed. A run in flight read
// the old files, so it is superseded rather than waited for.
func (m *Model) rerunSuite() tea.Cmd {
	m.wb.running = false
	_, cmd := m.runSuite("")
	return cmd
}

// wbToggle is wbStatus for a view toggle: each one replaces the last instead of
// stacking beside it.
func (m *Model) wbToggle(text string) tea.Cmd {
	m.status = text
	return m.toasts.PushKeyed("toggle", toast.Info, text)
}

// wbStatus sets the status line and raises a matching toast. The Tests section's
// footer renders no status text (sectionStatus returns "" there), so a dead-end
// path that only set m.status would leave the user with no visible feedback —
// every such path routes through here so the message actually surfaces.
func (m *Model) wbStatus(level toast.Level, text string) tea.Cmd {
	m.status = text
	return m.toasts.Push(level, text)
}

// toggleVerbose shows or hides the side panel of the Tests section, saying
// which in a toast (the Tests footer renders no status text). Shared by the "v"
// key and enter/space on a test node. The coverage has no panel, so with it
// shown this leaves it for the panel, whatever the setting was.
func (m *Model) toggleVerbose() tea.Cmd {
	if m.wb.showCoverage {
		m.wb.showCoverage, m.wb.verbose = false, true
		if m.splitNarrow() {
			m.openPanel()
		}
		return m.wbToggle("details shown (left coverage), v to hide")
	}
	m.wb.verbose = !m.wb.verbose
	if m.wb.verbose {
		return m.wbToggle("details shown, v to hide")
	}
	return m.wbToggle("details hidden")
}

// handleTestFileEdited resumes after the external editor exits: it surfaces any
// launch error, then re-runs the suite, which reads the files again, so the
// tree, results and coverage reflect the edit. An invalid file is warned about
// (savedFileNote) but not blocked: the edit is already on disk.
func (m *Model) handleTestFileEdited(msg testFileEditedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		// The Tests footer doesn't render status text, so surface the launch
		// failure as a toast or it would be invisible.
		return *m, m.wbStatus(toast.Error, "Could not run the editor: "+msg.err.Error())
	}
	m.wb.savedPath = msg.path
	if msg.created {
		m.wb.selectPath = msg.path
	}
	// runSuite overwrites m.status with a "running…" line, so set ours after it.
	cmd := m.rerunSuite()
	m.status = "saved " + filepath.Base(msg.path)
	return *m, cmd
}

// savedFileNote says how the file the editor saved turned out, once a run has
// read it.
func (m *Model) savedFileNote() tea.Cmd {
	path := m.wb.savedPath
	m.wb.savedPath = ""
	if path == "" {
		return nil
	}
	for _, tf := range m.wb.files {
		if tf.Path == path && tf.Err != nil {
			// A toast: the tally alone would not say the save was bad.
			return m.wbStatus(toast.Error, "saved with errors: "+safeText(tf.Err.Error()))
		}
	}
	if note := m.sandboxTestEditNote(); note != "" {
		return m.toasts.Push(toast.Info, "saved "+filepath.Base(path)+note)
	}
	return nil
}

// sandboxTestEditNote is the suffix telling the user a test-file change in a
// playground sample is session-only: sample workspaces live in the session's
// scratch dir, and only the server state is offered for keeping at quit. It is
// empty outside the sandbox's own profile.
func (m *Model) sandboxTestEditNote() string {
	if m.sandboxWorkspaces == nil || m.profile != m.ephemeralProfile {
		return ""
	}
	return " (sample test files are not kept after quit)"
}

// openWorkbenchEditor launches the user's real terminal editor ($VISUAL /
// $EDITOR, falling back to vim/vi/nano) on the currently selected test file via
// tea.ExecProcess, which suspends the TUI, runs the editor full-screen, and
// resumes on exit — delivering a testFileEditedMsg so the workspace can be
// re-validated, reloaded and re-run. It is a no-op (with a status hint) when
// there is no workspace, no file selected, or no editor available.
func (m Model) openWorkbenchEditor() (tea.Model, tea.Cmd) {
	tf, _, ok := m.wbSelectedFile()
	if m.wb.workspace == nil || !ok {
		// Surface via toast — the Tests footer doesn't render status text, so
		// otherwise pressing `e` here would appear to do nothing.
		return m, m.wbStatus(toast.Info, "no test file to edit")
	}
	editor, args := extedit.Command()
	if editor == "" {
		return m, m.wbStatus(toast.Info, "no editor found, set $EDITOR")
	}
	return m.editFile(editor, args, tf.Path, false)
}

// wbNewTemplate is the scaffold for a new test file when no model is open
// (see newTestFile). It passes modeltest.ValidateTestFile, so it stays valid
// even if the user quits the editor without changes.
const wbNewTemplate = `tests:
  - name: my-test
    check:
      - user: user:anne
        object: document:1
        assertions:
          viewer: true
`

// globBaseDir returns the literal leading directory portion of a doublestar
// glob pattern: every path segment up to (but not including) the first one
// containing a glob metacharacter. "tests/**/*.test.yaml" -> "tests".
func globBaseDir(pattern string) string {
	segments := strings.Split(pattern, "/")
	var base []string
	for _, seg := range segments {
		if strings.ContainsAny(seg, "*?[]") {
			break
		}
		base = append(base, seg)
	}
	return strings.Join(base, "/")
}

// wbTestsDir resolves the directory (relative to the workspace root) new test
// files are created under: the literal directory portion of the manifest's
// first tests: glob, or "tests" when there is no manifest, no glob entries, or
// the glob has no literal directory portion.
func wbTestsDir(ws *modeltest.Workspace) string {
	if ws != nil && ws.Manifest != nil && len(ws.Manifest.Tests) > 0 {
		if dir := globBaseDir(ws.Manifest.Tests[0]); dir != "" {
			return dir
		}
	}
	return "tests"
}

// openWorkbenchNewPrompt opens the filename prompt for creating a new test
// file, resolving the target directory from the workspace manifest. No-op
// (with the next step to take) when there is no workspace to create a file in.
func (m Model) openWorkbenchNewPrompt() (tea.Model, tea.Cmd) {
	if m.wb.workspace == nil {
		if folderTestsOffered(m) {
			return m, m.wbStatus(toast.Info, "Press ↵ to open this folder's tests first.")
		}
		return m, m.wbStatus(toast.Info, "There is no test folder yet. ofga model test init makes one.")
	}
	m.wb.newPromptOpen = true
	m.wb.newPromptInput, m.wb.newPromptErr = "", ""
	m.wb.newPromptDir = wbTestsDir(m.wb.workspace)
	return m, nil
}

// wbNewFileName ensures name ends with the .test.yaml suffix every test file
// in the workspace uses, appending it when missing.
func wbNewFileName(name string) string {
	if strings.HasSuffix(name, ".test.yaml") {
		return name
	}
	return name + ".test.yaml"
}

// wbNewRelPath is the path a typed name ends up at, relative to the workspace
// root. The prompt previews it and submit writes it, so they cannot disagree.
func wbNewRelPath(dir, name string) string {
	return filepath.Join(dir, wbNewFileName(strings.TrimSpace(name)))
}

// submitWorkbenchNewPrompt resolves and validates the typed filename against
// the workspace root, writes the wbNewTemplate scaffold to disk (so the real
// editor has a valid file to open), then launches the user's editor on it via
// tea.ExecProcess — the same path taken by editing an existing file. Rejects a
// blank name, a path that escapes the workspace root, and a name that already
// exists on disk; the prompt stays open on rejection so the user can correct
// it. If the user quits the editor without changes, the valid scaffold remains.
func (m Model) submitWorkbenchNewPrompt() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(m.wb.newPromptInput)
	if name == "" {
		m.wb.newPromptErr = "Filename required"
		return m, nil
	}
	path := filepath.Join(m.wb.workspace.Root, wbNewRelPath(m.wb.newPromptDir, name))
	if !withinRoot(m.wb.workspace.Root, path) {
		return m, m.wbStatus(toast.Error, "refusing to create a file outside the workspace")
	}
	if _, err := os.Stat(path); err == nil {
		return m, m.wbStatus(toast.Info, "file already exists: "+filepath.Base(path))
	}
	editor, args := extedit.Command()
	if editor == "" {
		return m, m.wbStatus(toast.Info, "no editor found, set $EDITOR")
	}
	// The tests directory may not exist yet; create it, then write the scaffold
	// so the editor opens a valid file rather than a blank buffer.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return m, m.wbStatus(toast.Error, "could not create "+filepath.Base(path)+": "+err.Error())
	}
	if err := os.WriteFile(path, []byte(newTestFile(m.templateGraph())), 0o644); err != nil {
		return m, m.wbStatus(toast.Error, "could not create "+filepath.Base(path)+": "+err.Error())
	}
	m.wb.newPromptOpen = false
	m.wb.newPromptInput = ""
	return m.editFile(editor, args, path, true)
}

// withinRoot reports whether path resolves to a location inside root — the
// path-safety guard before creating or deleting a test file, so a crafted
// filename can never escape the workspace directory.
func withinRoot(root, path string) bool {
	// An empty root cleans to "." (the cwd), which would let a seeded/injected
	// workspace with Root=="" pass the guard relative to the working directory —
	// reject it outright. Normalize both sides to absolute so a mix of relative
	// and absolute inputs compares correctly.
	if root == "" {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// passStyle picks the style for a tally of pass among the shown results: faint
// when there are none, green when all of them passed, red otherwise. Shared by every
// place that colours a test tally (summary line, file rows, detail pane).
func passStyle(pass, shown int) lipgloss.Style {
	switch {
	case shown == 0:
		return style.Faint
	case pass == shown:
		return style.Success
	default:
		return style.Failure
	}
}

// wbSummaryLine renders the file list's top line: the pass meter over
// m.wb.results, or a "not run yet" hint when the workspace hasn't been run
// this session.
func (m Model) wbSummaryLine(w int) string {
	total := len(m.wb.results)
	if total == 0 {
		return style.Faint.Render("No results yet, ") + hit.Mark("key:t", style.Faint.Render("t runs the tests")) + style.Faint.Render(".")
	}
	unshown, _ := m.wbUnshown()
	shown := total - unshown
	pass := 0
	for _, r := range m.wb.results[:shown] {
		if r.Passed {
			pass++
		}
	}
	return passMeter(pass, shown, total, w)
}

// passMeter is a meter filled to pass of total, then "pass/total passed": green,
// or red once a shown result failed. It is at most w columns wide.
func passMeter(pass, shown, total, w int) string {
	c := style.Green
	if pass < shown {
		c = style.Red
	}
	tally := itoa(pass) + "/" + itoa(total)
	line := viz.Bold(c, tally) + viz.Fg(style.Muted, " passed")
	if mw := min(w-len(tally+" passed")-2, passMeterMax); mw > 0 {
		line = viz.Meter(float64(pass)/float64(max(total, 1)), mw, c) + "  " + line
	}
	return ansi.Truncate(line, max(w, 0), "…")
}

// wbTestLabel is a test's display name within the navigator — the bare test
// name with its owning file's "<stem>/" prefix stripped, since the file is
// already named on the row above it.
func wbTestLabel(name, stem string) string {
	return strings.TrimPrefix(name, stem+"/")
}

// passMeterMax and coverageMeterMax bound the meters on a wide pane.
const (
	passMeterMax     = 48
	coverageMeterMax = 40
)

// wbTreeBody renders the Tests section as a file-navigator tree: the overall
// summary line, the tests directory as a faint header, then each test file
// (with a ▾/▸ collapse indicator and its pass/total status) and — for
// expanded files — its tests nested underneath with ✓/✗ markers. The selected
// node is highlighted, and the tree scrolls to keep it in view when there are
// more rows than fit.
func (m Model) wbTreeBody(w, h int) string {
	byStem := m.wbResultsByStem()
	nodes := m.wbVisibleNodesIdx(byStem)
	lines, selLine, nodeIdx := m.wbTreeLines(byStem, nodes)
	sel := m.wb.treeSel
	last := selLine
	for last+1 < len(lines) && nodeIdx[last] >= 0 && nodeIdx[last+1] == nodeIdx[selLine] {
		last++
	}
	top := m.treeView().show(sel, selLine, last, len(lines), h)

	// A blank column stands between the rows and the scrollbar.
	rowW := w
	if len(lines) > h {
		rowW = max(w-2, 0)
	}
	rows := slices.Clone(lines[top:min(top+h, len(lines))])
	for i := range rows {
		n := nodeIdx[top+i]
		if n < 0 {
			continue
		}
		row := lipgloss.NewStyle().Width(rowW).Render(rows[i])
		if nodes[n].kind == wbNodeFile && nodeIdx[top+i-1] != n {
			row = markFold(row, n)
		}
		rows[i] = hit.Mark("do:node:"+strconv.Itoa(n), row)
	}
	body := hit.Area("list:tests", lipgloss.NewStyle().Width(rowW).Height(h).Render(strings.Join(rows, "\n")))
	if len(lines) <= h {
		return body
	}
	bar := strings.Split(widget.Scrollbar(h, len(lines), top), "\n")
	for i := range bar {
		bar[i] = hit.Area("scrollbar:tests", bar[i])
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, body, " ", strings.Join(bar, "\n"))
}

// markFold makes a file row's fold sign, and the cell after it, a press of its own.
func markFold(row string, n int) string {
	return ansi.Cut(row, 0, 2) + hit.Mark("do:fold:"+strconv.Itoa(n), ansi.Cut(row, 2, 4)) + ansi.Cut(row, 4, ansi.StringWidth(row))
}

// wbTreeRowNodes builds the Tests navigator tree's display lines in the same
// order wbTreeBody renders them, alongside selLine (the row the current
// selection falls on) and nodeIdx, a parallel slice giving each line's
// wbVisibleNodes index (-1 for the non-selectable summary/blank/header
// lines): the same rows up/k and down/j move between, and a press selects.
func (m Model) wbTreeRowNodes() (lines []string, selLine int, nodeIdx []int) {
	byStem := m.wbResultsByStem()
	return m.wbTreeLines(byStem, m.wbVisibleNodesIdx(byStem))
}

// wbTreeLines is wbTreeRowNodes for a caller that has the nodes already.
func (m Model) wbTreeLines(byStem map[string][]modeltest.TestResult, nodes []wbNode) (lines []string, selLine int, nodeIdx []int) {
	w, h := m.contentSize()
	// Every node has a row under the three of the heading, so most trees that
	// need a scrollbar are known to without being built twice.
	if 3+len(nodes) <= h {
		if lines, selLine, nodeIdx = m.wbTreeRows(byStem, nodes, w); len(lines) <= h {
			return lines, selLine, nodeIdx
		}
	}
	return m.wbTreeRows(byStem, nodes, max(w-2, 0))
}

// wbTreeRows are the tree's lines in a pane paneW wide.
func (m Model) wbTreeRows(byStem map[string][]modeltest.TestResult, nodes []wbNode, paneW int) (lines []string, selLine int, nodeIdx []int) {
	lines = []string{m.wbSummaryLine(paneW)}
	if note := m.testModelNote(); note != "" {
		for _, l := range strings.Split(ansi.Wordwrap(note, max(paneW, 1), ""), "\n") {
			lines = append(lines, style.Faint.Render(l))
		}
	}
	lines = append(lines, "", style.Faint.Render(safeText(wbTestsDir(m.wb.workspace))+"/"))
	nodeIdx = slices.Repeat([]int{-1}, len(lines))
	selLine = len(lines) // fall back to the header if nothing is selected

	_, hidden := m.wbUnshown()
	tint := style.SelectionTint(m.focus == shell.FocusPanel)
	for i, n := range nodes {
		selected := i == m.wb.treeSel
		var row string
		switch n.kind {
		case wbNodeFile:
			tf := m.wb.files[n.fileIdx]
			row = m.wbTreeFileRowIdx(byStem, tf, selected, paneW)
			if selected {
				selLine = len(lines)
				row = style.ReadableRows(row, paneW, tint)
			}
			// A file name too long for the pane wraps onto rows of the same node.
			for _, l := range strings.Split(row, "\n") {
				lines = append(lines, l)
				nodeIdx = append(nodeIdx, i)
			}
			// Before a run a file lists its test names greyed; they are not
			// selectable until there are results to select.
			if !m.wb.collapsed[tf.Path] && len(wbFileTestsIdx(byStem, m.wb.workspace, tf)) == 0 {
				for j, t := range tf.Tests {
					for _, l := range strings.Split(wbPendingTestRow(t.Name, paneW), "\n") {
						// A click runs the tests and opens this one.
						lines = append(lines, hit.Mark("do:try:"+itoa(n.fileIdx)+"."+itoa(j), l))
						nodeIdx = append(nodeIdx, -1)
					}
				}
			}
			continue
		case wbNodeTest:
			tf := m.wb.files[n.fileIdx]
			tests := wbFileTestsIdx(byStem, m.wb.workspace, tf)
			if n.testIdx >= len(tests) {
				continue
			}
			r := tests[n.testIdx]
			row = wbTreeTestRow(r, wbFileStem(m.wb.workspace, tf), !hidden[wbResultKey(r)], selected, m.focus == shell.FocusPanel, paneW)
		default:
			continue
		}
		if selected {
			selLine = len(lines)
			row = style.ReadableRows(row, paneW, tint)
		}
		// A test name too long for the pane wraps onto rows of the same node.
		for _, l := range strings.Split(row, "\n") {
			lines = append(lines, l)
			nodeIdx = append(nodeIdx, i)
		}
	}
	return lines, selLine, nodeIdx
}

// wbDetail renders the detail of the selected node (shown in the panel)
// tree when m.wb.verbose is on): a test node shows its explanation
// (testResultDetail); a file node shows a short path + pass/total summary.
// Empty when nothing is selected.
func (m Model) wbDetail() (string, string) {
	node, ok := m.wbSelectedNode()
	if !ok {
		return "", ""
	}
	tf := m.wb.files[node.fileIdx]
	switch node.kind {
	case wbNodeTest:
		tests := m.wbFileTests(tf)
		if node.testIdx < 0 || node.testIdx >= len(tests) {
			return "", ""
		}
		_, hidden := m.wbUnshown()
		if r := tests[node.testIdx]; hidden[wbResultKey(r)] {
			return safeText(r.Name), style.Faint.Render("…")
		}
		return m.testResultDetail(tests[node.testIdx])
	default: // wbNodeFile
		pass, shown := m.wbFileStatus(tf)
		total := len(m.wbFileTests(tf))
		line := itoa(pass) + "/" + itoa(total) + " passed"
		switch {
		case total == 0:
			line = "No results yet, " + hit.Mark("key:t", "t runs the tests") + "."
		case shown == 0:
			line = "…" // ran, but none of its results is shown yet
		}
		return safeText(filepath.Base(tf.Path)), passStyle(pass, shown).Render(line)
	}
}

// wbTreeFileRowIdx renders a file node using a prebuilt results index so the
// hot tree-render path does not rescan every result for each file. A name too
// wide for the pane w wraps onto further rows (joined by "\n") that start
// under the name's first character; the status follows the last name row, or
// takes a row of its own when it does not fit there.
func (m Model) wbTreeFileRowIdx(byStem map[string][]modeltest.TestResult, tf *modeltest.TestFile, selected bool, w int) string {
	focused := m.focus == shell.FocusPanel
	indicator, collapsedMark := "▾", "▸"
	if icons.Current() == icons.ModeOff {
		indicator, collapsedMark = "-", "+"
	}
	ran := wbFileTestsIdx(byStem, m.wb.workspace, tf)
	// ▾ means "children shown": a collapsed file, or one with no tests to list,
	// keeps ▸.
	if m.wb.collapsed[tf.Path] || (len(ran) == 0 && len(tf.Tests) == 0) {
		indicator = collapsedMark
	}
	name := safeText(wbFileLabel(m.wb.workspace, tf))
	_, hidden := m.wbUnshown()
	pass, shown := wbFileStatusFrom(ran, hidden)
	frac := itoa(pass) + "/" + itoa(len(ran))
	switch {
	case len(ran) == 0:
		frac = "not run"
	case shown == 0:
		frac = "…"
	}
	status := passStyle(pass, shown).Render(frac)
	const gap = "  "
	// The same bar as the lists' selected rows, dimmed while the sidebar has focus.
	sel := list.SelectedStyle(focused)
	var one string
	if selected {
		one = sel.Render(indicator+" "+name) + gap + status
	} else {
		one = "  " + indicator + " " + name + gap + status
	}
	if w <= 0 || lipgloss.Width(one) <= w {
		return one
	}

	lead := "  " + indicator + " "
	pad := strings.Repeat(" ", lipgloss.Width(lead))
	text := func(s string) string { return s }
	if selected {
		bar := sel.UnsetBorderStyle().UnsetPaddingLeft()
		text = func(s string) string { return bar.Render(s) }
		lead, pad = sel.Render(indicator+" "), sel.Render(strings.Repeat(" ", lipgloss.Width(indicator)+1))
	}
	lw := lipgloss.Width(lead)
	pieces := wbWrapName(name, w-lw)
	rows := make([]string, len(pieces))
	for i, p := range pieces {
		rows[i] = pad + text(p)
	}
	rows[0] = lead + text(pieces[0])
	last := len(rows) - 1
	if lw+lipgloss.Width(pieces[last])+len(gap)+lipgloss.Width(status) <= w {
		rows[last] += gap + status
	} else {
		rows = append(rows, pad+status)
	}
	return strings.Join(rows, "\n")
}

// wbTreeTestRow renders a test node nested under its file: a ✓/✗ marker and the
// bare test name, indented six columns, or marked with the lists' selection bar when selected.
// A name wider than the pane w wraps onto further rows (joined by "\n") that
// start under the name's first character. A result not yet shown reads as a
// pending test, keeping the bar when selected.
func wbTreeTestRow(r modeltest.TestResult, stem string, shown, selected, focused bool, w int) string {
	label := wbTestLabel(r.Name, stem)
	if !shown && !selected {
		return wbPendingTestRow(label, w)
	}
	marker := style.Success.Render(testPassMark())
	switch {
	case r.Error != "":
		marker = style.Failure.Render(testErrorMark)
	case !r.Passed:
		marker = style.Failure.Render(testFailMark())
	}
	if !shown {
		marker = style.Faint.Render(wbPendingMark())
	}
	if selected {
		sel := list.SelectedStyle(focused)
		text := sel.UnsetBorderStyle().UnsetPaddingLeft()
		lead := "    " + marker + " "
		prefix := sel.Render(lead)
		pieces := wbWrapName(safeText(label), w-lipgloss.Width(prefix))
		pad := sel.Render(strings.Repeat(" ", lipgloss.Width(lead)))
		rows := make([]string, len(pieces))
		for i, p := range pieces {
			rows[i] = pad + text.Render(p)
		}
		rows[0] = prefix + text.Render(pieces[0])
		return strings.Join(rows, "\n")
	}
	lead := "      " + marker + " "
	return wbJoinWrapped(lead, safeText(label), w, func(s string) string { return s })
}

// wbPendingTestRow renders a test that has not run yet: its name, greyed, under
// its file, wrapped like wbTreeTestRow's.
func wbPendingTestRow(name string, w int) string {
	return wbJoinWrapped("      "+wbPendingMark()+" ", safeText(name), w, func(s string) string { return style.Faint.Render(s) })
}

func wbPendingMark() string {
	if icons.Current() == icons.ModeOff {
		return "-"
	}
	return "·"
}

// wbWrapName wraps a test name to w columns (at least one).
func wbWrapName(name string, w int) []string {
	return strings.Split(ansi.Wrap(name, max(w, 1), ""), "\n")
}

// wbJoinWrapped is lead followed by name wrapped to the pane width w, every
// continuation row indented to start under the name's first character; paint
// styles each row.
func wbJoinWrapped(lead, name string, w int, paint func(string) string) string {
	lw := lipgloss.Width(lead)
	pieces := wbWrapName(name, w-lw)
	rows := make([]string, len(pieces))
	for i, p := range pieces {
		rows[i] = paint(strings.Repeat(" ", lw) + p)
	}
	rows[0] = paint(lead + pieces[0])
	return strings.Join(rows, "\n")
}

// padRight pads s with spaces to display-width w, for aligning the coverage
// table's plain-text columns.
func padRight(s string, w int) string {
	if pad := w - lipgloss.Width(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

// coverageMeter is green when all is covered, amber when part is and red (an
// empty line) when none is.
func coverageMeter(covered, total, w int) string {
	var frac float64
	c := style.Red
	switch {
	case total == 0:
		c = style.Subtle
	case covered == total:
		frac, c = 1, style.Green
	case covered > 0:
		frac, c = float64(covered)/float64(total), style.Amber
	}
	return viz.Meter(frac, w, c)
}

// capCoverageWidth bounds a single coverage-report line to display-width w,
// so every line — the heading, the header row, each type/total row and each
// relation/unreachable line — is capped the same way instead of only the
// per-relation "not tried" lines wrapping while a long type name or heading could
// still run off the pane. A non-positive w (unbounded/unknown) leaves s as-is.
func capCoverageWidth(s string, w int) string {
	if w <= 0 {
		return s
	}
	return lipgloss.NewStyle().Width(w).Render(s)
}

// capCoverageHanging is capCoverageWidth for a line whose continuation rows
// hang indent columns under its start, so a wrapped relation or unreachable
// list does not fall back to column 0.
func capCoverageHanging(s string, w, indent int) string {
	if w <= 0 || w <= indent+1 {
		return capCoverageWidth(s, w)
	}
	rows := strings.Split(capCoverageWidth(s, w-indent), "\n")
	for i := 1; i < len(rows); i++ {
		rows[i] = strings.Repeat(" ", indent) + rows[i]
	}
	// The first row may use the full width; it is already within w-indent.
	return strings.Join(rows, "\n")
}

// renderWorkbenchCoverage renders cov as a plain-text block for the Tests
// section pane (toggled with "c"): a meter per type with its covered/total and
// percent, a bold total row, and — for every relation with a miss — a line naming the
// uncovered branches. w bounds every line (via capCoverageWidth) so a long
// type or relation name wraps within the pane instead of one line running
// off it while the rest stay capped — a consistent width cap, not just the
// per-relation lines. Mirrors the shape of the CLI's `model test`
// renderCoverage, but built as a string rather than written to a Writer,
// since the pane isn't a real terminal.
func renderWorkbenchCoverage(cov *modeltest.Coverage, w int) string {
	return renderCoverageOf(cov, "", w)
}

// renderCoverageOf is renderWorkbenchCoverage for a run of one file, of, whose
// name the heading then carries; "" is a run of the whole suite.
func renderCoverageOf(cov *modeltest.Coverage, of string, w int) string {
	var b strings.Builder
	heading := coverageHeading
	if of != "" {
		const lead = "Coverage of "
		heading = safeText(of)
		if w > 0 {
			heading = ansi.Truncate(heading, max(w-len(lead), 1), "…")
		}
		heading = lead + heading
	}
	b.WriteString(capCoverageWidth(paneHeading(heading), w) + "\n\n")

	typeW := lipgloss.Width("total")
	for _, tc := range cov.Types {
		if tw := lipgloss.Width(safeText(tc.Type)); tw > typeW {
			typeW = tw
		}
	}
	// What the row holds besides the meter: the name, two-column gaps, a tally
	// of up to 7 and a percentage of up to 6.
	meterW := min(max(w-typeW-19, 6), coverageMeterMax)
	row := func(name string, covered, total int, pct string) string {
		return padRight(name, typeW) + "  " + coverageMeter(covered, total, meterW) + "  " +
			padRight(itoa(covered)+"/"+itoa(total), 7) + "  " + pct
	}
	for _, tc := range cov.Types {
		pct := modeltest.Percent(tc.Covered, tc.Total)
		line := row(safeText(tc.Type), tc.Covered, tc.Total, style.PercentColor(pct).Render(modeltest.FormatPercent(pct)))
		b.WriteString(capCoverageWidth(line, w) + "\n")
	}
	total := row("total", cov.Covered, cov.Total, modeltest.FormatPercent(cov.Percent))
	b.WriteString(capCoverageWidth(style.Bold.Render(total), w) + "\n\n")

	relW := 0
	for _, tc := range cov.Types {
		for _, rc := range tc.Relations {
			relW = max(relW, lipgloss.Width(safeText(tc.Type)+"#"+safeText(rc.Relation)))
		}
	}
	relW = min(relW, max(w-12, 0)) // a very long name does not push the others off
	for _, tc := range cov.Types {
		for _, rc := range tc.Relations {
			fracStyle := style.Success
			switch {
			case rc.Covered == 0 && rc.Total > 0:
				fracStyle = style.Failure
			case rc.Covered < rc.Total:
				fracStyle = style.Warn
			}
			line := "  " + padRight(safeText(tc.Type)+"#"+safeText(rc.Relation), relW) + "  " +
				fracStyle.Render(itoa(rc.Covered)+"/"+itoa(rc.Total))
			if len(rc.Missed) > 0 {
				ways := make([]string, len(rc.Missed))
				for i, label := range rc.Missed {
					ways[i] = wayWords(label)
				}
				line += "  " + style.Subtitle.Render("not tried: "+safeText(strings.Join(ways, ", ")))
			}
			b.WriteString(capCoverageHanging(line, w, 4) + "\n")
		}
	}
	if len(cov.Unreachable) > 0 {
		b.WriteString(capCoverageHanging(style.Faint.Render("no way to get: "+strings.Join(cov.Unreachable, ", ")), w, 2) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
