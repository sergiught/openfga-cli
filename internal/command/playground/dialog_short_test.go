package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

func formScreen(t *testing.T, w, h int, sec section, kind formKind) (Model, string) {
	t.Helper()
	m := playground(t, w, h)
	m.section = sec
	nm, _ := m.enterForm(kind)
	m = nm.(Model)
	return m, ansi.Strip(m.viewString())
}

// rowsBetween is how many screen rows stand between the rows naming a and b.
func rowsBetween(screen, a, b string) int {
	from := -1
	for y, row := range strings.Split(screen, "\n") {
		switch {
		case strings.Contains(row, "  "+a+" "):
			from = y
		case from >= 0 && strings.Contains(row, "  "+b+" "):
			return y - from - 1
		}
	}
	return -1
}

func TestShortWindowShowsAllOfATuple(t *testing.T) {
	_, got := formScreen(t, 60, 16, secTuples, formWriteTuple)
	for _, want := range []string{"User", "Relation", "Object", "Write", "Cancel"} {
		assert.Contains(t, got, want)
	}
	assert.NotContains(t, got, "field 1/3")
	assert.NotContains(t, got, " more")
}

func TestBlankRowsStayFrom24Rows(t *testing.T) {
	for h, blank := range map[int]int{23: 0, 24: 1} {
		_, got := formScreen(t, 80, h, secTuples, formWriteTuple)
		// The input's row, and the blank under it where there is room for one.
		assert.Equal(t, 1+blank, rowsBetween(got, "User", "Relation"), "%d rows:\n%s", h, got)
	}
}

func TestHiddenFieldsAreCounted(t *testing.T) {
	m, got := formScreen(t, 60, 16, secAssertions, formWriteAssertion)
	assert.Contains(t, got, "↓ 2 more", got)
	assert.NotContains(t, got, "↑ ")
	for range 4 {
		m = press(t, m, "tab")
	}
	got = ansi.Strip(m.viewString())
	assert.Contains(t, got, contextToggle)
	assert.Contains(t, got, "↑ 1 more", got)
	assert.NotContains(t, got, "↓ ")
}

func TestShortFilterKeepsNoBlankUnderItsSentence(t *testing.T) {
	_, got := formScreen(t, 60, 16, secTuples, formTupleFilter)
	assert.Contains(t, got, "Relation")
	assert.Contains(t, got, "↓ 1 more", got)
}
