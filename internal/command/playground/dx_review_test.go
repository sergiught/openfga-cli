package playground

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func quits(cmd tea.Cmd) bool {
	if cmd == nil || isTimer(cmd) {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// ctrl+c leaves insert mode in vim, so with unsaved edits it asks first; a
// second one quits whatever is open.
func TestCtrlCAsksBeforeDroppingModelEdits(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	m := openEditorOn(t, "model\n  schema 1.1\n")
	if _, cmd := m.Update(ctrlC); !quits(cmd) {
		t.Fatal("ctrl+c did not quit an unedited model")
	}
	m = typeKeys(m, "ix")
	m, cmd := m.Update(ctrlC)
	if quits(cmd) || m.(Model).confirm == nil {
		t.Fatal("ctrl+c dropped the edits without asking")
	}
	kept, _ := m.Update(key("n"))
	if mm := kept.(Model); !mm.editorOpen || !strings.Contains(mm.editor.Value(), "x") {
		t.Fatal("cancelling lost the edit")
	}
	if _, cmd = m.Update(ctrlC); !quits(cmd) {
		t.Fatal("the second ctrl+c did not quit")
	}
	if _, cmd = m.Update(key("y")); !quits(cmd) {
		t.Fatal("confirming did not quit")
	}
}

// Applying a model that was not edited must not add a version to the store.
func TestApplyingAnUneditedModelWritesNothing(t *testing.T) {
	ctrlS := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	latest := openEditorOn(t, "model\n  schema 1.1\n").(Model)
	latest.modelIsLatest = true
	m, _ := latest.Update(ctrlS)
	mm := m.(Model)
	if mm.modelApplying || mm.editorOpen {
		t.Fatalf("applying = %v, editor open = %v", mm.modelApplying, mm.editorOpen)
	}
	if got := ansi.Strip(mm.toasts.View()); !strings.Contains(got, "No changes") {
		t.Fatalf("toast = %q", got)
	}

	// An older version applied as it is becomes the newest again.
	older := latest
	older.modelIsLatest = false
	m, _ = older.Update(ctrlS)
	if mm = m.(Model); mm.review == nil {
		t.Fatal("an older version was written without asking")
	}
	m, _ = mm.Update(newestModelMsg{gen: mm.review.gen, err: errors.New("unreachable")})
	if m, _ = m.Update(key("y")); !m.(Model).modelApplying {
		t.Fatal("an older version could not be restored")
	}
}

// A model write names the version it made: that ID is what a client pins.
func TestApplyingAModelNamesTheNewVersion(t *testing.T) {
	m := typeKeys(openEditorOn(t, "model\n  schema 1.1\n"), "ix")
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	mm := m.(Model)
	const id = "01K2ZABCDEFGHJKMNPQRSTVWXY"
	m, _ = m.Update(modelAppliedMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.modelApplyGen), modelID: id})
	if got := ansi.Strip(m.(Model).toasts.View()); !strings.Contains(got, short(id)) {
		t.Fatalf("toast = %q, want the new model's ID", got)
	}
}

// The server can refuse an assertion; the form comes
// back with everything that was typed.
func TestFailedAssertionWriteReopensForm(t *testing.T) {
	configtest.Isolate(t)
	vals := []string{"user:bob", "owner", "document:budget", "false", "true", `{"a":1}`, "user:bob member team:eng"}
	for _, open := range []string{"a", "e"} {
		t.Run(open, func(t *testing.T) {
			tm := newTestModel()
			tm, _ = tm.Update(key("7"))
			tm, _ = tm.Update(key(open))
			tm.(Model).form.SetValues(vals)
			tm, _ = tm.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			m := tm.(Model)
			if !m.assertionsWriting {
				t.Fatalf("the write did not start: %q", m.formErr)
			}
			editing := m.assertEditing
			tm, _ = tm.Update(assertionsWrittenMsg{origin: m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), modelID: "model-1", err: apiErr()})
			got := tm.(Model)
			if got.formKind != formWriteAssertion || strings.Join(got.form.Values(), "|") != strings.Join(vals, "|") {
				t.Fatalf("form kind = %v; want the form back as typed", got.formKind)
			}
			if !strings.Contains(got.formErr, "type 'document' not found") {
				t.Fatalf("formErr = %q", got.formErr)
			}
			if got.assertEditing != editing {
				t.Fatal("the form forgot which assertion it edits")
			}
		})
	}
}

// Coverage covers the tests, so esc puts them back before it leaves the panel.
func TestEscClosesCoverageFirst(t *testing.T) {
	m := testsPanel(t)
	m.wb.coverage, m.wb.showCoverage = manyRelationCoverage(3), true
	nm, _ := m.Update(key("esc"))
	got := nm.(Model)
	if got.wb.showCoverage || got.focus != shell.FocusPanel {
		t.Fatalf("coverage shown = %v, focus = %v; want the tests, still in the panel", got.wb.showCoverage, got.focus)
	}
	nm, _ = nm.Update(key("esc"))
	if nm.(Model).focus != shell.FocusSidebar {
		t.Fatal("the next esc did not leave the panel")
	}
}

// Every list's heading says "/ filter", also while the sidebar has focus: the
// letters after it must land in the filter, not run as shortcuts.
func TestSlashFiltersFromTheSidebar(t *testing.T) {
	for _, sec := range []string{"2", "4", "5"} {
		tm := newTestModel()
		tm, _ = tm.Update(key(sec))
		tm, _ = tm.Update(key("esc"))
		if tm.(Model).focus != shell.FocusSidebar {
			t.Fatal("not on the sidebar")
		}
		tm, _ = tm.Update(key("/"))
		tm = typeKeys(tm, "q1")
		m := tm.(Model)
		if lst := m.activeList(); lst == nil || !lst.SettingFilter() {
			t.Errorf("section %s: / did not open the filter", sec)
		}
	}
}

// A finished check on screen shows its verdict itself.
func TestACheckOnScreenRaisesNoToast(t *testing.T) {
	m := queryAt(t, 110, 32, false)
	done := queryResultMsg{mode: "check", badge: true, ok: true, vals: [3]string{"user:anne", "viewer", "document:roadmap"}}
	tm, _ := m.Update(done)
	if got := ansi.Strip(tm.(Model).toasts.View()); got != "" {
		t.Fatalf("toast = %q over the result it repeats", got)
	}
	m.section = secTuples
	tm, _ = m.Update(done)
	if got := ansi.Strip(tm.(Model).toasts.View()); !strings.Contains(got, "Query complete: ALLOWED") {
		t.Fatalf("toast = %q, want the verdict: it landed off screen", got)
	}
}

// The footer names only keys that do something here.
func TestFooterLeavesOutKeysThatDoNothing(t *testing.T) {
	lacks := func(name string, m Model, keys ...string) {
		t.Helper()
		got := " " + footerKeys(m)
		for _, k := range keys {
			if strings.Contains(got, k) {
				t.Errorf("%s: footer offers %q: %s", name, k, got)
			}
		}
	}
	m := testsPanel(t)
	m.width, m.wb.files = 150, nil
	lacks("no test files", m, "e edit", "d delete", "t run", "T run file", "coverage", "a new", "expand")

	m = newTestModel().(Model)
	m.width, m.section, m.focus = 150, secProfiles, shell.FocusPanel
	m.ephemeralProfile = "sandbox"
	m.populateProfiles()
	m.profilesList.SelectID("sandbox")
	lacks("the session's own profile", m, "e edit", "d delete")

	m = newTestModel().(Model)
	m.width, m.section, m.focus = 150, secModel, shell.FocusPanel
	m.opt.view = optReview
	lacks("nothing to optimize", m, "accept", "a all", "write", "benchmark selection")
}

// Flags and the environment can point a session somewhere else than its profile
// does; Profiles must show the server in use.
func TestProfilesShowTheAddressInUse(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section, m.focus = secProfiles, shell.FocusPanel
	m.apiURL = "http://fga.internal:9000"
	m.populateProfiles()
	got := plainView(m)
	for _, want := range []string{`● +default +http://fga\.internal:9000 `, "API URL", "In profile"} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	m.apiURL = ""
	m.populateProfiles()
	if got := plainView(m); strings.Contains(got, "In profile") {
		t.Errorf("a profile used as saved says so twice:\n%s", got)
	}
}

// A password in the API URL is a secret like any other: no screen draws it.
func TestNoScreenDrawsThePasswordInTheAPIURL(t *testing.T) {
	configtest.Isolate(t)
	const address = "http://ann:s3cret@fga.internal:9000"
	down := &url.Error{Op: "Post", URL: "http://fga.internal:9000", Err: errors.New("connection refused")}
	for name, sessionURL := range map[string]string{"as saved": address, "another in use": address + "/other"} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			p, _ := m.cli.Config.Get(m.profile)
			p.APIURL = address
			m.cli.Config.Set(m.profile, p)
			m.apiURL = sessionURL
			m.populateProfiles()
			m.section, m.focus = secProfiles, shell.FocusPanel
			if got := plainView(m); strings.Contains(got, "s3cret") || !strings.Contains(got, "http://xxxxx@fga.internal:9000") {
				t.Errorf("profiles:\n%s", got)
			}

			if got := m.failReason(down); got != "Can't reach "+strings.Replace(sessionURL, "ann:s3cret", "xxxxx", 1) {
				t.Errorf("reason = %q", got)
			}
			m.storeID, m.storesLoaded, m.stores = "", false, nil
			m.tuples = nil
			m.tuplesList.SetItems(nil)
			tm, _ := m.Update(storesLoadedMsg{err: down})
			m = tm.(Model)
			for _, sec := range []section{secStores, secTuples} {
				m.section = sec
				if got := plainView(m); strings.Contains(got, "s3cret") || !strings.Contains(got, "Can't reach") {
					t.Errorf("section %v:\n%s", sec, got)
				}
			}
		})
	}
}

// With no store open, the reason is what the user has to act on.
func TestNoStoreSaysWhy(t *testing.T) {
	configtest.Isolate(t)
	refused := func(code int) error {
		return &openfga.AuthenticationError{ErrorResponse: &openfga.ErrorResponse{Response: &http.Response{StatusCode: code}}}
	}
	for _, tc := range []struct {
		name         string
		err          error
		conn, stores string
		tuples       string
	}{
		{"no stores", nil, "connected", "No stores yet", "Select a store first (press 2)."},
		{"server down", &url.Error{Op: "Post", URL: "http://localhost:8080", Err: errors.New("connection refused")},
			"connection lost", "Can't reach", "Can't reach"},
		{"bad credentials", refused(http.StatusUnauthorized), "access refused", "1, then e", "Select a store first (press 2)."},
		{"no permission", refused(http.StatusForbidden), "access refused", "The stores could not be read", "Select a store first (press 2)."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := newTestModel().(Model)
			base.storeID, base.storesLoaded = "", false
			msg := storesLoadedMsg{err: tc.err}
			base.stores, base.tuples, base.changes = nil, nil, nil
			tm, _ := base.Update(msg)
			m := tm.(Model)
			m.toasts = toast.New()
			m.section, m.focus = secStores, shell.FocusPanel
			got := plainView(m)
			if !strings.Contains(got, tc.conn) || strings.Contains(got, "disconnected") || !strings.Contains(got, tc.stores) {
				t.Errorf("want %q and %q in:\n%s", tc.conn, tc.stores, got)
			}
			for _, sec := range []section{secModel, secTuples, secChanges, secQuery, secAssertions} {
				m.section = sec
				if got := plainView(m); !strings.Contains(got, tc.tuples) {
					t.Errorf("section %d: want %q in:\n%s", sec, tc.tuples, got)
				}
			}
		})
	}
}

// Results of a run that started before a test file was saved are not the saved
// file's: the save starts a run of its own.
func TestSavingATestFileDuringARunRunsItAgain(t *testing.T) {
	m := seedWorkbenchModel(t, copyDocsWorkspace(t))
	_, _ = m.runSuite("")
	before := m.wb.runGen
	tm, cmd := tea.Model(m).Update(testFileEditedMsg{path: m.wb.files[0].Path})
	m = tm.(Model)
	if cmd == nil || m.wb.runGen == before || !m.wb.running {
		t.Fatalf("no new run: generation %d → %d, running %v", before, m.wb.runGen, m.wb.running)
	}
	tm, _ = m.Update(testsRanMsg{gen: before, results: &modeltest.Results{Tests: failingTestResults()}})
	if m = tm.(Model); len(m.wb.results) != 0 || !m.wb.running {
		t.Fatal("the superseded run's results were shown")
	}
}
