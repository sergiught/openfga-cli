package shell

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

const modelULID = "01MA55ABCDEFGHJKMNPQRSGB9Q"

func pathBar(w int, t TopBar) string {
	s := New()
	s.SetSize(w, 32)
	s.SetTopBar(t)
	return stripAnsi(s.renderTopBar())
}

// The profile, the store and the model are told apart by the icons their
// sections have in the sidebar. A file is none of these.
func TestTheTopBarsPathHasTheSidebarsIcons(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	for _, mode := range []icons.Mode{icons.ModeNerdFont, icons.ModeUnicode} {
		icons.Apply(mode)
		ic := icons.I()
		row := pathBar(174, TopBar{Profile: "default", Store: "demo", Model: modelULID, Conn: ConnOnline, ConnLabel: "connected"})
		assert.Contains(t, row, " "+ic.Profile+" default › "+ic.Store+" demo › "+ic.Model+" "+modelULID+" ")
		row = pathBar(174, TopBar{File: "auth0.yaml", Model: "model.fga"})
		assert.Contains(t, row, " auth0.yaml › "+ic.Model+" model.fga ")
		assert.NotContains(t, row, ic.Profile)
	}
	icons.Apply(icons.ModeOff)
	assert.Contains(t, pathBar(174, TopBar{Profile: "default", Store: "demo", Model: modelULID}), " default > demo > "+modelULID+" ")
}

// The model ID is whole as long as anything less telling can go instead.
func TestTheTopBarGivesUpItsWordsAndIconsBeforeTheModelID(t *testing.T) {
	icons.Apply(icons.ModeUnicode)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	bar := TopBar{Profile: "default", Store: "demo", Model: modelULID, Suffix: " (not latest)", Conn: ConnOnline, ConnLabel: "connected"}
	seen := map[string]bool{}
	for w := 120; w >= 50; w-- {
		row := pathBar(w, bar)
		require.Equal(t, w, lipgloss.Width(row))
		words, glyphs, whole := strings.Contains(row, "connected"), strings.Contains(row, "◉"), strings.Contains(row, modelULID)
		assert.Falsef(t, words && !glyphs, "%d columns: the icons went before the words: %q", w, row)
		assert.Falsef(t, glyphs && !whole, "%d columns: the model ID was cut before the icons went: %q", w, row)
		seen[strconv.FormatBool(words)+strconv.FormatBool(glyphs)+strconv.FormatBool(whole)] = true
	}
	assert.Len(t, seen, 4, "every step has a width it is for")
}

// The IDs of one store start alike, so a cut one keeps its end too.
func TestACutModelIDKeepsBothEnds(t *testing.T) {
	for n := 9; n < len(modelULID); n++ {
		got := cutModelID(modelULID, n)
		assert.Equal(t, n, lipgloss.Width(got))
		assert.True(t, strings.HasPrefix(got, "01MA") && strings.HasSuffix(got, "…GB9Q"), got)
	}
	assert.Equal(t, modelULID, cutModelID(modelULID, len(modelULID)))
	assert.Equal(t, modelULID, cutModelID(modelULID, 0))
	assert.Equal(t, "01MA…0123", cutModelID("01MAA1…0123", 9))
	assert.LessOrEqual(t, lipgloss.Width(cutModelID("模型模型模型模型.fga", 10)), 10)
}

// sideShapes are the forms the sidebar takes, with the columns it paints.
var sideShapes = []struct {
	name    string
	w       int
	mode    SidebarMode
	painted int
}{
	{"open", 174, SidebarAuto, SidebarWidth - 1},
	{"over the content", 100, SidebarOver, SidebarWidth - 1},
	{"rail", 100, SidebarAuto, RailWidth - 1},
	{"closed", 174, SidebarClosed, RailWidth - 1},
	{"narrow rail", 60, SidebarAuto, RailNarrow - 1},
}

// The rows of the sidebar are lit from its one end to its other, the selected
// one, the one under the pointer and the one that hides it.
func TestTheSidebarsRowsAreLitToItsEdge(t *testing.T) {
	background := func(view string, x, y int) string {
		cv := lipgloss.NewCanvas(lipgloss.Width(view), lipgloss.Height(view))
		cv.Compose(lipgloss.NewLayer(view))
		return fmt.Sprint(cv.CellAt(x, y).Style.Bg)
	}
	selected := background(lipgloss.NewStyle().Background(New().navTint()).Render("x"), 0, 0)
	hovered := background(style.HoverPaint("", lipgloss.NewStyle().Background(style.BgPanel).Render("x")), 0, 0)
	for _, tc := range sideShapes {
		s := New()
		s.SetSize(tc.w, 32)
		s.SetSidebar(groupedNav())
		s.SetSidebarMode(tc.mode)
		s.SetMain("Stores", "body")
		s.View()
		lit := func(id, tint string) {
			t.Helper()
			if tint == hovered {
				s.SetHover(id)
			}
			view := s.View()
			r, ok := s.Regions().Find(id)
			require.Truef(t, ok, "%s: no %s", tc.name, id)
			assert.Equalf(t, []int{0, tc.painted}, []int{r.X, r.W}, "%s: %s answers from its start over this many columns", tc.name, id)
			for x := range tc.painted + 1 {
				assert.Equalf(t, x < tc.painted, background(view, x, r.Y) == tint, "%s: %s, column %d", tc.name, id, x)
			}
		}
		lit("nav:0", selected)
		lit("nav:2", hovered)
		lit("sidebar", hovered)
	}
}

// Under the header the sidebar starts with a blank row, in every form of it.
func TestABlankRowPartsTheSidebarFromTheHeader(t *testing.T) {
	for _, tc := range sideShapes {
		s := New()
		s.SetSize(tc.w, 32)
		s.SetSidebar(groupedNav())
		s.SetSidebarMode(tc.mode)
		s.SetMain("Stores", "body")
		rows := strings.Split(stripAnsi(s.View()), "\n")
		assert.Emptyf(t, strings.TrimSpace(ansi.Cut(rows[1], 0, tc.painted)), "%s", tc.name)
		if tc.painted == SidebarWidth-1 {
			assert.Equalf(t, "  Setup", strings.TrimRight(ansi.Cut(rows[2], 0, tc.painted), " "), "%s", tc.name)
		} else {
			assert.NotEmptyf(t, strings.TrimSpace(ansi.Cut(rows[2], 0, tc.painted)), "%s", tc.name)
		}
	}
}
