package model

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// hostile is a name from a file that would set the window title, ring the bell
// and reverse the reading direction if it reached the terminal as it is.
const hostile = "evil\x1b]0;TITLE\a\u202ename"

func assertHarmless(t *testing.T, out string) {
	t.Helper()
	for _, bad := range []string{"\x1b]", "\a", "\u202e"} {
		if strings.Contains(out, bad) {
			t.Errorf("output carries %q:\n%q", bad, out)
		}
	}
	if !strings.Contains(out, "evil") {
		t.Errorf("the name should still be readable:\n%q", out)
	}
}

func TestModelTestPrintsFileNamesHarmlessly(t *testing.T) {
	dir := t.TempDir()
	model := "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: [user]\n"
	// YAML's \e, \a and \u202E put the real characters into the values.
	test := "model: ./model.fga\ntests:\n" +
		"  - name: \"evil\\e]0;TITLE\\a\\u202Ename\"\n" +
		"    description: \"evil\\e]52;c;RVZJTDUy\\a\"\n" +
		"    check:\n      - user: user:anne\n        object: document:1\n        assertions:\n          viewer: true\n"
	for name, body := range map[string]string{"model.fga": model, "t.test.yaml": test} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"--coverage", "--slowest", "1"},
		{"--explain", "full"},
	} {
		out, errOut, _ := runTestCmd(t, append([]string{filepath.Join(dir, "t.test.yaml")}, args...), nil)
		assertHarmless(t, out+errOut)
	}
}

// Machine formats are for programs, which must get the true name back.
func TestModelTestJSONKeepsTrueNames(t *testing.T) {
	res := &modeltest.Results{Tests: []modeltest.TestResult{{Name: hostile}}}
	var b bytes.Buffer
	if err := modeltest.WriteReport("json", &b, res); err != nil {
		t.Fatal(err)
	}
	var got modeltest.Results
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Tests) != 1 || got.Tests[0].Name != hostile {
		t.Errorf("name changed in JSON: %q", b.String())
	}
}

// Errors, test files, subjects and coverage names come from files too; an error
// keeps its lines.
func TestRenderReportMakesFileTextHarmless(t *testing.T) {
	res := &modeltest.Results{Tests: []modeltest.TestResult{
		{Name: "broken", Error: hostile + "\nsecond line"},
		{Name: "n", File: hostile, Line: 1, Assertions: []modeltest.AssertionResult{
			{Subject: hostile, Expected: []string{hostile}, Got: []string{}},
		}},
	}}
	var b bytes.Buffer
	if err := renderFailures(&b, res, "auto"); err != nil {
		t.Fatal(err)
	}
	assertHarmless(t, b.String())
	if strings.Contains(b.String(), "evilnamesecond") || !strings.Contains(b.String(), "second line") {
		t.Errorf("an error should keep its lines:\n%q", b.String())
	}

	b.Reset()
	branch := modeltest.BranchCov{Label: hostile}
	err := renderCoverage(&b, &modeltest.Coverage{
		Types: []modeltest.TypeCov{{Type: hostile, Total: 1, Relations: []modeltest.RelCov{
			{Relation: hostile, Total: 1, Missed: []string{hostile}, Branches: []modeltest.BranchCov{branch}},
		}}},
		Unreachable: []string{hostile},
		Diff:        &modeltest.CoverageDiff{Base: "main", Added: []modeltest.DiffBranch{{Type: hostile, Relation: hostile, Label: hostile}}},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	assertHarmless(t, b.String())
}
