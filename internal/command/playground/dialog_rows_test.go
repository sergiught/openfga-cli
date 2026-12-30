package playground

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

var shellMoreCue = regexp.MustCompile(`· \d+ more`)

// Every dialog that windows its own content keeps the row that matters (the
// focused input, the first item, the hint) at the smallest supported sizes,
// and never borrows the shell's scroll cue, which those dialogs do not honour.
func TestDialogsKeepTheirKeyRowAtTheSmallestSizes(t *testing.T) {
	configtest.Isolate(t)
	form := func(kind formKind) (func(*Model) Model, []string) {
		return func(m *Model) Model {
			nm, _ := m.enterForm(kind)
			x := nm.(Model)
			for _, k := range []string{"z", "q"} {
				nm, _ = x.Update(key(k))
				x = nm.(Model)
			}
			return x
		}, []string{"zq"}
	}
	type dialog struct {
		name string
		open func(*Model) Model
		want []string
	}
	var dialogs []dialog
	for _, f := range []struct {
		name string
		sec  section
		kind formKind
	}{
		{"create store", secStores, formCreateStore},
		{"write tuple", secTuples, formWriteTuple},
		{"filter tuples", secTuples, formTupleFilter},
		{"add assertion", secAssertions, formWriteAssertion},
	} {
		open, want := form(f.kind)
		sec := f.sec
		dialogs = append(dialogs, dialog{f.name, func(m *Model) Model { m.section = sec; return open(m) }, want})
	}
	dialogs = append(dialogs,
		dialog{"model picker", func(m *Model) Model {
			m.section, m.modelPicking = secModel, true
			return *m
		}, []string{"model-1"}},
		dialog{"history picker", func(m *Model) Model {
			m.section, m.historyPicking = secQuery, true
			m.history = []histEntry{{mode: "check", vals: [3]string{"user:zed", "viewer", "doc:1"}}}
			m.populateHistory()
			return *m
		}, []string{"user:zed"}},
		dialog{"new test prompt", func(m *Model) Model {
			m.section = secTestResults
			m.wb.newPromptOpen, m.wb.newPromptDir, m.wb.newPromptInput = true, "tests", "zqname"
			return *m
		}, []string{"zqname "}},
		dialog{"write dialog", func(m *Model) Model {
			m.section = secModel
			m.opt.subset = &optimize.RewriteResult{}
			m.opt.dialog, m.opt.writeNoGraph = true, "no graph"
			m.opt.dialogDiff = []string{"- old line", "+ new line"}
			return *m
		}, nil},
	)

	modes := []struct {
		name  string
		setup func(t *testing.T)
	}{
		{"default", func(*testing.T) {}},
		{"mono", func(t *testing.T) {
			prev := style.Active
			style.Apply(theme.Mono())
			t.Cleanup(func() { style.Apply(prev) })
		}},
		{"glyphs off", func(t *testing.T) {
			prev := icons.Current()
			icons.Apply(icons.ModeOff)
			t.Cleanup(func() { icons.Apply(prev) })
		}},
	}
	smallest := [][2]int{{40, 10}, {40, 11}, {44, 12}}
	sweep := append([][2]int{}, smallest...)
	for _, w := range []int{40, 70, 100} {
		for _, h := range []int{10, 11, 12, 13, 14, 15, 16, 19, 20, 24, 30} {
			sweep = append(sweep, [2]int{w, h})
		}
	}
	for i, mode := range modes {
		sizes := smallest
		if i == 0 { // the default look is swept up to 100x30
			sizes = sweep
		}
		t.Run(mode.name, func(t *testing.T) {
			mode.setup(t)
			for _, sz := range sizes {
				for _, d := range dialogs {
					t.Run(d.name+"/"+itoa(sz[0])+"x"+itoa(sz[1]), func(t *testing.T) {
						t.Parallel()
						m := sized(t, newTestModel().(Model), sz[0], sz[1])
						x := d.open(&m)
						view := ansi.Strip(x.viewString())
						for _, w := range d.want {
							if !strings.Contains(view, w) {
								t.Errorf("%q not visible:\n%s", w, view)
							}
						}
						switch d.name {
						case "write dialog":
							if !strings.Contains(view, "rewrites") || !strings.Contains(view, "esc cancel") {
								t.Errorf("write dialog lacks a content row or its footer:\n%s", view)
							}
						}
						// A form too tall for its rows counts the fields it hides;
						// only the shell's "· N more" cue is wrong. The write dialog
						// does scroll with pgup/pgdn: its own footer says so.
						if cue := shellMoreCue.FindString(view); cue != "" {
							t.Errorf("shell scroll cue %q on a dialog that does not scroll:\n%s", cue, view)
						}
						if d.name != "write dialog" && strings.Contains(view, "pgup/pgdn scroll") {
							t.Errorf("scroll keys on a dialog that does not scroll:\n%s", view)
						}
					})
				}
			}
		})
	}
}

// A validation error at the smallest sizes keeps the typed input and the start
// of the message on screen, without the scrolling layout taking over.
func TestFormErrorKeepsInputAndMessageAtSmallestSizes(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formTupleFilter, formWriteAssertion} {
		for _, sz := range [][2]int{{40, 10}, {40, 11}} {
			m := sizedModel(t, sz[0], sz[1])
			m.section = secTuples
			if kind == formWriteAssertion {
				m.section = secAssertions
			}
			nm, _ := m.enterForm(kind)
			tm := nm
			tm, _ = tm.Update(key("z"))
			tm, _ = tm.Update(key("q"))
			tm, _ = tm.Update(key("ctrl+s"))
			got := ansi.Strip(tm.(Model).viewString())
			if !strings.Contains(got, "zq") || strings.Contains(got, " more") || strings.Contains(got, "pgup/pgdn scroll") {
				t.Errorf("kind %v %dx%d: want the input and no scroll cue:\n%s", kind, sz[0], sz[1], got)
			}
			if sz[1] == 10 && !strings.Contains(got, "must") && !strings.Contains(got, "valid") && !strings.Contains(got, "type") && !strings.Contains(got, "expected") && !strings.Contains(got, "type:id") {
				t.Errorf("kind %v %dx%d: no error text:\n%s", kind, sz[0], sz[1], got)
			}
		}
	}
}

// The write dialog spends every row its box can have on content: no blank row
// sits between the box and the status row while content is still hidden.
func TestWriteDialogLeavesNoBlankRowsUnderItsBox(t *testing.T) {
	for _, sz := range [][2]int{{40, 10}, {40, 11}, {44, 12}} {
		m := sizedModel(t, sz[0], sz[1])
		m.section = secModel
		m.opt.subset = &optimize.RewriteResult{}
		m.opt.dialog, m.opt.writeNoGraph = true, "no graph"
		m.opt.dialogDiff = []string{"- old line", "+ new line", "+ more", "+ more2", "+ more3"}
		rows := strings.Split(ansi.Strip(m.viewString()), "\n")
		for y, r := range rows {
			if strings.Contains(r, "╰") {
				if y+1 >= len(rows) || !strings.Contains(rows[y+1], "esc cancel") {
					t.Errorf("%dx%d: blank rows between the box and the status row:\n%s", sz[0], sz[1], strings.Join(rows, "\n"))
				}
			}
		}
	}
}

// The picker's keys are in the status row, which drops those that do not fit
// whole.
func TestPickerNamesItsKeysInTheStatusRow(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {80, 24}, {40, 10}} {
		m := sizedModel(t, sz[0], sz[1])
		m.section, m.modelPicking = secModel, true
		m.modelID = "model-0" // on the open version there is nothing to load
		got := ansi.Strip(m.viewString())
		want := []string{"↑↓ choose", "esc cancel"}
		if sz[1] != 10 {
			want = append(want, "/ filter", "↵ load")
		}
		foot := lastNonEmptyLine(got)
		for _, k := range want {
			if !strings.Contains(foot, k) {
				t.Errorf("%dx%d: status row lacks %q:\n%s", sz[0], sz[1], k, got)
			}
		}
		if !strings.Contains(got, "model-1") {
			t.Errorf("%dx%d: want an item:\n%s", sz[0], sz[1], got)
		}
	}
}

// Outside the small regime the assertion form keeps all its keys; the toggle
// key is named only once the Expect field has focus.
func TestAssertionFooterIsFullOutsideTheSmallRegime(t *testing.T) {
	m := sizedModel(t, 100, 30)
	m.section = secAssertions
	nm, _ := m.enterForm(formWriteAssertion)
	foot := lastNonEmptyLine(ansi.Strip(nm.(Model).viewString()))
	for _, k := range []string{"ctrl+s save", "tab next", "esc cancel"} {
		if !strings.Contains(foot, k) {
			t.Errorf("assertion footer lacks %q: %s", k, foot)
		}
	}
	if strings.Contains(foot, "space toggle") {
		t.Errorf("the toggle key is named off the Expect field: %s", foot)
	}
	for range 3 {
		nm, _ = nm.(Model).Update(key("tab"))
	}
	if foot = lastNonEmptyLine(ansi.Strip(nm.(Model).viewString())); !strings.Contains(foot, "space toggle") {
		t.Errorf("the toggle key is not named on the Expect field: %s", foot)
	}
}

// In the small layout the button still names what the form does.
func TestShortFormFooterKeepsItsVerb(t *testing.T) {
	for _, c := range []struct {
		kind formKind
		sec  section
		want string
		not  string
	}{
		{formTupleFilter, secTuples, "Apply", "Save"},
		{formWriteAssertion, secAssertions, "Save", "Apply"},
	} {
		m := sizedModel(t, 40, 10)
		m.section = c.sec
		nm, _ := m.enterForm(c.kind)
		got := ansi.Strip(nm.(Model).viewString())
		if !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("kind %v: want %q and not %q:\n%s", c.kind, c.want, c.not, got)
		}
	}
}
