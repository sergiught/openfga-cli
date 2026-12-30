package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

func TestHalfPagesInTheTestsTree(t *testing.T) {
	m := newTestModel().(Model)
	files := make([]*modeltest.TestFile, 60)
	for i := range files {
		files[i] = &modeltest.TestFile{Path: "t" + itoa(i) + ".test.yaml"}
	}
	m.wb.workspace = &modeltest.Workspace{TestFiles: files}
	m.wb.files = files
	m.section = secTestResults
	m = press(t, m, "enter")
	m = press(t, m, "ctrl+d")
	assert.Greater(t, m.wb.treeSel, 1)
	assert.Less(t, m.wb.treeSel, len(files)/2)
	m = press(t, m, "ctrl+u")
	assert.Zero(t, m.wb.treeSel)
}

func TestHalfPagesScrollTheCoverage(t *testing.T) {
	m := newTestModel().(Model)
	files := make([]*modeltest.TestFile, 60)
	for i := range files {
		files[i] = &modeltest.TestFile{Path: "t" + itoa(i) + ".test.yaml"}
	}
	m.wb.workspace = &modeltest.Workspace{TestFiles: files}
	m.wb.files = files
	m.wb.coverage = &modeltest.Coverage{}
	m.section = secTestResults
	m = press(t, m, "enter")
	m.wb.showCoverage = true
	require.True(t, m.coverageShown())
	m = press(t, m, "ctrl+d")
	assert.Zero(t, m.wb.treeSel)
}
