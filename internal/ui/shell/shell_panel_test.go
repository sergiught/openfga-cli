package shell

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// block is h rows of w cells.
func block(cell string, w, h int) string {
	return strings.TrimSuffix(strings.Repeat(strings.Repeat(cell, w)+"\n", h), "\n")
}

func buttons() []widget.Button {
	return []widget.Button{{Label: "Check", Key: "c"}, {Label: "Copy", Key: "y"}, {Label: "Delete", Key: "d", Danger: true}}
}

// panelled is a framed shell with a panel of n numbered rows and buttons.
func panelled(w, h, n int) (*Shell, *Panel) {
	s := framed(w, h)
	body := make([]string, n)
	for i := range body {
		body[i] = fmt.Sprintf("PANEL%02d", i)
	}
	p := &Panel{Title: "Selected tuple", Body: strings.Join(body, "\n"), Buttons: buttons(), After: "ALSO", Closable: true}
	s.SetPanel(p)
	s.SetMain("Tuples", "BODYCELL")
	return s, p
}

// region is where id is in the last View, which must have it.
func region(t *testing.T, s *Shell, id string) hit.Rect {
	t.Helper()
	r, ok := s.Regions().Find(id)
	require.Truef(t, ok, "%s is not drawn", id)
	return r
}

// cell is what is drawn on the cells of r's first row.
func cell(rows []string, r hit.Rect) string { return ansi.Cut(rows[r.Y], r.X, r.X+r.W) }

func TestTheTitleRowGivesUpInOrder(t *testing.T) {
	const sub = "who has which relation to what"
	titled := func(w int) (*Shell, string) {
		s := framed(w, 30)
		s.SetSidebarMode(SidebarClosed)
		s.SetMainSubtitle(sub)
		s.SetTop("", "", "64")
		s.SetMainFilter(func(int) string { return "" })
		s.SetMainActions([]widget.Button{{Label: "Add", Key: "a"}, {Label: "Export", Key: "e"}, {Label: "Refresh", Key: "r"}})
		rows := view(s)
		bx, by := s.MainBodyOrigin()
		require.Equalf(t, "BODYCELL", ansi.Cut(rows[by], bx, bx+8), "%d columns: the body starts under one title row", w)
		return s, rows[by-2]
	}
	has := func(s *Shell, id string) bool { _, ok := s.Regions().Find(id); return ok }

	seen := map[string]int{}
	for w := 120; w >= 24; w-- {
		s, row := titled(w)
		assert.LessOrEqualf(t, ansi.StringWidth(row), w, "%d columns", w)
		assert.Containsf(t, row, "Tuples  64", "%d columns: the count stays by the title", w)
		field, ok := s.Regions().Find("key:/")
		require.Truef(t, ok, "%d columns: no filter field", w)
		n := 0
		for _, id := range []string{"key:a", "key:e", "key:r"} {
			if has(s, id) {
				n++
			}
		}
		// From the right end.
		assert.Equalf(t, n > 1, has(s, "key:e"), "%d columns", w)
		assert.Equalf(t, n > 0, has(s, "key:a"), "%d columns", w)
		full := strings.Contains(row, sub)
		shrunk := field.W == filterKey
		if full {
			assert.Equalf(t, filterWidth, field.W, "%d columns: the subtitle goes before the field narrows", w)
			assert.Equalf(t, 3, n, "%d columns", w)
		}
		if n < 3 {
			assert.Truef(t, shrunk, "%d columns: the field shrinks before a button goes", w)
		}
		if shrunk {
			seen["shrunk"]++
		}
		if full {
			seen["subtitle"]++
		}
		if n < 3 {
			seen["dropped"]++
		}
	}
	assert.Len(t, seen, 3, "every stage was met: %v", seen)

	s, row := titled(110)
	assert.Contains(t, row, "/ filter")
	assert.True(t, strings.HasSuffix(strings.TrimRight(row, " "), "Refresh"), row)
	assert.Equal(t, " / filter", strings.TrimRight(cell(view(s), region(t, s, "key:/")), " "))
}

func TestAFilterTermStaysReadableInTheTitleRow(t *testing.T) {
	s := framed(50, 30)
	s.SetSidebarMode(SidebarClosed)
	s.SetTop("", "", "1 of 64")
	s.SetMainFilter(func(w int) string { return ansi.Truncate("/ ann", w, "…") })
	s.SetMainActions([]widget.Button{{Label: "Add", Key: "a"}, {Label: "Export", Key: "e"}, {Label: "Refresh", Key: "r"}})
	rows := view(s)
	assert.Contains(t, cell(rows, region(t, s, "key:/")), "/ ann")
}

func TestThePanelStandsBesideTheList(t *testing.T) {
	s, p := panelled(150, 42, 3)
	require.True(t, s.SideBySide())
	lw, lh := s.ListSize()
	s.SetMain("Tuples", hit.Area("list:x", block("L", lw, lh)))
	rows := view(s)

	list, panel := region2(t, s, "list:x"), region2(t, s, "panel")
	assert.Equal(t, hit.Rect{X: SidebarWidth + 1, Y: 4, W: lw, H: lh}, list)
	assert.Equal(t, 49, panel.W, "two fifths of the content")
	assert.Equal(t, 150, panel.X+panel.W, "to the window's edge")
	assert.Equal(t, list.X+list.W+1, panel.X)
	assert.Equal(t, 4, panel.Y)

	text := strings.Join(rows, "\n")
	for _, want := range []string{"Selected tuple ╱", "PANEL00", "PANEL02", "Check", "Delete", "ALSO", "×"} {
		assert.Contains(t, text, want)
	}
	assert.Less(t, strings.Index(text, "PANEL02"), strings.Index(text, "Check"))
	assert.Less(t, strings.Index(text, "Check"), strings.Index(text, "ALSO"))
	assert.Subset(t, s.Regions().IDs(), []string{"do:close-panel", "key:c", "key:y", "key:d"})
	assert.Zero(t, s.PanelMaxScroll(p))
	_, ok := s.Regions().Find("scrollbar:panel")
	assert.False(t, ok)

	s.SetPanel(nil)
	w, h := s.ListSize()
	mw, mh := s.MainSize()
	assert.Equal(t, [2]int{mw, mh}, [2]int{w, h})
	assert.NotContains(t, strings.Join(view(s), "\n"), "PANEL00")
}

// region2 is where an area is: the cells around which it answers.
func region2(t *testing.T, s *Shell, id string) hit.Rect {
	t.Helper()
	w, h := s.width, s.height
	r := hit.Rect{X: w, Y: h}
	x1, y1 := 0, 0
	for y := range h {
		for x := range w {
			if a, ok := s.Regions().Area(x, y); ok && a.ID == id {
				r.X, r.Y = min(r.X, x), min(r.Y, y)
				x1, y1 = max(x1, x+1), max(y1, y+1)
			}
		}
	}
	require.Positivef(t, x1, "no area %s", id)
	r.W, r.H = x1-r.X, y1-r.Y
	return r
}

func TestThePanelScrolls(t *testing.T) {
	s, p := panelled(150, 30, 60)
	_, h := s.PanelSize()
	// The rows, a blank, the buttons, a blank and what follows them.
	assert.Equal(t, 64-h, s.PanelMaxScroll(p))
	text := func() string { return strings.Join(view(s), "\n") }
	assert.Contains(t, text(), "PANEL00")
	assert.NotContains(t, text(), "Check")
	bar := region2(t, s, "scrollbar:panel")
	assert.Equal(t, 1, bar.W)
	assert.Equal(t, h, bar.H)
	assert.Equal(t, 149, bar.X)

	p.Scroll = 1000
	got := text()
	assert.NotContains(t, got, "PANEL00")
	assert.Contains(t, got, "ALSO")
	assert.Contains(t, got, "Check")
	assert.Contains(t, got, "Selected tuple", "the heading stays")
	assert.Zero(t, s.PanelMaxScroll(nil))
}

func TestANarrowPanelCoversTheList(t *testing.T) {
	s, p := panelled(80, 24, 3)
	s.SetMain("Tuples", hit.Mark("row:x:0", "BODYCELL"))
	require.False(t, s.SideBySide())
	rows := view(s)
	assert.NotContains(t, strings.Join(rows, "\n"), "BODYCELL")
	_, ok := s.Regions().Find("row:x:0")
	assert.False(t, ok)
	panel := region2(t, s, "panel")
	assert.Equal(t, RailWidth, panel.X)
	assert.Equal(t, 80-RailWidth, panel.W)
	w, h := s.PanelSize()
	assert.Equal(t, 80-RailWidth-4, w)
	assert.Positive(t, h)
	assert.Contains(t, rows[1], "Tuples", "the title row stays")

	p.Closable = false
	view(s)
	_, ok = s.Regions().Find("do:close-panel")
	assert.False(t, ok)
}

func TestAFocusedPanelSaysSoWithoutColour(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()); icons.Apply(icons.ModeNerdFont) })
	mono, ok := theme.Get("mono")
	require.True(t, ok)
	style.Apply(mono)
	s, p := panelled(150, 30, 1)
	at := func() string {
		rows := view(s)
		r := region2(t, s, "panel")
		return ansi.Cut(rows[r.Y+1], r.X, r.X+4) // under a blank row
	}
	assert.Equal(t, "│ Se", at(), "a line parts it from the list")
	p.Focused = true
	assert.Equal(t, "│▎Se", at())
	icons.Apply(icons.ModeOff)
	assert.Equal(t, "||Se", at())
	assert.Contains(t, strings.Join(view(s), "\n"), "x")
	assert.NotContains(t, strings.Join(view(s), "\n"), "×")
}

func TestDialogButtonsAreTheLastRowAboveTheFooter(t *testing.T) {
	s := framed(100, 30)
	body := block("b", 4, 80)
	s.SetDialog("Delete this tuple?", body)
	s.SetDialogFooter("y delete · esc cancel")
	s.SetDialogButtons([]widget.Button{{Label: "Delete", Key: "y", Main: true, Danger: true}, {Label: "Cancel", ID: "key:esc"}})
	for _, tc := range []struct{ scroll, footer int }{
		{0, 1},                       // "63 more" makes it too long to stand beside the buttons
		{s.DialogMaxScroll(body), 0}, // it fits left of them
	} {
		s.SetDialogScroll(tc.scroll)
		rows := view(s)
		del, cancel := region(t, s, "key:y"), region(t, s, "key:esc")
		assert.Equal(t, del.Y, cancel.Y)
		assert.Contains(t, ansi.Cut(rows[del.Y+tc.footer], 0, del.X), "y delete")
		assert.Contains(t, rows[del.Y+3], "╰", "a blank row under both")
		assert.Empty(t, strings.Trim(ansi.Cut(rows[del.Y+2], 20, 80), " │"))
		// At the far end: their margin, the box's padding and its border follow.
		assert.Equal(t, "    │", ansi.Cut(rows[cancel.Y], cancel.X+cancel.W, cancel.X+cancel.W+5))
	}
	assert.Positive(t, s.DialogMaxScroll(body))

	box := region2(t, s, "scroll:dialog")
	dx, dy := s.dialogOrigin(box.W, box.H)
	assert.Equal(t, [2]int{dx, dy}, [2]int{box.X, box.Y})
	h, ok := s.Regions().Press(box.X-1, box.Y)
	require.True(t, ok)
	assert.Equal(t, "do:dialog-outside", h.ID)
	_, ok = s.Regions().Press(box.X+2, box.Y+1)
	assert.False(t, ok, "a press on the card's blank cells does nothing")

	s.SetDialog("Pick", "one")
	view(s)
	_, ok = s.Regions().Find("key:y")
	assert.False(t, ok, "the buttons go with their dialog")
}

// buttonsIn are as many buttons as fill rows rows of w cells.
func buttonsIn(rows, w int) []widget.Button {
	var bs []widget.Button
	for i := 0; ; i++ {
		next := append(bs, widget.Button{Label: "Button", ID: fmt.Sprintf("do:b%d", i)})
		if lipgloss.Height(widget.ButtonRow(next, w, 1)) > rows {
			return bs
		}
		bs = next
	}
}

// pressableIn asserts that the box fits the body area and every button in it is
// on screen and answers.
func pressableIn(t *testing.T, s *Shell, bs []widget.Button, at string) {
	t.Helper()
	assert.LessOrEqualf(t, lipgloss.Height(s.renderDialog()), s.bodyHeight(), "%s: the box", at)
	s.View()
	for _, b := range bs {
		r, ok := s.Regions().Find(b.ID)
		if assert.Truef(t, ok, "%s: %s is not drawn", at, b.ID) {
			h, ok := s.Regions().Press(r.X, r.Y)
			assert.Truef(t, ok && h.ID == b.ID, "%s: %s does not answer", at, b.ID)
		}
	}
}

func TestADialogCountsItsButtonsAndFooter(t *testing.T) {
	footers := map[string]string{"none": "", "short": "esc cancel", "long": strings.Repeat("y delete the tuple · ", 6) + "esc cancel"}
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}, {40, 10}} {
		for _, wide := range []bool{false, true} {
			for rows := 1; rows <= 2; rows++ {
				for name, footer := range footers {
					s := framed(size[0], size[1])
					set := s.SetDialog
					if wide {
						set = s.SetWideDialog
					}
					w, _ := s.DialogSize()
					if wide {
						w, _ = s.WideDialogSize()
					}
					bs := buttonsIn(rows, w)
					rw, rh := s.DialogRoom(bs, footer, wide)
					at := fmt.Sprintf("%v wide=%v rows=%d footer=%s", size, wide, rows, name)
					require.Equal(t, w, rw, at)

					body := block("d", rw, rh)
					set("Title", body)
					s.SetDialogFooter(footer)
					s.SetDialogButtons(bs)
					assert.Zerof(t, s.DialogMaxScroll(body), "%s: a body of %d rows scrolls", at, rh)
					pressableIn(t, s, bs, at)
					after, ah := s.DialogRoom(bs, footer, wide)
					assert.Equalf(t, [2]int{rw, rh}, [2]int{after, ah}, "%s: the answer changes with the dialog set", at)

					long := block("d", rw, 90)
					set("Title", long)
					s.SetDialogFooter(footer)
					s.SetDialogButtons(bs)
					assert.Positive(t, s.DialogMaxScroll(long), at)
					pressableIn(t, s, bs, at+" long body")
				}
			}
		}
	}
}

func TestADialogNeverOutgrowsTheBodyArea(t *testing.T) {
	s := framed(40, 10)
	title := strings.Repeat("a long title ", 6)
	for rows := 1; rows <= 5; rows++ {
		bs := buttonsIn(rows, 30)
		s.SetDialog(title, block("d", 10, 40))
		s.SetDialogFooter(strings.Repeat("y delete · ", 9))
		s.SetDialogButtons(bs)
		pressableIn(t, s, bs, fmt.Sprintf("%d button rows", rows))
		assert.Contains(t, strings.Join(view(s), "\n"), "dddddddddd", "a row of the body stays")
	}
}

// Where there is room the footer and the whole title stay.
func TestADialogKeepsItsFooterWhereItFits(t *testing.T) {
	s := framed(40, 10)
	s.SetDialog("Delete this tuple from the store?", "sure")
	s.SetDialogFooter("esc cancel")
	s.SetDialogButtons(buttons())
	got := strings.Join(view(s), "\n")
	for _, want := range []string{"Delete this tuple", "store?", "sure", "Check", "esc cancel"} {
		assert.Contains(t, got, want)
	}
}

// shared is what a and b both have.
func shared(a, b map[string]bool) []string {
	var both []string
	for c := range a {
		if b[c] {
			both = append(both, c)
		}
	}
	return both
}

func TestAMenuIsNotDrawnUnderADialog(t *testing.T) {
	s := framed(150, 42)
	s.SetMenu("MENUROW")
	s.SetDialog("Ask", "sure?")
	assert.NotContains(t, strings.Join(view(s), "\n"), "MENUROW")
}

func TestThePanelHeadingStartsWithTheList(t *testing.T) {
	for _, h := range []int{24, 29, 30, 42} {
		s, _ := panelled(150, h, 3)
		rows := view(s)
		_, by := s.MainBodyOrigin()
		assert.Containsf(t, rows[by], "BODYCELL", "%d rows", h)
		at := by
		if h >= tallHeight {
			at++ // the panel's surface starts with the list, its heading a row in
		}
		assert.Containsf(t, rows[at], "Selected tuple", "%d rows", h)
		assert.Equalf(t, by, region2(t, s, "panel").Y, "%d rows", h)
	}
}

func TestTheMenuStandsOverTheCommandBar(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}, {40, 10}} {
		s := framed(size[0], size[1])
		s.SetStatus(Status{Keys: []string{"↵ run", "esc close"}})
		w, h := s.MenuSize()
		s.SetMenu(hit.Mark("row:menu:0", "FIRSTROW") + "\n" + block("m", w+9, h+9))
		rows := view(s)
		first := region(t, s, "row:menu:0")
		bar := region(t, s, "bar")
		assert.Equalf(t, bar.X+menuIndent+1, first.X, "%v: near the start of what is typed", size)
		assert.Equalf(t, "╰", ansi.Cut(rows[bar.Y-1], first.X-1, first.X), "%v: the card sits on the bar", size)
		assert.Equalf(t, bar.Y-1-h, first.Y, "%v", size)

		outside, ok := s.Regions().Press(size[0]-1, 0)
		require.True(t, ok)
		assert.Equal(t, "do:menu-outside", outside.ID)
		_, ok = s.Regions().Press(first.X+w-1, first.Y+1)
		assert.False(t, ok, "nothing under the menu answers")
		s.Regions().Find("key:enter")
		assert.Contains(t, s.Regions().IDs(), "key:esc", "the status row works")

		s.SetMenu("")
		view(s)
		_, ok = s.Regions().Find("do:menu-outside")
		assert.False(t, ok)
	}
}

// The menu is what counts while it is open: the screen above the command bar
// recedes, as under a dialog. The bar and the keys stay.
func TestTheMenuDimsTheScreenAboveTheCommandBar(t *testing.T) {
	s, _ := panelled(150, 42, 3)
	s.SetStatus(Status{Keys: []string{"↵ run", "esc close"}})
	plain := strings.Split(s.View(), "\n")
	s.SetMenu("MENUROW")
	rows := strings.Split(s.View(), "\n")
	field := region(t, s, "bar")
	bar := field.Y

	colours := func(rows []string) map[string]bool {
		found := map[string]bool{}
		for _, c := range regexp.MustCompile(`[34]8;2;\d+;\d+;\d+`).FindAllString(strings.Join(rows, ""), -1) {
			found[c] = true
		}
		return found
	}
	above := rows[:bar-3] // the menu is its row and its border
	assert.Empty(t, shared(colours(above), colours(plain[:bar])), "nothing keeps its colour")
	for y, row := range above {
		assert.Equal(t, strings.TrimSpace(ansi.Strip(plain[y])), strings.TrimSpace(ansi.Strip(row)), "row %d can still be seen", y)
	}
	was, is := drawn(strings.Join(plain, "\n")), drawn(strings.Join(rows, "\n"))
	for y := bar; y < 42; y++ {
		for x := range 150 {
			lit := y == 41 || x >= field.X && x < field.X+field.W
			if a, b := was.CellAt(x, y), is.CellAt(x, y); lit {
				require.Equalf(t, a.Style, b.Style, "the bar and the keys stay lit: %d, %d", x, y)
			} else if a.Style.Bg != nil {
				require.NotEqualf(t, a.Style.Bg, b.Style.Bg, "what is beside the bar does not: %d, %d", x, y)
			}
		}
	}

	s.SetSize(80, 24)
	s.SetSidebarMode(SidebarOver)
	require.Equal(t, SidebarOver, s.SidebarShown())
	s.SetMenu("")
	plain = strings.Split(s.View(), "\n")
	s.SetMenu("MENUROW")
	rows = strings.Split(s.View(), "\n")
	bar = region(t, s, "bar").Y
	assert.Empty(t, shared(colours(rows[:bar-3]), colours(plain[:bar])), "nor does a sidebar over the section stand out")
	assert.Contains(t, s.Regions().IDs(), "key:esc", "the status row works beside it")
}

func TestADialogAndAToastLieOverThePanelAndTheMenu(t *testing.T) {
	s, _ := panelled(150, 30, 3)
	s.SetMenu(block("m", 60, 20))
	s.SetDialog("Ask", block("d", 40, 10))
	s.SetDialogButtons([]widget.Button{{Label: "Close", ID: "key:esc"}})
	s.SetToast("TOAST")
	text := strings.Join(view(s), "\n")
	assert.Contains(t, text, "Ask")
	assert.Contains(t, text, "TOAST")
	ids := s.Regions().IDs()
	assert.Contains(t, ids, "do:dialog-outside")
	for _, under := range []string{"do:menu-outside", "do:close-panel", "key:c", "bar"} {
		assert.NotContains(t, ids, under)
	}
}

// What a caller sizes its content by is what is then drawn, at every size.
func TestSizesAgreeWithWhatIsDrawn(t *testing.T) {
	// One each side of where the layout changes, and the sizes it is drawn for.
	widths := []int{40, 41, 70, 71, 72, 73, 75, 76, 77, 80, 107, 108, 109, 110, 125, 126, 127, 145, 146, 147, 150, 193, 194, 195, 200}
	heights := []int{10, 11, 16, 23, 24, 25, 29, 30, 31, 42, 60}
	for _, w := range widths {
		for _, h := range heights {
			s := framed(w, h)
			at := fmt.Sprintf("%dx%d", w, h)

			pw, ph := s.PanelSize()
			p := &Panel{Title: "T", Closable: true, Body: hit.Mark("row:p:0", block("p", pw, ph))}
			s.SetPanel(p)
			require.Zero(t, s.PanelMaxScroll(p), at)
			lw, lh := s.ListSize()
			s.SetMain("Tuples", hit.Mark("row:l:0", block("l", lw, lh)))
			s.View()
			require.Equal(t, hit.Rect{W: pw, H: ph}, sized(t, s, "row:p:0"), "%s panel", at)
			list, ok := s.Regions().Find("row:l:0")
			require.Equal(t, s.SideBySide(), ok, "%s: the list shows beside the panel only", at)
			if ok {
				require.Equal(t, [2]int{lw, lh}, [2]int{list.W, list.H}, "%s list", at)
			}
			p.Body += "\nmore"
			require.Equal(t, 1, s.PanelMaxScroll(p), at)

			// The menu and the dialog are drawn whole over the frame, so their
			// own boxes say what View shows, at a fraction of the cost.
			mw, mh := s.MenuSize()
			s.SetMenu(hit.Mark("row:m:0", block("m", mw, mh)))
			menu := s.renderMenu()
			require.Equal(t, hit.Rect{W: mw, H: mh}, sizedIn(t, menu, "row:m:0"), "%s menu", at)
			require.LessOrEqual(t, lipgloss.Width(menu), w, "%s menu", at)
			require.LessOrEqual(t, lipgloss.Height(menu), h-bottomRows-topRows, "%s menu", at)

			dw, dh := s.DialogSize()
			body := hit.Mark("row:d:0", block("d", dw, dh))
			s.SetDialog("Title", body)
			s.SetDialogButtons([]widget.Button{{Label: "Close", ID: "key:esc"}})
			require.Zero(t, s.DialogMaxScroll(body), at)
			dlg := s.renderDialog()
			require.Equal(t, hit.Rect{W: dw, H: dh}, sizedIn(t, dlg, "row:d:0"), "%s dialog", at)
			sizedIn(t, dlg, "key:esc")
			require.LessOrEqual(t, lipgloss.Width(dlg), w, "%s dialog", at)
			require.LessOrEqual(t, lipgloss.Height(dlg), s.bodyHeight(), "%s dialog", at)
		}
	}
}

// sizedIn is the size of a region of one layer.
func sizedIn(t *testing.T, layer, id string) hit.Rect {
	t.Helper()
	_, regions := hit.Scan(layer, "", nil)
	r, ok := regions.Find(id)
	require.Truef(t, ok, "%s is not drawn", id)
	return hit.Rect{W: r.W, H: r.H}
}

// sized is the size of a region of the frame.
func sized(t *testing.T, s *Shell, id string) hit.Rect {
	t.Helper()
	r := region(t, s, id)
	return hit.Rect{W: r.W, H: r.H}
}

// Every size and kind of theme: the frame fits and no marker is left in it.
func TestPanelMenuAndDialogFitTheWindow(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()); icons.Apply(icons.ModeNerdFont) })
	mono, ok := theme.Get("mono")
	require.True(t, ok)
	for name, apply := range map[string]func(){
		"colour":     func() { style.Apply(theme.Default()); icons.Apply(icons.ModeNerdFont) },
		"mono":       func() { style.Apply(mono); icons.Apply(icons.ModeNerdFont) },
		"glyphs off": func() { style.Apply(theme.Default()); icons.Apply(icons.ModeOff) },
	} {
		apply()
		for _, size := range [][2]int{{150, 42}, {110, 30}, {80, 24}, {70, 24}, {40, 10}} {
			for _, over := range []string{"panel", "menu"} {
				s, _ := panelled(size[0], size[1], 50)
				s.SetMainFilter(func(int) string { return "" })
				s.SetMainActions(buttons())
				if over == "menu" {
					s.SetMenu(block("m", 200, 100))
				}
				out := s.View()
				at := fmt.Sprintf("%s %v %s", name, size, over)
				rows := strings.Split(out, "\n")
				assert.Lenf(t, rows, size[1], at)
				for _, row := range rows {
					assert.LessOrEqualf(t, ansi.StringWidth(row), size[0], at)
				}
				assert.Equalf(t, hit.Strip(out), out, "%s: a marker is left", at)
			}
		}
	}
}

// The main title gives up the focused colour while the panel has the keys. At
// rest it has it, as the panel's title does.
func TestAFocusedPanelTakesTheTitleColour(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	mono, ok := theme.Get("mono")
	require.True(t, ok)
	for name, th := range map[string]theme.Theme{"default": theme.Default(), "mono": mono} {
		style.Apply(th)
		s, p := panelled(150, 30, 1)
		s.SetFocus(FocusPanel)
		lit := style.Gradient("Tuples")
		if name == "mono" {
			lit = lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("Tuples")
		}
		assert.Contains(t, s.View(), lit, "%s: the list has the keys", name)

		p.Focused = true
		assert.NotContains(t, s.View(), lit, "%s: the panel has the keys", name)
		if name == "mono" {
			assert.Contains(t, s.View(), lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("Selected tuple"), "mono: the panel's title is the bold one")
			p.Focused = false
			assert.NotContains(t, s.View(), lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("Selected tuple"), "mono: and only while it has the keys")
		}
	}
}
