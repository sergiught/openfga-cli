package playground

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/optimize"
)

var fieldPosition = regexp.MustCompile(`field \d+/\d+`)

func TestClippedDialogShowsFieldPosition(t *testing.T) {
	t.Parallel()
	type dialog struct {
		name string
		sec  section
		open func(t *testing.T, m Model) Model
	}
	enter := func(kind formKind) func(*testing.T, Model) Model {
		return func(_ *testing.T, m Model) Model {
			nm, _ := m.enterForm(kind)
			m = nm.(Model)
			if kind == formWriteTuple || kind == formWriteAssertion {
				// An empty part's input is blank, which would pass for a cut one.
				m.form.SetValues([]string{"user:anne", "owner", "document:x"})
			}
			return m
		}
	}
	dialogs := []dialog{
		{"add profile", secProfiles, enter(formAddProfile)},
		{"edit profile", secProfiles, func(t *testing.T, m Model) Model {
			m.profileAuthMethod = config.AuthNone
			nm, _ := m.enterForm(formEditProfile)
			return nm.(Model)
		}},
		{"add assertion with context", secAssertions, func(t *testing.T, m Model) Model {
			x := enter(formWriteAssertion)(t, m)
			for x.form.FocusedLabel() != contextToggle {
				nm, _ := x.Update(key("tab"))
				x = nm.(Model)
			}
			nm, _ := x.Update(key("space"))
			nm, _ = nm.Update(key("tab"))
			return nm.(Model)
		}},
		{"add tuple", secTuples, enter(formWriteTuple)},
	}
	for _, d := range dialogs {
		for _, sz := range []struct {
			w, h    int
			clipped map[string]bool
		}{
			{80, 16, map[string]bool{"add profile": true, "edit profile": false, "add assertion with context": true, "add tuple": false}},
			{100, 30, map[string]bool{"add profile": false, "edit profile": false, "add assertion with context": false, "add tuple": false}},
		} {
			t.Run(d.name+"/"+itoa(sz.w)+"x"+itoa(sz.h), func(t *testing.T) {
				m := sizedModel(t, sz.w, sz.h)
				m.section = d.sec
				x := d.open(t, m)
				_, n := x.form.Position()
				boxRows := 0
				for range n {
					view := ansi.Strip(x.viewString())
					at, of := x.form.Position()
					got := fieldPosition.FindAllString(view, -1)
					switch {
					case !sz.clipped[d.name] && len(got) != 0:
						t.Fatalf("form fits, yet shows %v:\n%s", got, view)
					case sz.clipped[d.name] && (len(got) != 1 || got[0] != "field "+itoa(at)+"/"+itoa(of)):
						t.Fatalf("want field %d/%d once, got %v:\n%s", at, of, got, view)
					}
					if title, _ := x.dialogContent(); sz.clipped[d.name] && !strings.Contains(view, title+" · "+got[0]) {
						t.Fatalf("position is not in the title:\n%s", view)
					}
					if rows := dialogBoxRows(view); boxRows == 0 {
						boxRows = rows
					} else if rows != boxRows {
						t.Fatalf("box went from %d to %d rows at field %d:\n%s", boxRows, rows, at, view)
					}
					assertNoDanglingLabel(t, x, view)
					nm, _ := x.Update(key("tab"))
					x = nm.(Model)
				}
			})
		}
	}
}

// dialogBoxRows counts the rows between a dialog's rounded corners.
func dialogBoxRows(view string) int {
	top, bottom := -1, -1
	for i, l := range strings.Split(view, "\n") {
		if strings.Count(l, "╭") > 0 {
			top = i // the dialog is the innermost, lowest-starting box
		}
		if top >= 0 && bottom < 0 && strings.Contains(l, "╯") {
			bottom = i
		}
	}
	return bottom - top
}

func assertNoDanglingLabel(t *testing.T, m Model, view string) {
	t.Helper()
	rows := strings.Split(ansi.Strip(m.form.View()), "\n")
	last := len(rows) - 1
	for last > 0 && strings.TrimSpace(rows[last]) == "" {
		last--
	}
	switch strings.TrimSpace(rows[last]) {
	case "Profile name", "API URL", "Store ID", "Model ID", "Sign-in", "User", "Relation", "Object",
		"Expect", contextToggle, "Context (JSON)", "Contextual Tuples":
		t.Fatalf("label is the last row without its input:\n%s\n%s", strings.Join(rows, "\n"), view)
	}
}

func TestOptimizeDetailInfinity(t *testing.T) {
	m := sizedModel(t, 100, 30)
	m.section = secModel
	m.opt.view = optReview
	m.opt.report = &optimize.Report{}
	m.opt.advice = []optimize.Finding{{ID: "T1", Weights: map[string]int{"user": -1}}}
	body := panelText(m)
	for _, want := range []string{"user: ∞", "(∞ = grows with your data)"} {
		if !strings.Contains(body, want) {
			t.Errorf("want %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "inf ") || strings.Contains(body, ": inf") {
		t.Errorf("still says inf:\n%s", body)
	}
}

func TestLogDetailDuration(t *testing.T) {
	for _, tc := range []struct {
		elapsed time.Duration
		want    string
	}{
		{600 * time.Microsecond, "0.6ms"},
		{18 * time.Millisecond, "18ms"},
	} {
		e := sampleEntry()
		e.Elapsed = tc.elapsed
		detail := ansi.Strip(apiLogStatusLine(e))
		if !strings.Contains(detail, tc.want) {
			t.Errorf("detail of %v = %q, want %s", tc.elapsed, detail, tc.want)
		}
		m := apiLogModel(e, e)
		m.cli = sizedModel(t, 120, 30).cli // the summary sits beside the API URL
		view := ansi.Strip(m.apiLogsBody()) + panelText(m)
		for _, want := range []string{"median " + tc.want, "max " + tc.want, "200 OK  " + tc.want} {
			if !strings.Contains(view, want) {
				t.Errorf("view lacks %q:\n%s", want, view)
			}
		}
	}
}

func TestSwitchModelDialogFitsItsList(t *testing.T) {
	open := func(t *testing.T, n int) Model {
		m := sizedModel(t, 100, 30)
		models := make([]openfga.AuthorizationModel, n)
		for i := range models {
			models[i] = openfga.AuthorizationModel{ID: "model-" + itoa(i+1), SchemaVersion: "1.1"}
		}
		m.section, m.modelPicking, m.models = secModel, true, models
		m.populateModels()
		return m
	}
	// blankRun is the longest run of blank rows in the dialog's body under
	// its first item.
	blankRun := func(m Model) int {
		_, body := m.dialogContent()
		rows := strings.Split(ansi.Strip(body), "\n")
		longest, run, seen := 0, 0, false
		for _, r := range rows {
			seen = seen || strings.Contains(r, "model-")
			if strings.TrimSpace(r) != "" {
				run = 0
				continue
			}
			if seen {
				run++
				longest = max(longest, run)
			}
		}
		return longest
	}
	height := func(m Model) int {
		_, body := m.dialogContent()
		return strings.Count(body, "\n") + 1
	}

	one := open(t, 1)
	if got := blankRun(one); got > 1 {
		t.Errorf("%d blank rows under one model:\n%s", got, ansi.Strip(one.viewString()))
	}
	many := open(t, 30)
	// The filter, five versions of two rows, and three for what the version changed.
	if got, want := height(many), 14; got != want {
		t.Errorf("30 models: body is %d rows, want %d", got, want)
	}
	three := open(t, 3)
	opened := height(three)
	nm, _ := three.Update(key("/"))
	nm, _ = nm.Update(key("3"))
	if got := height(nm.(Model)); got != opened {
		t.Errorf("filtering moved the dialog from %d to %d rows", opened, got)
	}
}

// A dialog of three rows or fewer has no room to window the form, so the
// position stands in the title and the buttons stay.
func TestAThreeRowDialogNamesTheFieldInItsTitle(t *testing.T) {
	m := sizedModel(t, 40, 10)
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	if _, h := m.sh.DialogSize(); h > 3 {
		t.Fatalf("setup: %d rows", h)
	}
	for range 2 {
		at, n := m.form.Position()
		view := ansi.Strip(m.viewString())
		want := "field " + itoa(at) + "/" + itoa(n)
		if got := fieldPosition.FindAllString(view, -1); len(got) != 1 || got[0] != want {
			t.Fatalf("want %q once, got %v:\n%s", want, got, view)
		}
		if !strings.Contains(view, "tuple · "+want) {
			t.Fatalf("position is not in the title:\n%s", view)
		}
		if !strings.Contains(view, "Write") || !strings.Contains(view, "Cancel") {
			t.Fatalf("buttons:\n%s", view)
		}
		checkFrame(t, m, 40, 10)
		m = press(t, m, "tab")
	}
}
