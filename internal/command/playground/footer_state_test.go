package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// footerStateText is the footer's content as the user reads it: the section actions,
// then the right-hand tail (exit hint and help), each as "key label".
func footerStateText(m Model) string {
	acts, tail := m.footerActions()
	var parts []string
	for _, a := range acts {
		parts = append(parts, a.Key+" "+a.Label)
	}
	return strings.Join(append(parts, tail...), " | ")
}

func TestFooterFollowsStateAndOverlay(t *testing.T) {
	panel := func(sec section, edit func(*Model)) Model {
		m := newTestModel().(Model)
		m.section, m.focus = sec, shell.FocusPanel
		if edit != nil {
			edit(&m)
		}
		return m
	}
	tests := []struct {
		name string
		m    Model
		want []string
		omit []string
		// Keys with no footer entry that apply in this state, and ones that
		// must not.
		quiet, gone []string
	}{
		{"help open", panel(secTuples, func(m *Model) { m.helpOpen = true }),
			[]string{"↑↓ scroll", "? close"}, []string{"a add", "d delete", "? help"}, nil, nil},
		{"confirm", panel(secTuples, func(m *Model) { m.confirm = &confirmAction{action: "Delete", subject: "x"} }),
			[]string{"y delete", "esc cancel"}, []string{"a add", "? help"}, nil, nil},
		{"confirm needing typed name", panel(secStores, func(m *Model) {
			m.confirm = &confirmAction{action: "Delete", subject: "x", require: "x"}
		}), []string{"↵ delete", "esc cancel"}, []string{"y yes", "a add"}, nil, nil},
		{"palette", panel(secTuples, func(m *Model) { m.openPalette() }),
			[]string{"↑↓ choose", "↵ run", "esc close"}, []string{"a add", "? help"}, nil, nil},
		{"optimizer write dialog", panel(secModel, func(m *Model) { m.opt.dialog, m.opt.writeNoGraph = true, "no graph" }),
			[]string{"↑↓ scroll", "y write", "esc cancel"}, []string{"e edit", "o optimize"}, nil, nil},
		{"assertions", panel(secAssertions, nil),
			[]string{"↵ run", "t run all", "d delete", "/ filter"}, nil, []string{"r", "v"}, nil},
		{"assertions empty", panel(secAssertions, func(m *Model) { m.assertions = nil }),
			[]string{"a add", "? help"}, []string{"↵ run", "w why", "t run all", "e edit", "d delete", "/ filter"}, []string{"r"}, []string{"enter", "w", "t", "e", "d", "/", "v"}},
		{"tests", panel(secTestResults, wbSeedDocuments),
			[]string{"↵ collapse", "d delete"}, nil, []string{"v"}, nil},
		{"profiles", panel(secProfiles, nil), []string{"/ filter"}, nil, nil, nil},
		{"stores", panel(secStores, nil), []string{"↵ see model"}, []string{"↵ select"}, nil, nil}, // on the store in use
		{"model sidebar", func() Model {
			m := panel(secModel, nil)
			m.focus = shell.FocusSidebar
			return m
		}(), []string{"↵ open"}, []string{"↵ expand"}, nil, nil},
		{"model panel", panel(secModel, nil), []string{"tab next type"}, []string{"tab select"}, []string{"a"}, nil},
		{"model panel, no selection", panel(secModel, func(m *Model) { m.graphSel = "" }),
			[]string{"tab select"}, []string{"↵ expand", "a edges"}, nil, []string{"enter", "a"}},
		{"model cost view", panel(secModel, func(m *Model) { m.graphView = 1 }),
			[]string{"v diagram", "↑↓←→ pan", "? help"}, []string{"↵ expand", "a edges", "v cost view"}, nil, []string{"enter", "a"}},
		{"query normal mode", panel(secQuery, nil),
			[]string{"↵ edit"}, []string{"i edit"}, []string{"ctrl+s"}, nil},
		{"tuples narrow", panel(secTuples, func(m *Model) { m.width = 80 }),
			[]string{"d delete"}, nil, []string{"v"}, nil},
		{"api logs on a body", panel(secAPILogs, func(m *Model) {
			m.recorder = apilog.NewRecorder(apiLogHistory)
			m.recorder.Add(sampleEntry())
			m.apiLogTab = apiLogTabRespBody
		}),
			[]string{"tab section", "v raw/pretty"}, []string{"tab detail"}, nil, nil},
		{"api logs on headers", panel(secAPILogs, func(m *Model) {
			m.recorder = apilog.NewRecorder(apiLogHistory)
			m.recorder.Add(sampleEntry())
			m.apiLogTab = 0
		}),
			[]string{"tab section"}, []string{"v raw/pretty"}, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := footerStateText(tc.m)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("footer lacks %q: %s", w, got)
				}
			}
			for _, k := range tc.quiet {
				if !hasKey(tc.m, k) {
					t.Errorf("no action on %q", k)
				}
			}
			for _, k := range tc.gone {
				if hasKey(tc.m, k) {
					t.Errorf("the action on %q should not apply", k)
				}
			}
			for _, o := range tc.omit {
				if strings.Contains(got, o) {
					t.Errorf("footer must not carry %q: %s", o, got)
				}
			}
		})
	}
}

// The status-key list (what a mode that owns the keyboard shows) names the same
// verbs as the actions row.
func TestStatusKeysUseOneVerbPerAction(t *testing.T) {
	for _, tc := range []struct {
		sec  section
		want string
		omit string
	}{
		{secStores, "↵ see model", "↵ select"}, // the store in use is highlighted
		{secProfiles, "/ filter", ""},
		{secAPILogs, "tab section", "tab detail"},
	} {
		m := newTestModel().(Model)
		m.section, m.focus, m.apiLogTab = tc.sec, shell.FocusPanel, apiLogTabRespBody
		m.recorder = apilog.NewRecorder(apiLogHistory)
		m.recorder.Add(sampleEntry())
		got := strings.Join(offered(m), " | ")
		if !strings.Contains(got, tc.want) || (tc.omit != "" && strings.Contains(got, tc.omit)) {
			t.Errorf("section %v statusKeys = %s, want %q without %q", tc.sec, got, tc.want, tc.omit)
		}
	}
}

// ctrl+s in Tuple Queries normal mode runs the query like submitting the form.
func TestCtrlSRunsAQueryFromNormalMode(t *testing.T) {
	newQ := func() Model {
		m := newTestModel().(Model)
		m.section, m.focus = secQuery, shell.FocusPanel
		return m
	}
	t.Run("valid fields dispatch the query", func(t *testing.T) {
		m := newQ()
		m.qform.SetValues([]string{"user:anne", "viewer", "document:roadmap"})
		nm, cmd := m.Update(ctrlS())
		got := nm.(Model)
		if cmd == nil || !got.loading {
			t.Fatalf("no query dispatched: cmd=%v loading=%v", cmd != nil, got.loading)
		}
	})
	t.Run("empty fields show the submit error", func(t *testing.T) {
		nm, _ := newQ().Update(ctrlS())
		got := nm.(Model)
		if !got.hasResult || got.result.err == nil || !strings.Contains(got.result.err.Error(), "required") {
			t.Fatalf("want the required-fields error, got hasResult=%v err=%v", got.hasResult, got.result.err)
		}
	})
}
