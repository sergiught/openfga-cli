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
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/logo"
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

// drawn is view as a terminal has it, cell by cell.
func drawn(view string) *lipgloss.Canvas {
	cv := lipgloss.NewCanvas(lipgloss.Width(view), lipgloss.Height(view))
	cv.Compose(lipgloss.NewLayer(view))
	return cv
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
	background := func(view string, x, y int) string { return fmt.Sprint(drawn(view).CellAt(x, y).Style.Bg) }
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
			assert.Equalf(t, "  SETUP", strings.TrimRight(ansi.Cut(rows[2], 0, tc.painted), " "), "%s", tc.name)
		} else {
			assert.NotEmptyf(t, strings.TrimSpace(ansi.Cut(rows[2], 0, tc.painted)), "%s", tc.name)
		}
	}
}

// The sidebar goes down to the status row, and its toggle is its last row.
func TestTheSidebarGoesDownToTheStatusRow(t *testing.T) {
	for _, h := range []int{24, 29, 30, 32, 50} {
		for _, tc := range sideShapes {
			s := New()
			s.SetSize(tc.w, h)
			s.SetSidebar(groupedNav())
			s.SetSidebarMode(tc.mode)
			s.SetMain("Stores", "body")
			s.SetCommandBar(CommandBar{Prompt: "Go to a section", Key: "ctrl+k"})
			view := s.View()
			require.Equal(t, h, lipgloss.Height(view))
			r := region(t, s, "sidebar")
			assert.Equalf(t, h-2, r.Y, "%s, %d rows: only the status row is under it", tc.name, h)
			cv := drawn(view)
			surface := fmt.Sprint(style.BgPanel)
			for y := topRows; y < h; y++ {
				in := y < h-1
				assert.Equalf(t, in, fmt.Sprint(cv.CellAt(tc.painted-1, y).Style.Bg) == surface || y == region(t, s, "nav:0").Y, "%s, %d rows: row %d", tc.name, h, y)
				assert.Equalf(t, in, s.InSidebar(1, y), "%s, %d rows: row %d", tc.name, h, y)
			}
		}
	}
}

// The logo is under the sections of the playground at the height a terminal
// window of half a screen has.
func TestTheLogoFitsAHalfHighWindow(t *testing.T) {
	for h, fits := range map[int]bool{32: true, 28: false} {
		s := New()
		s.SetSize(174, h)
		s.SetSidebar(groupedNav())
		s.SetBrand("v1.2.3", "v1.23.0")
		s.SetMain("Stores", "body")
		rows := sidebarRows(s)
		first := markRow(rows)
		assert.Equalf(t, fits, first >= 0, "%d rows", h)
		if fits {
			assert.Empty(t, strings.TrimSpace(rows[first-1]), "a blank row over the logo")
			under := rows[first+logo.MarkHeight:]
			assert.Empty(t, strings.TrimSpace(under[0]), "a blank row under the logo")
			assert.Regexp(t, `^  ofga +v1.2.3 *$`, under[1])
			assert.Regexp(t, `^  with OpenFGA +v1.23.0 *$`, under[2])
			assert.Empty(t, strings.TrimSpace(under[3]), "a blank row over the toggle")
			assert.Equal(t, "« hide", strings.TrimSpace(under[4]))
		}
	}
}

// The versions stand under the logo, a blank row between where there is room,
// and always one over the toggle. They outlast the logo but not a section or the
// name of a group.
func TestTheSidebarNamesTheVersions(t *testing.T) {
	for _, tc := range []struct {
		h        int
		versions bool
		under    []string // the rows under the logo
	}{
		{50, true, []string{"", "ofga v1.2.3", "with OpenFGA v1.23.0", "", "« hide"}},
		{31, true, []string{"", "ofga v1.2.3", "with OpenFGA v1.23.0", "", "« hide"}},
		{30, true, []string{"ofga v1.2.3", "with OpenFGA v1.23.0", "", "« hide"}},
		{29, true, nil},
		{21, true, nil},
		{20, false, nil},
	} {
		s := New()
		s.SetSize(174, tc.h)
		s.SetSidebar(groupedNav())
		s.SetBrand("v1.2.3", "v1.23.0")
		rows := sidebarRows(s)
		text := strings.Join(rows, "\n")
		assert.Equalf(t, tc.versions, strings.Contains(text, "v1.2.3"), "%d rows", tc.h)
		assert.Equalf(t, tc.versions, strings.Contains(text, "v1.23.0"), "%d rows", tc.h)
		assert.Containsf(t, text, "VERIFY", "%d rows", tc.h)
		assert.Containsf(t, text, "D1", "%d rows", tc.h)
		first := markRow(rows)
		assert.Equalf(t, tc.under != nil, first >= 0, "%d rows", tc.h)
		if tc.under != nil {
			var under []string
			for _, row := range rows[first+logo.MarkHeight:] {
				under = append(under, strings.Join(strings.Fields(row), " "))
			}
			assert.Equalf(t, tc.under, under, "%d rows", tc.h)
		}
	}

	s := New()
	s.SetSize(174, 40)
	s.SetSidebar(groupedNav())
	s.SetBrand("v0.271.1-0.20261225204020-e27792cf1234+dirty", "")
	rows := strings.Join(sidebarRows(s), "\n")
	assert.Contains(t, rows, "  ofga v0.271.1-0.20261… ", "a long version is cut")
	assert.NotContains(t, rows, "with OpenFGA", "a server that is not known")
	s.SetSidebarMode(SidebarClosed)
	assert.NotContains(t, strings.Join(sidebarRows(s), "\n"), "v0", "the rail has no room")
}

// With the menu open the page recedes, and what is typed into does not, not
// even where the sidebar lies over it.
func TestTheMenuStandsOnTheStatusRow(t *testing.T) {
	for _, tc := range sideShapes {
		for _, h := range []int{32, 26, 20} {
			s := New()
			s.SetSize(tc.w, h)
			s.SetSidebar(groupedNav())
			s.SetSidebarMode(tc.mode)
			s.SetMain("Stores", "body")
			s.SetCommandBar(CommandBar{Input: "typed", Typing: true})
			s.SetMenu(hit.Mark("do:row", "row"))
			rows := strings.Split(stripAnsi(s.View()), "\n")
			require.Len(t, rows, h)
			bar, row := region(t, s, "bar"), region(t, s, "do:row")
			assert.Equalf(t, []int{0, h - 1}, []int{bar.X, bar.Y}, "%s, %d rows", tc.name, h)
			assert.Containsf(t, rows[bar.Y], "› typed", "%s, %d rows", tc.name, h)
			assert.Equalf(t, []int{menuIndent + 1, bar.Y - 2}, []int{row.X, row.Y}, "%s, %d rows: the menu's last row", tc.name, h)
			press, _ := s.Regions().Press(1, 5)
			assert.Equalf(t, "do:menu-outside", press.ID, "%s, %d rows", tc.name, h)
		}
	}
}

// What is typed fits into the bar, with its cursor after it.
func TestTheCommandBarHasRoomForItsInput(t *testing.T) {
	for _, tc := range sideShapes {
		for _, h := range []int{32, 20} {
			s := New()
			s.SetSize(tc.w, h)
			s.SetSidebar(groupedNav())
			s.SetSidebarMode(tc.mode)
			s.SetMain("Stores", "body")
			text := strings.Repeat("x", s.InputWidth()) + "|"
			s.SetCommandBar(CommandBar{Input: text, Typing: true})
			s.SetMenu("row")
			assert.Containsf(t, stripAnsi(s.View()), text, "%s, %d rows", tc.name, h)
		}
	}
}
