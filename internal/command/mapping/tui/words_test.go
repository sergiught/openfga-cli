package tui

import (
	"context"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/auth0"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

var sgrColor = regexp.MustCompile(`(38|48);(?:2;(\d+);(\d+);(\d+)|5;(\d+))`)

// The example in an empty paste box is the one hint about what to paste.
func TestThePasteExampleCanBeRead(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, light := range []bool{false, true} {
		th, _ := theme.GetVariant("aurora", light)
		style.Apply(th)
		s := NewSession(context.Background(), freshRule(), nil)
		for name, c := range map[string]component{"event": newEventPaste(s), "events": newApplyPaste(s)} {
			c.(interface{ Init() tea.Cmd }).Init()
			line, _, _ := strings.Cut(c.View(60, 5), "\n")
			// The colours in force where the example's second half is drawn.
			before, _, ok := strings.Cut(line, `object`)
			if !ok {
				t.Fatalf("%s light=%v: no example in %q", name, light, line)
			}
			fg, bg := style.Fg, style.BgBase
			for _, m := range sgrColor.FindAllStringSubmatch(before, -1) {
				n := func(i int) uint8 { v, _ := strconv.ParseUint(m[i], 10, 8); return uint8(v) }
				var c color.Color = color.RGBA{n(2), n(3), n(4), 255}
				if m[5] != "" {
					c = ansi.IndexedColor(n(5))
				}
				if m[1] == "38" {
					fg = c
				} else {
					bg = c
				}
			}
			if got := style.Contrast(fg, bg); got < 4.5 {
				t.Errorf("%s light=%v: the example reads at %.2f:1, want 4.5", name, light, got)
			}
		}
	}
}

// The screens call it a mapping; the name of the library under it says nothing
// to the person reading.
func TestNothingSaysMapper(t *testing.T) {
	s := NewSession(context.Background(), freshRule(), nil)
	texts := []string{budgetLine(mapping.Preview{OverBudget: true}, 80)}
	for _, c := range []component{newFilterList(s, Focus{}), newIterHub(s, Focus{})} {
		_, text := c.(interface{ help() (string, string) }).help()
		texts = append(texts, text)
	}
	for _, p := range mapping.Lint(&mapping.Document{Rules: []mapping.Rule{{Filters: []mapping.TupleFilter{{Object: "doc:"}}}}}, nil) {
		texts = append(texts, p.Message)
	}
	for _, e := range auth0.Catalog() {
		texts = append(texts, e.Recipe.Explain, e.Recipe.Note, e.Recipe.Warn)
	}
	for _, text := range texts {
		if strings.Contains(text, "mapper") {
			t.Errorf("says mapper: %q", text)
		}
	}
	if got := plain(budgetLine(mapping.Preview{OverBudget: true}, 80)); !strings.Contains(got, "The whole event fails.") {
		t.Errorf("over the budget: %q", got)
	}
}

func TestCheckWithoutAModelSaysWhatWasChecked(t *testing.T) {
	h := newHarness(t, &mapping.Document{}, nil, openCheck(nil, "", "", nil))
	if v := plain(h.view(80, 10)); !strings.Contains(v, "Only the mapping itself was checked.") || !strings.Contains(v, "m chooses a model") {
		t.Fatalf("without a model:\n%s", v)
	}
	// The verdict says what was checked; the heading need not say it too.
	if title, sub := openCheck(nil, "", "", nil)(h.s).(*checkView).heading(); title != "Check" || sub != "without a model" {
		t.Errorf("heading = %q %q", title, sub)
	}
}

// The heading names the model; the verdict under it need not again.
func TestCheckNamesTheModelOnce(t *testing.T) {
	h := newHarness(t, &mapping.Document{}, nil, openCheck(nil, "shop.fga", "", nil))
	if v := plain(h.view(80, 10)); strings.Contains(v, "shop.fga") || !strings.Contains(v, "is in the model") {
		t.Fatalf("the verdict:\n%s", v)
	}
}

// There is nothing to keep until a model is in use.
func TestTheModelQuestionOffersToKeepOnlyAModelInUse(t *testing.T) {
	s := NewSession(context.Background(), freshRule(), nil)
	if keys := strings.Join(newModelDialog(s, "", "").Keys(), "|"); !strings.Contains(keys, "esc skip") || strings.Contains(keys, "keep current") {
		t.Fatalf("with no model yet: %s", keys)
	}
	s.Index = &mapping.ModelIndex{}
	if keys := strings.Join(newModelDialog(s, "", "").Keys(), "|"); !strings.Contains(keys, "esc keep current") {
		t.Fatalf("with a model: %s", keys)
	}
}

func TestATestIsNamedInItsHeadingAndListsWhatItExpects(t *testing.T) {
	d := typedTestDoc()
	name := d.Tests[0].Name
	h := newHarness(t, d, nil, openTestEditor)
	if got := h.st.Titles(); got[len(got)-1] != name {
		t.Fatalf("titles = %v, want the test's name %q", got, name)
	}
	v := plain(h.view(100, 30))
	event, expects, coverage := strings.Index(v, "Event"), strings.Index(v, "EXPECTS"), strings.Index(v, "Filter coverage: off")
	if event < 0 || expects < event || coverage < expects {
		t.Fatalf("want EXPECTS between the event and the coverage:\n%s", v)
	}
	if !strings.Contains(v, "Off: a write that no filter matches is not reported.") {
		t.Fatalf("coverage off does not say what that means:\n%s", v)
	}
}

// The keys are what ? is opened for: the explanation follows them.
func TestHelpListsTheKeysBeforeItsProse(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("4", "?")
	help := plain(strings.Join(h.w.helpLines(70), "\n"))
	global, about := strings.Index(help, "GLOBAL"), strings.Index(help, "Apply runs the selected events")
	if global < 0 || about < global {
		t.Fatalf("GLOBAL at %d, the prose at %d:\n%s", global, about, help)
	}

	st := newStartHarness(t, nil)
	st.press("enter", "?")
	v := st.view()
	keys, prose := strings.Index(v, "ctrl+c    quit"), strings.Index(v, "EVENTS")
	if keys < 0 || prose < keys {
		t.Fatalf("start: keys at %d, prose at %d:\n%s", keys, prose, v)
	}
}

func TestTheStartScreenSaysQQuit(t *testing.T) {
	h := newStartHarness(t, nil)
	if v := h.view(); !strings.Contains(v, "q quit") || strings.Contains(v, "esc quit") {
		t.Fatalf("footer:\n%s", v)
	}
	h.press("esc")
	if !h.s.quit {
		t.Fatal("esc no longer quits the start screen")
	}
}

// The keys of a test's event are coloured apart from their values.
func TestTheTestsEventColoursItsKeys(t *testing.T) {
	h := newHarness(t, editorDoc(t), nil, openTestEditor)
	view := h.st.View(100, 40)
	if !strings.Contains(view, viz.Fg(style.Keyword, `"type"`)) {
		t.Errorf("the key is not coloured as a key:\n%s", view)
	}
	if strings.Contains(view, viz.Fg(style.Keyword, `"organization.member.added"`)) {
		t.Errorf("the value is coloured as a key:\n%s", view)
	}
}
