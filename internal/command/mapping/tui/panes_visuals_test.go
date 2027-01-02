package tui

import (
	"context"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// coverageModel has one type twoRules writes and several it does not.
const coverageModel = `model
  schema 1.1
type user
type alpha
  relations
    define owner: [user]
type organization
  relations
    define admin: [user]
    define member: [user]
    define can_read: member or admin
type project
  relations
    define billing_administrator: [user]
    define external_collaborator: [user]
    define read_only_auditor: [user]
type team
  relations
    define member: [user]
`

// withModel gives h the model src describes, and checks against it.
func (h *wsHarness) withModel(src string) {
	h.t.Helper()
	loaded, err := modeltest.LoadModelBytes([]byte(src))
	if err != nil {
		h.t.Fatal(err)
	}
	h.w.sess.Index = mapping.IndexModel(loaded.SDK)
	h.w.model.label = "model ./model.fga"
	h.w.runCheck()
}

// checkPane is the Check component drawn at w×ht, plain.
func (h *wsHarness) checkPane(w, ht int) string { return plain(h.w.check.View(w, ht)) }

// inColour is whether row holds s drawn in c.
func inColour(row string, c color.Color, s string) bool {
	open, _, _ := strings.Cut(viz.Fg(c, "\x00"), "\x00")
	return strings.Contains(row, open+s)
}

func useIcons(t *testing.T, m icons.Mode) {
	t.Helper()
	was := icons.Current()
	t.Cleanup(func() { icons.Apply(was) })
	icons.Apply(m)
}

const verdict = " ✓ NO PROBLEMS\nthe mapping can be used\nevery type and relation it names is in the model"

func TestCheckPaneShowsWhatIsWritten(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	h := loadedWs(t, twoRules)
	h.withModel(coverageModel)
	got := h.checkPane(100, 30)
	// The verdict is padded to its widest line by lipgloss.
	var trimmed []string
	for _, l := range strings.Split(got, "\n") {
		trimmed = append(trimmed, strings.TrimRight(l, " "))
	}
	got = strings.Join(trimmed, "\n")
	ok := icons.I().Check
	want := verdict + "\n\nRelations this mapping writes\n"
	if !strings.HasPrefix(got, want) {
		t.Fatalf("pane:\n%s", got)
	}
	rows := trimmed[5:]
	if !strings.HasSuffix(rows[0], " 1 of 7") || lipgloss.Width(rows[0]) != 24+len(" 1 of 7") {
		t.Fatalf("meter = %q", rows[0])
	}
	// The written type leads; the rest follow by name, written ones ticked.
	wantRows := []string{
		"organization  · admin  " + ok + " member",
		"alpha         · owner",
		"project       · billing_administrator  · external_collaborator  · read_only_auditor",
		"team          · member",
	}
	if strings.Join(rows[1:], "\n") != strings.Join(wantRows, "\n") {
		t.Fatalf("rows:\n%s", strings.Join(rows[1:], "\n"))
	}

	if raw := h.w.check.View(100, 30); !inColour(raw, style.Green, ok) {
		t.Errorf("the tick is not green: %q", raw)
	}

	// A long row wraps between relations, under the first one.
	narrow := h.checkPane(44, 30)
	if !strings.Contains(narrow, "project       · billing_administrator\n              · external_collaborator\n              · read_only_auditor") {
		t.Fatalf("narrow:\n%s", narrow)
	}

	// Tuples typed at run time are counted on the last line.
	h.w.doc.Rules[0].Tuples[0].Relation = "{{ input.data.role }}"
	h.w.runCheck()
	if got := h.checkPane(100, 30); !strings.HasSuffix(strings.TrimRight(got, " "), "1 tuple chooses its type or relation when it runs") {
		t.Fatalf("pane:\n%s", got)
	}

	// A finding leaves the pane as it was.
	h.w.doc.Rules[0].Tuples[0].Relation = "nope"
	h.w.runCheck()
	if got := h.checkPane(100, 30); len(h.w.findings) == 0 || strings.Contains(got, "Relations this mapping writes") {
		t.Fatalf("pane with findings %v:\n%s", h.w.findings, got)
	}

	// So does a model with nothing to assign.
	h.withModel("model\n  schema 1.1\ntype user\n")
	if got := h.checkPane(100, 30); strings.Contains(got, "Relations this") {
		t.Fatalf("pane:\n%s", got)
	}
}

func TestCheckPaneKeepsTheVerdictWhenShort(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	h := loadedWs(t, twoRules)
	h.withModel(coverageModel)
	for ht := 1; ht <= 12; ht++ {
		got := h.checkPane(100, ht)
		if n := strings.Count(got, "\n") + 1; n > ht {
			t.Fatalf("height %d: %d rows", ht, n)
		}
		if ht >= 3 && !strings.Contains(got, "the mapping can be used") {
			t.Fatalf("height %d lost the verdict:\n%s", ht, got)
		}
		// Verdict 3, blank, heading, meter, one type row and, with more types
		// than that, the count of the rest.
		if has := strings.Contains(got, "Relations this"); has != (ht >= 8) {
			t.Fatalf("height %d: section shown = %v\n%s", ht, has, got)
		}
	}
	if got := h.checkPane(100, 8); !strings.Contains(got, "organization") || !strings.Contains(got, "… 3 more types") {
		t.Fatalf("pane:\n%s", got)
	}
}

func TestApplyStepsMarkTheNextOne(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	// The step that is needed now says what is wrong.
	steps := []string{"File loads", "No store chosen", "File saved", "Events chosen"}
	failing := []string{"File does not load", "No store chosen", "Not saved yet", "No events chosen"}
	noEvents := "version: \"1\"\nrules:\n- name: r\n  when: input.type == \"x\"\n  tuples:\n  - {user: \"user:1\", relation: member, object: \"organization:1\"}\n"
	for name, tc := range map[string]struct {
		h    func(t *testing.T) *wsHarness
		next int
		msg  string
		set  string // how the store row reads once a store is chosen
	}{
		"does not load": {brokenWs, 0, applyMustLoad, ""},
		"unusable store": {func(t *testing.T) *wsHarness {
			return loadedWsWith(t, twoRules, Options{ApplyErr: "bad id"})
		}, 1, "The store can't be used: bad id", ""},
		"no store": {func(t *testing.T) *wsHarness { return loadedWs(t, twoRules) }, 1, applyKeepStore, ""},
		"not saved": {func(t *testing.T) *wsHarness {
			return newWsHarness(t, opened{path: t.TempDir() + "/m.yaml", doc: recipeDoc(t, "organization.member.added")},
				Options{Apply: applyTarget(&fakeStore{})})
		}, 2, applyMustSave, "Store: " + applyStoreID},
		"no events": {func(t *testing.T) *wsHarness { return applyWs(t, noEvents, &fakeStore{}) }, 3,
			"No events yet: the file has no tests or samples.", "Store: " + applyStoreID},
	} {
		t.Run(name, func(t *testing.T) {
			h := tc.h(t)
			names := slices.Clone(steps)
			if tc.set != "" {
				names[1] = tc.set
			}
			names[tc.next] = failing[tc.next]
			if name == "unusable store" {
				names[1] = "Store not usable"
			}
			h.press("4")
			mw, mh := h.w.mainSize()
			raw := strings.Split(h.w.paneBody(paneApply, mw, mh), "\n")
			var at []int
			for i, l := range raw {
				for _, n := range names {
					if strings.Contains(plain(l), n) && len(at) < 4 && strings.Contains(plain(l), names[len(at)]) {
						at = append(at, i)
					}
				}
			}
			if len(at) != 4 {
				t.Fatalf("steps:\n%s", plain(strings.Join(raw, "\n")))
			}
			// Right under the title's rule, or a blank line below the store's.
			if above := plain(strings.Join(raw[:at[0]], "\n")); at[0] != 0 && (at[0] != 2 || !strings.HasPrefix(above, "store ") || strings.TrimSpace(plain(raw[1])) != "") {
				t.Errorf("above the steps: %q", above)
			}
			for i, row := range at {
				mark := "○"
				switch {
				case i < tc.next || i == 2 && tc.next < 2: // the file is saved
					mark = icons.I().Check
					if !inColour(raw[row], style.Green, mark) {
						t.Errorf("done row %q is not green: %q", names[i], raw[row])
					}
				case i == tc.next:
					mark = icons.I().Cross
					if !inColour(raw[row], style.Red, mark) {
						t.Errorf("next row %q is not red: %q", names[i], raw[row])
					}
				}
				if !strings.HasPrefix(plain(raw[row]), mark+" "+names[i]) {
					t.Errorf("row %d = %q, want %s %s", i, plain(raw[row]), mark, names[i])
				}
			}
			end := len(raw)
			if tc.next < 3 {
				end = at[tc.next+1]
			}
			var under []string
			for _, l := range raw[at[tc.next]+1 : end] {
				if p := plain(l); strings.TrimSpace(p) != "" {
					if !strings.HasPrefix(p, "  ") {
						t.Errorf("message row not indented: %q", p)
					}
					under = append(under, p)
				}
			}
			if !strings.Contains(flat(strings.Join(under, "\n")), flat(tc.msg)) {
				t.Errorf("under the next step: %q, want %q", under, tc.msg)
			}
			if tc.set != "" && strings.TrimRight(plain(raw[at[1]]), " ") != icons.I().Check+" "+tc.set {
				t.Errorf("store row = %q, want %q", plain(raw[at[1]]), tc.set)
			}
		})
	}
}

func TestPlanLinesAreColouredBySign(t *testing.T) {
	c := newApplyView(nil, "")
	c.plan = &applyPlan{plan: &mapping.Plan{Events: []mapping.EventPlan{{Changes: []language.Tuple{
		{User: "user:1", Relation: "member", Object: "org:a-b"},
		{User: "user:someone-with-a-very-long-id", Relation: "member", Object: "organization:acme", Action: language.ActionDelete},
	}}}}}
	long := "  - user:someone-with-a-very-long-id member organization:acme (cond: c=\"a-b\")"
	c.planText = []string{"event 1 · x", "  + user:1 member org:a-b", long, "1 event: 1 write"}
	const width = 30
	// The dim line over the plan says what it was made from; the plan follows.
	rows := c.below(width)
	rows = rows[len(wrapLine("What the events produce. The store is not compared.", width)):]
	var want []string
	for _, l := range c.planText {
		want = append(want, wrapLine(l, width)...)
	}
	if plain(strings.Join(rows, "\n")) != strings.Join(want, "\n") {
		t.Fatalf("colour changed the text:\n%s", plain(strings.Join(rows, "\n")))
	}
	if !inColour(rows[0], style.Faintc, "event 1") || !inColour(rows[1], style.Green, "+ ") {
		t.Fatalf("rows = %q", rows[:2])
	}
	wrapped := len(wrapLine(long, width))
	if wrapped < 2 {
		t.Fatal("the line did not wrap")
	}
	// The sign keeps the action's colour and each part has its own, on whatever
	// row it wraps to.
	del := strings.Join(rows[2:2+wrapped], "\n")
	if !inColour(rows[2], style.Red, "- ") {
		t.Errorf("the delete mark is not red: %q", rows[2])
	}
	for _, want := range []string{
		viz.Fg(style.TupleRelation, "member"), viz.Fg(style.TupleObject, "organization:acme"),
	} {
		if !strings.Contains(del, want) {
			t.Errorf("no %q in %q", want, del)
		}
	}
}

func TestApplyShowsProgress(t *testing.T) {
	h := teamWs(t, &fakeStore{}, added(2))
	c := h.w.apply
	// meterRow is the row under the running line, "" when it is no meter.
	meterRow := func(height int) string {
		lines := strings.Split(plain(c.View(80, height)), "\n")
		for i, l := range lines[:len(lines)-1] {
			if strings.Contains(l, c.running) && strings.HasPrefix(lines[i+1], "━") {
				return strings.TrimRight(lines[i+1], " ")
			}
		}
		return ""
	}
	filled := func() string {
		v := c.View(80, 30)
		open, _, _ := strings.Cut(viz.Fg(style.Primary, "\x00"), "\x00")
		_, after, found := strings.Cut(v, open+"━")
		if !found {
			return ""
		}
		run, _, _ := strings.Cut(after, "\x1b")
		return "━" + run
	}
	h.press("p")
	if c.total == 0 || c.done != 0 || lipgloss.Width(meterRow(30)) != 40 || filled() != "" {
		t.Fatalf("at the start: %d of %d, meter %q, filled %q", c.done, c.total, meterRow(30), filled())
	}
	h.send(planProgressMsg{gen: h.w.applyGen, done: 1, total: c.total})
	if c.done != 1 || filled() == "" {
		t.Fatalf("after one event: %d of %d, filled %q", c.done, c.total, filled())
	}
	// A short pane has no room for it, and is as it was.
	if meterRow(7) != "" {
		t.Fatalf("meter in a short pane:\n%s", plain(c.View(80, 7)))
	}
	short := c.View(80, 7)
	total := c.total
	c.total = 0
	if c.View(80, 7) != short {
		t.Fatalf("the short pane changed:\n%s", plain(short))
	}
	c.total = total
	h.settleApply()
	if c.total != 0 || c.done != 0 || strings.Contains(plain(c.View(80, 30)), "━━━━") {
		t.Fatalf("after planning: %d of %d\n%s", c.done, c.total, plain(c.View(80, 30)))
	}
	// Applying has its own.
	h.w.startApply(c.plan)
	if c.total == 0 || c.done != 0 || meterRow(30) == "" {
		t.Fatalf("applying: %d of %d, meter %q", c.done, c.total, meterRow(30))
	}
	h.send(applyProgressMsg{gen: h.w.applyGen, done: 1, total: c.total})
	if c.done != 1 {
		t.Fatalf("done = %d", c.done)
	}
	h.send(applyDoneMsg{gen: h.w.applyGen, applied: 1, err: context.Canceled})
	if c.total != 0 || c.done != 0 {
		t.Fatalf("after applying: %d of %d", c.done, c.total)
	}
}

func TestMappingPanesNeverOverflow(t *testing.T) {
	noEvents := "version: \"1\"\nrules:\n- name: r\n  when: input.type == \"x\"\n  tuples:\n  - {user: \"user:1\", relation: member, object: \"organization:1\"}\n"
	for _, mode := range []icons.Mode{icons.ModeNerdFont, icons.ModeUnicode, icons.ModeOff} {
		useIcons(t, mode)
		check := loadedWs(t, twoRules)
		check.withModel(coverageModel)
		check.press("2")
		unsaved := applyWs(t, noEvents, &fakeStore{})
		unsaved.press("4")
		unsaved.rename(0, "renamed")
		running := applyWs(t, twoRules, &fakeStore{})
		running.press("4")
		running.pasteEvents(added(1))
		running.press("p")
		panes := map[string]*wsHarness{"check": check, "steps": loadedWs(t, twoRules), "unsaved": unsaved, "running": running}
		panes["steps"].press("4")
		for name, h := range panes {
			for _, size := range [][2]int{{60, 16}, {80, 24}, {120, 40}, {200, 50}} {
				t.Run(fmt.Sprintf("%v/%s/%dx%d", mode, name, size[0], size[1]), func(t *testing.T) {
					h.resize(size[0], size[1])
					lines := strings.Split(h.w.View(), "\n")
					if len(lines) > size[1] {
						t.Errorf("%d rows", len(lines))
					}
					for _, l := range lines {
						if lipgloss.Width(l) > size[0] {
							t.Errorf("row is %d wide: %q", lipgloss.Width(l), plain(l))
						}
					}
					if size[0] < 80 {
						return // under the supported size only the screen is held
					}
					mw, mh := h.w.mainSize()
					body := h.w.paneBody(h.w.active, mw, mh)
					if n := strings.Count(body, "\n") + 1; n > mh || lipgloss.Width(body) > mw {
						t.Errorf("pane is %d×%d in %d×%d:\n%s", lipgloss.Width(body), n, mw, mh, plain(body))
					}
				})
			}
		}
	}
}

// The theme is chosen after the program starts, so the colour of a template may
// not be fixed before that.
func TestTemplatesTakeTheThemesColour(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, name := range []string{"aurora", "nord"} {
		for _, light := range []bool{true, false} {
			th, ok := theme.GetVariant(name, light)
			if !ok {
				t.Fatalf("no theme %s", name)
			}
			style.Apply(th)
			want := lipgloss.NewStyle().Foreground(style.Keyword).Render("{{ input.id }}")
			if got, _ := highlightTemplates("user:{{ input.id }}", false); got != "user:"+want {
				t.Errorf("%s, light %v: got %q, want %q", name, light, got, "user:"+want)
			}
		}
	}
}

// A plan is coloured and wrapped once, and again when what it shows, the width
// or the theme changes.
func TestAPlanIsDrawnOnce(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	c := newApplyView(nil, "")
	c.sent = &mapping.Plan{}
	for i := range 200 {
		c.sent.Events = append(c.sent.Events, mapping.EventPlan{Changes: []language.Tuple{
			{User: fmt.Sprintf("user:%d", i), Relation: "member", Object: "org:a"},
		}})
	}
	first := c.below(80)
	if n := testing.AllocsPerRun(5, func() { c.below(80) }); n > 50 {
		t.Errorf("drawing the same plan again takes %v allocations", n)
	}
	if !slices.Equal(first, c.below(80)) {
		t.Error("the rows changed")
	}
	if slices.Equal(first, c.below(12)) {
		t.Error("another width drew the same rows")
	}
	style.Apply(theme.Mono())
	if slices.Equal(first, c.below(80)) {
		t.Error("another theme drew the same rows")
	}
	c.plan, c.planText = &applyPlan{plan: c.sent}, []string{"nothing to change"}
	if got := plain(strings.Join(c.below(80), "\n")); !strings.Contains(got, "nothing to change") {
		t.Errorf("the plan on screen is not drawn: %q", got)
	}
}
