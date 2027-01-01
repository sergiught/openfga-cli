package tui

import (
	lipgloss "charm.land/lipgloss/v2"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/stretchr/testify/require"
)

// esc on "Name the file" goes back one step, to the recipe the user accepted,
// and the rule the recipe added is not kept.
func TestNameFileEscReturnsToPreview(t *testing.T) {
	h := newStartHarness(t, nil)
	h.choose("New from Auth0 events")
	h.press("enter", "/")
	h.typeText("user.created")
	h.press("enter", "enter", "enter")
	if _, ok := h.s.st.top().(*nameFile); !ok {
		t.Fatalf("top is %T, want the file name", h.s.st.top())
	}
	h.press("esc")
	if _, ok := h.s.st.top().(*recipeView); !ok {
		t.Fatalf("after esc top is %T, want the event preview", h.s.st.top())
	}
	if n := len(h.s.st.items[0].(*start).s.Doc.Rules); n != 0 {
		t.Fatalf("%d rules kept while back on the preview", n)
	}
	if !strings.Contains(h.view(), "Pick an event") {
		t.Fatalf("breadcrumb lost the pick:\n%s", h.view())
	}
	// The preview still works: accept again, name, and finish.
	h.press("enter", "enter")
	if h.s.chosen == nil || len(h.s.chosen.doc.Rules) == 0 {
		t.Fatalf("chosen = %+v", h.s.chosen)
	}
}

func TestFileNameMustBeYAML(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })
	h.typeText("??1")
	h.press("enter")
	if h.closed {
		t.Fatal("mapping.yaml??1 was accepted")
	}
	if v := plain(h.view(60, 10)); !strings.Contains(v, "name must end in .yaml or .yml") {
		t.Fatalf("no inline refusal:\n%s", v)
	}
	h.press("ctrl+a", "ctrl+k")
	h.typeText("ok.yml")
	h.press("enter")
	if !h.closed {
		t.Fatal("ok.yml was refused")
	}
}

// A fresh file is dirty and unnamed rules are problems. On the Check pane the
// count is the pane's own, so the left side of the status row does not repeat
// it, and the row does not cut one copy.
func TestProblemCountShownOnce(t *testing.T) {
	h := freshWs(t, &mapping.Document{Rules: []mapping.Rule{{}, {}}})
	h.resize(60, 16)
	h.w.show(paneCheck)
	rows := strings.Split(h.view(), "\n")
	var status string
	for _, r := range rows {
		if strings.Contains(r, "unsaved") || strings.Contains(r, "problem") {
			status += r + "\n"
		}
	}
	if n := len(regexp.MustCompile(`\d+ p`).FindAllString(status, -1)); n > 1 {
		t.Fatalf("%d mentions of the problem count:\n%s", n, h.view())
	}
	if strings.Contains(status, "p…") {
		t.Fatalf("a copy was cut:\n%s", status)
	}
}

// A blank mapping has done nothing wrong yet: it opens with no problems and no
// marks, and they appear with the first edit.
func TestBlankMappingStartsWithoutProblems(t *testing.T) {
	h := freshWs(t, &mapping.Document{Rules: []mapping.Rule{{}}})
	v := h.view()
	if strings.Contains(v, "problem") || strings.Contains(v, "✗") {
		t.Fatalf("a blank mapping opens with problems:\n%s", v)
	}
	if len(h.w.findings) != 0 {
		t.Fatalf("findings = %v", h.w.findings)
	}
	// Visiting Check is asking for the problems.
	h.w.show(paneCheck)
	if len(h.w.findings) == 0 {
		t.Fatal("the Check pane shows no problems for an unnamed rule")
	}
}

// At 60x16 the help is wide, and PageDown moves by the rows that show text, so
// every help line is on screen on some page.
func TestMappingHelpPagesByScreenAndIsWideWhenSmall(t *testing.T) {
	t.Parallel()
	h := loadedWs(t, miniMapping)
	h.resize(60, 16)
	h.press("?")
	seen := map[string]bool{}
	// The screen stays visible, dimmed, around the box, so read each row
	// only between the box's edges.
	// The box stays where it is while it scrolls.
	h.view()
	x0, x1 := -1, -1
	for x := range 60 { // it is centred, so the middle row crosses it
		if h.w.sh.InDialog(x, 8) {
			if x0 < 0 {
				x0 = x
			}
			x1 = x + 1
		}
	}
	require.NotEqual(t, -1, x0)
	var inBox [16]bool
	for y := range inBox {
		inBox[y] = h.w.sh.InDialog(x0, y)
	}
	collect := func() {
		for y, row := range strings.Split(h.view(), "\n") {
			if inBox[y] {
				row = ansi.Cut(row, x0, x1)
			}
			seen[strings.TrimSpace(strings.Trim(strings.TrimSpace(row), "│┃"))] = true
		}
	}
	collect()
	for range 40 {
		h.press("pgdown")
		collect()
	}
	// Only a wide dialog keeps these words on the row of the longest key.
	beside := regexp.MustCompile(`tab / shift\+tab +next / previous pane`)
	if !slices.ContainsFunc(slices.Collect(maps.Keys(seen)), beside.MatchString) {
		t.Errorf("the dialog is too narrow for a key and its words:\n%s", h.view())
	}
	dw, _ := h.w.helpSize()
	for _, l := range h.w.helpLines(dw) {
		l = strings.TrimSpace(plain(l))
		if l != "" && !seen[l] {
			t.Errorf("help line %q was never on screen while paging", l)
		}
	}
}

func glyphsOff(t *testing.T) {
	t.Helper()
	prev := icons.Current()
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(prev) })
}

// With glyphs off the screens say * and > and "down N more", not ● › ⋯ ↓.
func TestMappingGlyphsOffIsASCII(t *testing.T) {
	glyphsOff(t)
	banned := []string{"●", "›", "⋯", "↑", "↓"}
	check := func(name, v string) {
		t.Helper()
		for _, g := range banned {
			if strings.Contains(v, g) {
				t.Errorf("%s shows %q with glyphs off:\n%s", name, g, v)
			}
		}
	}
	h := freshWs(t, &mapping.Document{Rules: []mapping.Rule{{}, {}}})
	h.resize(60, 16)
	h.w.show(paneCheck)
	check("check pane", h.view())
	h.w.show(paneRules)
	h.press("?")
	check("help", h.view())

	rh := newHarness(t, &mapping.Document{}, nil, openRecipe("user.updated", t))
	check("recipe", plain(rh.view(72, 12)))
	if v := plain(rh.view(72, 12)); !strings.Contains(v, "down ") {
		t.Errorf("the recipe's cue is not spelled in ASCII:\n%s", v)
	}

	sh := newStartHarness(t, nil)
	sh.choose("New from Auth0 events")
	sh.press("enter", "/")
	sh.typeText("user.created")
	sh.press("enter", "enter")
	check("start breadcrumb", sh.view())
}

// The event preview, the help and the rule list use one cue: "↓ N more" and
// "↑ N more", spelled "down N more" without glyphs.
func TestScrollCuesShareOneStyle(t *testing.T) {
	h := newHarness(t, &mapping.Document{}, nil, openRecipe("user.updated", t))
	top := plain(h.view(72, 12))
	if !regexp.MustCompile(`↓ \d+ more`).MatchString(top) {
		t.Fatalf("recipe cue is not the list's:\n%s", top)
	}
	for range 200 {
		h.press("down")
		h.view(72, 12)
	}
	if v := plain(h.view(72, 12)); !regexp.MustCompile(`↑ \d+ more`).MatchString(v) || strings.Contains(v, "above") {
		t.Fatalf("recipe cue above is not the list's:\n%s", v)
	}
	w := loadedWs(t, miniMapping)
	w.resize(60, 16)
	w.press("?")
	if v := w.view(); !regexp.MustCompile(`↓ \d+ more`).MatchString(v) {
		t.Fatalf("help cue is not the list's:\n%s", v)
	}
	glyphsOff(t)
	if v := w.view(); !regexp.MustCompile(`down \d+ more`).MatchString(v) {
		t.Fatalf("help cue is not ASCII:\n%s", v)
	}
}

func TestUnsavedEditsKeepsEscCancelAt60x16(t *testing.T) {
	h := freshWs(t, &mapping.Document{Rules: []mapping.Rule{{Name: "a"}}})
	h.resize(60, 16)
	h.press("ctrl+c")
	v := h.view()
	if !strings.Contains(v, "Save before you quit?") {
		t.Fatalf("no quit prompt:\n%s", v)
	}
	// The status row names the keys; the dialog's own rows, the ones between
	// the box's sides, hold the buttons.
	var box []string
	for _, row := range strings.Split(v, "\n") {
		if strings.Contains(row, "│") {
			box = append(box, row)
		}
	}
	dlg := strings.Join(box, "\n")
	if !strings.Contains(dlg, "❯ Cancel") || !strings.Contains(dlg, "Discard") || !strings.Contains(dlg, "  Save  ") {
		t.Fatalf("the dialog drops a button:\n%s", v)
	}
	if rows := strings.Split(v, "\n"); !strings.Contains(rows[len(rows)-1], "esc cancel") {
		t.Fatalf("the status row drops esc cancel:\n%s", v)
	}
	for i, row := range strings.Split(h.view(), "\n") {
		if lipgloss.Width(row) > 60 {
			t.Errorf("row %d is %d wide", i, lipgloss.Width(row))
		}
	}
	if n := len(strings.Split(h.view(), "\n")); n != 16 {
		t.Errorf("frame is %d rows, want 16", n)
	}
}

// A wrapped option continues under its own first word, not at column 0.
func TestWrappedOptionKeepsItsIndent(t *testing.T) {
	h := newHarness(t, nil, nil, func(s *Session) component { return newModelDialog(s, t.TempDir(), "") })
	rows := strings.Split(plain(h.view(26, 12)), "\n")
	cont := ""
	for i, r := range rows {
		if lipgloss.Width(r) > 26 {
			t.Errorf("row %d is %d wide: %q", i, lipgloss.Width(r), r)
		}
		if strings.Contains(r, "mapping alone") || strings.HasPrefix(strings.TrimSpace(r), "alone") {
			cont = r
		}
	}
	if !strings.HasPrefix(cont, "  ") {
		t.Fatalf("the wrapped option does not continue under its words:\n%s", strings.Join(rows, "\n"))
	}
}

// A long template path breaks after a dot, not inside a name.
func TestYAMLPreviewWrapsAtWords(t *testing.T) {
	word := func(r byte) bool {
		return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	}
	for w := 30; w <= 44; w++ {
		rows := wrapLine(`    user: "organization:{{ .event.data.object.app_metadata.plan }}"`, w)
		for i := 0; i+1 < len(rows); i++ {
			a, b := rows[i], strings.TrimLeft(rows[i+1], " ")
			if a != "" && b != "" && word(a[len(a)-1]) && word(b[0]) {
				t.Errorf("width %d breaks inside a name: %q / %q", w, rows[i], rows[i+1])
			}
		}
	}
}

// Two tuples in a recipe are two groups, with a blank row between them.
func TestEventPreviewTuplesSeparated(t *testing.T) {
	h := newHarness(t, &mapping.Document{}, nil, openRecipe("user.created", t))
	rows := strings.Split(plain(h.view(80, 60)), "\n")
	objects := 0
	for i, r := range rows {
		if strings.HasPrefix(strings.TrimSpace(r), "object") {
			objects++
			if objects == 1 {
				// the next tuple starts after a blank row
				if strings.TrimSpace(rows[i+2]) != "" {
					t.Fatalf("no gap before the second tuple:\n%s", strings.Join(rows, "\n"))
				}
			}
		}
	}
	if objects < 2 {
		t.Fatalf("expected two tuples:\n%s", strings.Join(rows, "\n"))
	}
}

// A first save of an Auth0-built file writes the mapping and a starting model,
// and says so once.
func TestSaveRaisesOneToast(t *testing.T) {
	h := auth0Ws(t)
	h.press("ctrl+s")
	if n := len(h.w.toasts.Levels()); n != 1 {
		t.Fatalf("%d toasts after one save:\n%s", n, h.toastText())
	}
	if got := h.toastText(); !strings.Contains(got, flat("Saved")) || !strings.Contains(got, flat("wrote model.fga beside it")) {
		t.Fatalf("the one toast lost a half: %q", got)
	}
}
