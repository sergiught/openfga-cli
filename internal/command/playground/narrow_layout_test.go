package playground

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func narrowTuplesModel(t *testing.T, width int) Model {
	t.Helper()
	configtest.Isolate(t)
	tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: width, Height: 30})
	tm, _ = tm.Update(tuplesLoadedMsg{tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: "organization:openfga", Relation: "owner", Object: "repo:openfga/openfga"}},
		{Key: openfga.TupleKey{User: "user:anne", Relation: "reader", Object: "repo:openfga/other"}},
	}})
	m := tm.(Model)
	m.section, m.focus = secTuples, shell.FocusPanel
	return m
}

// U9: in a narrow window the list keeps the whole width, so identifiers stay on
// one line; tab shows the detail full-width and esc comes back to the list.
func TestNarrowTuplesKeepRowsWholeAndTabShowsDetail(t *testing.T) {
	m := narrowTuplesModel(t, 85)
	list := ansi.Strip(m.viewString())
	if !strings.Contains(list, "repo:openfga/openfga") {
		t.Fatalf("a narrow list row must carry the whole object:\n%s", list)
	}
	if strings.Contains(list, objectHeading) {
		t.Errorf("in a narrow window the detail pane is hidden:\n%s", list)
	}

	tm, _ := m.Update(key("tab"))
	m = tm.(Model)
	detail := ansi.Strip(m.viewString())
	if !strings.Contains(detail, objectHeading) || !strings.Contains(detail, "organization") {
		t.Fatalf("tab must show the detail:\n%s", detail)
	}
	for _, l := range strings.Split(detail, "\n") {
		if strings.HasSuffix(strings.TrimSpace(l), "repo:") || strings.HasSuffix(strings.TrimSpace(l), "open") {
			t.Errorf("an identifier wrapped mid-value: %q", l)
		}
	}

	tm, _ = m.Update(key("esc"))
	m = tm.(Model)
	if m.focus != shell.FocusPanel {
		t.Fatal("esc from the detail must stay in the panel")
	}
	if back := ansi.Strip(m.viewString()); strings.Contains(back, objectHeading) {
		t.Errorf("esc must return to the list:\n%s", back)
	}
}

func TestNarrowDetailEscClosesDetailBeforeClearingFilter(t *testing.T) {
	m := narrowTuplesModel(t, 85)
	m.tuplesList.Model.SetFilterText("anne")
	if !m.tuplesList.FilterApplied() {
		t.Fatal("setup: filter not applied")
	}
	tm, _ := m.Update(key("tab"))
	m = tm.(Model)
	tm, _ = m.Update(key("esc"))
	m = tm.(Model)
	if !m.tuplesList.FilterApplied() {
		t.Error("the first esc closes the detail and leaves the filter alone")
	}
	tm, _ = m.Update(key("esc"))
	m = tm.(Model)
	if m.tuplesList.FilterApplied() {
		t.Error("the next esc clears the filter")
	}
}

func TestWideWindowKeepsTheDetailBesideTheList(t *testing.T) {
	m := narrowTuplesModel(t, 120)
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, objectHeading) {
		t.Errorf("at 120 columns the detail stays beside the list:\n%s", v)
	}
	tm, _ := m.Update(key("tab"))
	if tm.(Model).detailFull {
		t.Error("tab must not open a full-width detail when the split fits")
	}
}

func TestNarrowFooterOffersTabOnlyWhenNarrow(t *testing.T) {
	// A section whose enter does something of its own names tab.
	stores := func(width int) Model {
		m := narrowTuplesModel(t, width)
		m.section = secStores
		return m
	}
	if got := footerStateText(stores(85)); !strings.Contains(got, "tab detail") {
		t.Errorf("narrow footer must offer tab: %q", got)
	}
	if got := footerStateText(stores(120)); strings.Contains(got, "tab detail") {
		t.Errorf("wide footer must not offer tab: %q", got)
	}
	// Tuples' enter opens the detail, so the row says that; tab works too.
	m := narrowTuplesModel(t, 85)
	if got := footerStateText(m); !strings.Contains(got, "↵ open details") {
		t.Errorf("narrow footer must offer the detail: %q", got)
	}
	tm, _ := m.Update(key("tab"))
	if !tm.(Model).detailFull {
		t.Fatal("tab must open the detail")
	}
	got := footerStateText(tm.(Model))
	if !strings.Contains(got, "esc list") || strings.Contains(got, "tab detail") || strings.Contains(got, "open details") {
		t.Errorf("the open detail footer names esc, not the way in: %q", got)
	}
}

func longPathEntry(path string) apilog.Entry {
	e := sampleEntry()
	e.URL = "https://api.example" + path
	e.RespHeaders = http.Header{}
	e.Time = time.Date(2026, 7, 14, 14, 22, 1, 0, time.UTC)
	return e
}

// U12: a long path is cut in the middle, so the endpoint kind at its tail stays.
func TestAPILogRowKeepsTheTailOfALongPath(t *testing.T) {
	path := "/stores/01MA55ABCDEFGHJKMNPQRSGB9Q/authorization-models/01MA55ABCDEFGHJKMNPQRSGB9Q/assertions/01MA55ABCDEFGHJKMNPQRSGB9Q"
	row := ansi.Strip(apiLogRow(longPathEntry(path), 64, 0))
	if !strings.Contains(row, "assertions") || !strings.Contains(row, "01MA55…GB9Q") || !strings.Contains(row, "…") {
		t.Errorf("row must keep the endpoint kind and a whole short ID: %q", row)
	}
}

func TestNarrowAPILogsKeepEndpointKindAtWidth90(t *testing.T) {
	configtest.Isolate(t)
	tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 85, Height: 30})
	m := tm.(Model)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(longPathEntry("/stores/01MA55ABCDEFGHJKMNPQRSGB9Q/authorization-models/01MA55ABCDEFGHJKMNPQRSGB9Q/assertions/01MA55ABCDEFGHJKMNPQRSGB9Q"))
	m.section, m.focus = secAPILogs, shell.FocusPanel
	v := ansi.Strip(m.apiLogsBody())
	if !strings.Contains(v, "assertions") {
		t.Errorf("the endpoint kind must stay visible:\n%s", v)
	}
	if strings.Contains(v, "Req Headers") {
		t.Errorf("the detail is hidden until tab or enter:\n%s", v)
	}
	m2, _ := m.handleSectionKey("enter", key("enter"))
	mm := m2.(Model)
	if !mm.detailFull || !strings.Contains(panelText(mm), "Req Headers") {
		t.Errorf("enter must show the details full width:\n%s", panelText(mm))
	}
	// tab inside the detail still cycles its sections.
	before := mm.apiLogTab
	m3, _ := mm.handleSectionKey("tab", key("tab"))
	if m3.(Model).apiLogTab == before || !m3.(Model).detailFull {
		t.Error("tab inside the API Logs detail cycles its sections")
	}
	// esc returns to the list.
	m4, _ := mm.handleKey(key("esc"))
	if m4.(Model).detailFull {
		t.Error("esc closes the API Logs detail")
	}
}

// Carried from the list-paging fix: API Logs pages by the rows the list shows.
func TestAPILogPageStepIsTheVisibleListRows(t *testing.T) {
	configtest.Isolate(t)
	var entries []apilog.Entry
	for i := 0; i < 60; i++ {
		entries = append(entries, sampleEntry())
	}
	m := apiLogModel(entries...)
	m.focus = shell.FocusPanel
	m.sh.SetSize(140, 30)
	_, h := m.contentSize()
	rows := h - apiLogURLHeaderLines - 1 // the column header takes a row too
	tm, _ := m.handleSectionKey("pgdown", key("pgdown"))
	if got := tm.(Model).apiLogSel; got != rows {
		t.Errorf("pgdown moved %d, the list shows %d rows", got, rows)
	}
}

// The graph shows a cue when it runs off the right edge, ASCII under glyphs off.
func TestGraphMoreCueWhenWiderThanPane(t *testing.T) {
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	tm, _ = tm.Update(modelLoadedMsg{modelID: "m", graph: largeGraph()})
	tm, _ = tm.Update(key("3"))
	m := tm.(Model)
	m.focus = shell.FocusPanel
	icons.Apply(icons.ModeUnicode)
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, "→ scroll") {
		t.Errorf("a graph wider than the pane needs a more cue:\n%s", v)
	}
	icons.Apply(icons.ModeOff)
	v := ansi.Strip(m.viewString())
	if !strings.Contains(v, "-> scroll") || strings.Contains(v, "→ scroll") {
		t.Errorf("glyphs off folds the cue to ASCII:\n%s", v)
	}
	icons.Apply(icons.ModeUnicode)
	m.graphVP.SetXOffset(1 << 20)
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, "← scroll") || strings.Contains(v, "→ scroll") {
		t.Errorf("scrolled to the right end the content hides on the left only:\n%s", v)
	}
	m.graphVP.SetXOffset(1)
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, "← → scroll") {
		t.Errorf("mid-scroll hides content on both sides:\n%s", v)
	}
	icons.Apply(icons.ModeOff)
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, "<- -> scroll") {
		t.Errorf("glyphs off must still name both sides:\n%s", v)
	}
	m.graphVP.SetXOffset(1 << 20)
	if v := ansi.Strip(m.viewString()); !strings.Contains(v, "<- scroll") || strings.Contains(v, "-> scroll") {
		t.Errorf("glyphs off, right end: left cue only:\n%s", v)
	}
	icons.Apply(icons.ModeUnicode)
	m.graphVP.SetWidth(1000)
	m.graphVP.SetXOffset(0)
	if v := ansi.Strip(m.viewString()); strings.Contains(v, "scroll ·") {
		t.Errorf("a graph that fits the pane needs no cue:\n%s", v)
	}
}

// The graph legend at 100 columns wraps whole instead of being clipped.
func TestGraphLegendWrapsAtWidth100(t *testing.T) {
	configtest.Isolate(t)
	tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	tm, _ = tm.Update(modelLoadedMsg{modelID: "m", graph: largeGraph()})
	tm, _ = tm.Update(key("3"))
	m := tm.(Model)
	for _, view := range []int{0, 1} {
		m.graphView = view
		m.graphExpanded = fga.ExpandAll(m.graph) // the marks are in expanded cards
		m.graphVP.SetContent(m.renderGraph())
		w, _ := m.contentSize()
		for _, l := range strings.Split(ansi.Strip(m.graphHeader), "\n") {
			if len([]rune(l)) > w {
				t.Errorf("view %d: legend line wider than the pane (%d): %q", view, w, l)
			}
		}
		h := ansi.Strip(m.graphHeader)
		words := []string{"assigned", "implied", "inherited", "cheap", "costly", "grows with your data"}
		if view == 1 {
			words = []string{"relation", "direct group", "operator", "assigned", "implied", "inherited", "part of a rule"}
		}
		for _, want := range words {
			if !strings.Contains(h, want) {
				t.Errorf("view %d: legend lost %q:\n%s", view, want, h)
			}
		}
		if strings.Contains(h, "…") {
			t.Errorf("view %d: legend clipped with an ellipsis:\n%s", view, h)
		}
	}
}

func TestHelpNamesTabOnlyWhenNarrow(t *testing.T) {
	narrow, wide := narrowTuplesModel(t, 85), narrowTuplesModel(t, 120)
	narrow.section, wide.section = secStores, secStores
	if h := ansi.Strip(narrow.helpBody()); !strings.Contains(h, "show the details full width") {
		t.Errorf("narrow help must name tab:\n%s", h)
	}
	if h := ansi.Strip(wide.helpBody()); strings.Contains(h, "show the details full width") {
		t.Errorf("wide help must not name tab:\n%s", h)
	}
}

// A narrow API Logs list never overruns the pane, whatever the width.
func TestNarrowAPILogListFitsThePane(t *testing.T) {
	for _, width := range []int{40, 60, 70} {
		m := apiLogModel(sampleEntry(), sampleEntry())
		m.sh.SetSize(width, 30)
		w, _ := m.contentSize()
		for _, l := range strings.Split(ansi.Strip(m.apiLogsBody()), "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d: row is %d wide, pane is %d: %q", width, lipgloss.Width(l), w, l)
			}
		}
	}
}

// Narrow, with the full-width detail open, "/" closes the detail and starts the
// filter on the list, so its prompt is visible.
func TestNarrowSlashClosesDetailThenFilters(t *testing.T) {
	m := narrowTuplesModel(t, 85)
	tm, _ := m.Update(key("tab"))
	m = tm.(Model)
	if !m.detailFull {
		t.Fatal("setup: detail not open")
	}
	tm, _ = m.Update(key("/"))
	m = tm.(Model)
	if m.detailFull {
		t.Error("/ must close the full-width detail")
	}
	if !m.tuplesList.SettingFilter() {
		t.Errorf("/ must start the filter; status %q", m.status)
	}
}

// The help's narrow "tab" row applies only to the list in the panel: not under
// sidebar focus, and not over the API Logs detail (where tab cycles sections).
func TestHelpTabRowOnlyWhereItApplies(t *testing.T) {
	const row = "show the details full width"
	m := narrowTuplesModel(t, 85)
	m.section = secStores
	if h := ansi.Strip(m.helpBody()); !strings.Contains(h, row) {
		t.Errorf("panel focus, list showing: want the tab row:\n%s", h)
	}
	m.focus = shell.FocusSidebar
	if h := ansi.Strip(m.helpBody()); strings.Contains(h, row) {
		t.Errorf("sidebar focus must not show the tab row:\n%s", h)
	}
	m.focus = shell.FocusPanel
	m.detailFull = true
	if h := ansi.Strip(m.helpBody()); strings.Contains(h, row) {
		t.Errorf("detail already open must not show the tab row:\n%s", h)
	}
}

// Under glyphs-off the vim help row must not read "insert right normal mode".
func TestHelpEscRowReadsInGlyphsOff(t *testing.T) {
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	m := helpModel(120, 40, secModel)
	m.editorOpen = true
	icons.Apply(icons.ModeOff)
	h := ansi.Strip(m.helpBody())
	if !strings.Contains(h, "insert -> normal mode") {
		t.Errorf("glyphs off: want ASCII arrow:\n%s", h)
	}
	icons.Apply(icons.ModeUnicode)
	if h := ansi.Strip(m.helpBody()); !strings.Contains(h, "insert → normal mode") {
		t.Errorf("unicode: want the arrow:\n%s", h)
	}
}

// A cut next to an already shortened ID must not leave two ellipses in a row.
func TestAPILogRowNeverDoublesTheEllipsis(t *testing.T) {
	path := "/stores/01MA55ABCDEFGHJKMNPQRS18YB/authorization-models"
	for w := 24; w <= 70; w++ {
		for _, scroll := range []int{0, 3} {
			if row := ansi.Strip(apiLogRow(longPathEntry(path), w, scroll)); strings.Contains(row, "……") {
				t.Errorf("width %d scroll %d: double ellipsis in %q", w, scroll, row)
			}
		}
	}
}

// In the narrow full-width detail the row actions still act on the hidden list
// row, so the footer names them; API Logs adds the entry-moving keys.
func TestNarrowDetailFooterListsRowActions(t *testing.T) {
	join := func(m Model) string {
		acts, _ := m.footerActions()
		var out []string
		for _, a := range acts {
			out = append(out, a.Key+" "+a.Label)
		}
		return strings.Join(out, " | ") + " || " + strings.Join(offered(m), " | ")
	}
	configtest.Isolate(t)
	for sec, want := range map[section][]string{
		secProfiles: {"↑↓ move", "↵ switch", "a add", "e edit", "d delete", "esc list"},
		secStores:   {"↑↓ move", "↵ see model", "a add", "d delete", "esc list"},
	} {
		tm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 70, Height: 30})
		m := tm.(Model)
		m.section, m.focus, m.detailFull = sec, shell.FocusPanel, true
		// Switch is offered on a profile that is not the active one.
		m.cli.Config.Set("other", config.Profile{APIURL: "https://other.example"})
		m.populateProfiles()
		m.profilesList.SelectID("other")
		if !m.detailShown() {
			t.Fatalf("section %v: fixture does not show the detail", sec)
		}
		got := join(m)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("section %v footer lacks %q: %s", sec, w, got)
			}
		}
	}
	m := apiLogModel(sampleEntry(), sampleEntry())
	m.focus, m.detailFull = shell.FocusPanel, true
	m.sh.SetSize(70, 30)
	if !m.detailShown() {
		t.Fatal("API Logs fixture does not show the narrow detail")
	}
	acts, _ := m.footerActions()
	var got []string
	for _, a := range acts {
		got = append(got, a.Key+" "+a.Label)
	}
	for _, w := range []string{"↑↓ entry", "tab section", "x clear"} {
		if !slices.Contains(got, w) {
			t.Errorf("API Logs narrow detail footer lacks %q: %v", w, got)
		}
	}
}
