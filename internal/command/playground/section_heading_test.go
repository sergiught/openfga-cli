package playground

import (
	"strings"
	"testing"

	bubbleslist "charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
)

// paneRows is the main pane as drawn from its title row down, without colour.
func paneRows(m Model) []string {
	bx, by := m.sh.MainBodyOrigin()
	rows := strings.Split(ansi.Strip(m.viewString()), "\n")[by-2:]
	for i := range rows {
		rows[i] = ansi.Cut(rows[i], bx, m.width)
	}
	return rows
}

// columns cuts a row into the list's part and the detail's.
func columns(row string, lw int) (list, detail string) {
	return strings.TrimRight(ansi.Cut(row, 0, lw), " "), strings.TrimSpace(ansi.Cut(row, lw+1, 1000))
}

func typed(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		m, _ = send(t, m, key(k))
	}
	return m
}

// logsModel is a playground on the API Logs section with one request recorded.
func logsModel(t *testing.T, w int) Model {
	t.Helper()
	m := twoRowsEach(t, w)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry())
	m = sectionOf(m, secAPILogs)
	m.refreshAPILogVP()
	return m
}

// A list and the panel beside it stand under one title row and a row of air,
// and the panel is headed on the list's first row.
func TestListAndDetailStartTogether(t *testing.T) {
	models := map[string]Model{"api logs": logsModel(t, 150)}
	for name, sec := range listSections {
		models[name] = sectionOf(twoRowsEach(t, 150), sec)
	}
	want := map[string]string{
		"tuples": "Selected tuple", "changes": "Selected change", "assertions": "Selected assertion", "api logs": "POST /",
	}
	for name, m := range models {
		t.Run(name, func(t *testing.T) {
			w, _ := m.contentSize()
			lw := w
			rows := paneRows(m)
			if !strings.HasPrefix(rows[0], sectionNames[m.section]) {
				t.Errorf("title row = %q", rows[0])
			}
			if air := strings.TrimSpace(rows[1]); air != "" {
				t.Errorf("a row of air stands under the title: %q", air)
			}
			left, right := columns(rows[2], lw)
			if left == "" || !strings.HasPrefix(right, want[name]) {
				t.Errorf("first row = %q | %q, want the panel headed %q", left, right, want[name])
			}
		})
	}
}

// Nothing beside the list, nothing named beside it.
func TestHeadingNamesNoDetailWithoutOne(t *testing.T) {
	m := sectionOf(twoRowsEach(t, 150), secTuples)
	m.viewString()
	for name, m := range map[string]Model{
		"compact":         typed(t, m, "v"),
		"another section": sectionOf(m, secModel),
		"no rows":         func() Model { n := m; n.tuples = nil; return n }(),
	} {
		if body := strings.Join(paneRows(m), "\n"); strings.Contains(body, "Selected") {
			t.Errorf("%s: a detail is named:\n%s", name, body)
		}
	}
}

// In a narrow window the panel has the pane to itself, under the section's own
// title.
func TestNarrowPanelStandsUnderTheSectionTitle(t *testing.T) {
	m := sectionOf(twoRowsEach(t, 85), secTuples)
	m.tuplesList.Model.SetFilterText("a")
	m = typed(t, m, "tab")
	if !m.detailShown() {
		t.Fatal("tab should open the panel")
	}
	rows := paneRows(m)
	if !strings.HasPrefix(rows[0], "Tuples") || !strings.Contains(rows[2], "Selected tuple") {
		t.Errorf("heading = %q, %q", rows[0], rows[2])
	}
}

// While a filter is typed or in force it stands in the heading; the rows below
// do not move.
func TestFilterStandsInTheHeading(t *testing.T) {
	for _, w := range []int{150, 90} {
		m := sectionOf(twoRowsEach(t, w), secTuples)
		if head := paneRows(m)[0]; strings.Contains(head, "filter:") {
			t.Errorf("width %d: heading before filtering = %q", w, head)
		}
		m = typed(t, m, "/", "b", "o", "b")
		m.tuplesList.Model.SetFilterText("bob") // the list matches in the background
		m.tuplesList.Model.SetFilterState(bubbleslist.Filtering)
		for _, state := range []string{"typing", "applied"} {
			rows := paneRows(m)
			if !strings.HasPrefix(rows[0], "Tuples") || !strings.Contains(rows[0], "filter: bob") {
				t.Errorf("width %d, %s: heading = %q", w, state, rows[0])
			}
			if !strings.Contains(rows[0], "1 of 2 tuples") {
				t.Errorf("width %d, %s: heading should count what is left: %q", w, state, rows[0])
			}
			if !strings.Contains(rows[2], "user:bob") {
				t.Errorf("width %d, %s: first row = %q", w, state, rows[2])
			}
			if state == "typing" {
				m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
			}
		}
		m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
		if head := paneRows(m)[0]; strings.Contains(head, "filter:") {
			t.Errorf("width %d: heading after esc = %q", w, head)
		}
	}
}

// At the cap the title says how much is loaded and points at the server filter.
// While "/" shares the row the title keeps the cap.
func TestCappedTitleMakesRoomForTheFilter(t *testing.T) {
	for _, w := range []int{150, 110, 80} {
		m := sectionOf(twoRowsEach(t, w), secTuples)
		m.tuplesCapped = true
		head := paneRows(m)[0]
		// At 110 the list column is narrower than the hint, which shares it with "/".
		hint := "— press f to narrow"
		if w == 110 {
			hint = "— press f to"
		}
		if !strings.HasPrefix(head, "Tuples ▸ first 500 "+hint) {
			t.Errorf("width %d: heading = %q", w, head)
		}
		m.tuplesList.Model.SetFilterText("bob")
		for _, state := range []bubbleslist.FilterState{bubbleslist.Filtering, bubbleslist.FilterApplied} {
			m.tuplesList.Model.SetFilterState(state)
			if head := paneRows(m)[0]; !strings.HasPrefix(head, "Tuples ▸ first 500") || !strings.Contains(head, "filter: bob") {
				t.Errorf("width %d, %s: heading = %q", w, state, head)
			}
		}
	}
}

// The footer names the filter keys. Around 80 columns it has no room for them,
// so there the heading does.
func TestHeadingNamesTheFiltersTheFooterCannot(t *testing.T) {
	for name, want := range map[string]string{
		"tuples": "f server filter", "stores": "/ filter", "changes": "", "profiles": "/ filter", "assertions": "/ filter",
	} {
		m := sectionOf(twoRowsEach(t, 80), listSections[name])
		view := ansi.Strip(m.viewString())
		foot := lastNonEmptyLine(view)
		head := paneRows(m)[0]
		if !strings.Contains(head, want) || (want == "" && !strings.Contains(foot, "/ filter")) {
			t.Errorf("%s: heading = %q, want %q; footer = %q", name, head, want, foot)
		}
		wide := paneRows(sectionOf(twoRowsEach(t, 150), listSections[name]))[0]
		if strings.Contains(wide, "f server filter") {
			t.Errorf("%s: wide heading = %q, want the filter keys left to the footer", name, wide)
		}
		// The title stands over the list alone, so the subtitle takes this much.
		// Assertions has two title buttons, which leave the subtitle no room.
		if roomy := paneRows(sectionOf(twoRowsEach(t, 250), listSections[name]))[0]; name != "assertions" && !strings.Contains(roomy, sectionSubtitles[listSections[name]]) {
			t.Errorf("%s: heading with room = %q, want the subtitle", name, roomy)
		}
	}
	empty := sectionOf(twoRowsEach(t, 80), secTuples)
	empty.tuples = nil
	empty.populateTuples()
	if head := paneRows(empty)[0]; strings.Contains(head, "/ filter") {
		t.Errorf("nothing to filter, yet the heading offers it: %q", head)
	}
}

// The count stands beside the title; one that says more than a number is kept
// too.
func TestTheCountStandsBesideTheTitle(t *testing.T) {
	m := sectionOf(twoRowsEach(t, 150), secTuples)
	head := paneRows(m)[0]
	if !strings.HasPrefix(head, "Tuples  2 tuples") {
		t.Errorf("the count stands beside the title: %q", head)
	}
	m.section, m.changesKind = secChanges, feedOldest
	if head := paneRows(m)[0]; !strings.Contains(head, "(more exist)") {
		t.Errorf("a partial history must say so: %q", head)
	}
	m.section, m.mutationStatus = secTuples, "saving…"
	if head := paneRows(m)[0]; !strings.Contains(head, "saving…") {
		t.Errorf("a write in progress must show: %q", head)
	}
}

// The server's address heads the request list; the detail beside it starts as
// high as the list does and keeps the pane to itself when narrow.
func TestAPILogAddressIsInTheListColumn(t *testing.T) {
	m := logsModel(t, 150)
	w, _ := m.contentSize()
	left, right := columns(paneRows(m)[2], w)
	if !strings.Contains(left, "API  ") || !strings.HasPrefix(right, "POST /") {
		t.Errorf("first row = %q | %q, want the address | the request", left, right)
	}
	m = typed(t, logsModel(t, 85), "enter")
	if !m.detailShown() {
		t.Fatal("enter should open the panel")
	}
	rows := paneRows(m)
	if !strings.Contains(rows[2], "POST /") || !strings.Contains(strings.Join(rows[3:], "\n"), "200 OK") {
		t.Errorf("narrow panel starts %q", rows[2:])
	}
}

// The pass meter is about the list, so it sits on top of the list's column.
func TestAssertionTallyIsInTheListColumn(t *testing.T) {
	m := sectionOf(twoRowsEach(t, 150), secAssertions)
	m.assertResults = []assertResult{{ran: true, pass: true, expected: true, got: true}, {ran: true}}
	m.resize()
	w, h := m.contentSize()
	rows := paneRows(m)
	left, right := columns(rows[2], w)
	if !strings.Contains(left, "1/2") || right == "" {
		t.Errorf("first row = %q | %q, want the tally | the detail", left, right)
	}
	if got := strings.Count(m.sectionBody(), "\n") + 1; got != h {
		t.Errorf("the section is %d rows tall, want %d", got, h)
	}
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 85, Height: 40})
	m.detailFull = true
	if row := paneRows(m)[2]; strings.Contains(row, "1/2") || strings.TrimSpace(row) == "" {
		t.Errorf("the narrow detail starts %q", row)
	}
}
