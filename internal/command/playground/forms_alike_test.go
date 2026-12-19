package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func formModel(t *testing.T, kind formKind) Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.graph = suggestGraph()
	m.section = secTuples
	nm, _ := m.enterForm(kind)
	return nm.(Model)
}

func tabKey() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyTab} }

func TestFormsCompleteAndValidateOnLeave(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind formKind
		sec  section
	}{
		{"write tuple", formWriteTuple, secTuples},
		{"assertion", formWriteAssertion, secAssertions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := formModel(t, tc.kind)
			m.section = tc.sec

			// A half-typed type shows its ghost, and no error while focused.
			tm := typeSuggest(m, "te")
			mm := tm.(Model)
			if v := ansi.Strip(mm.form.View()); strings.Contains(v, "must be") {
				t.Fatalf("error shown while typing:\n%s", v)
			}
			// tab accepts the ghost and keeps focus.
			tm, _ = tm.Update(tabKey())
			mm = tm.(Model)
			if got := mm.form.Values()[0]; got != "team:" {
				t.Fatalf("User = %q, want team:", got)
			}
			if mm.form.FocusedIndex() != 0 {
				t.Fatalf("focus moved to %d after accepting", mm.form.FocusedIndex())
			}
			if v := ansi.Strip(mm.form.View()); strings.Contains(v, "must be") {
				t.Fatalf("error shown after accepting:\n%s", v)
			}
			// With no ghost, tab moves on and the invalid value is flagged.
			mm = tm.(Model)
			mm.form.SetValues(append([]string{"zz"}, mm.form.Values()[1:]...))
			mm.form.FocusIndex(0)
			tm, _ = mm.Update(tabKey())
			mm = tm.(Model)
			if mm.form.FocusedIndex() != 1 {
				t.Fatalf("tab with no ghost: focus = %d, want 1", mm.form.FocusedIndex())
			}
			if v := ansi.Strip(mm.form.View()); !strings.Contains(v, "must be type:id") {
				t.Fatalf("error missing after leaving the field:\n%s", v)
			}
		})
	}
}

func TestFormSubmitErrorClearsWhileTyping(t *testing.T) {
	m := formModel(t, formWriteTuple)
	m.form.SetValues([]string{"zz", "viewer", "document:1"})
	tm, _ := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	mm := tm.(Model)
	if v := ansi.Strip(mm.form.View()); !strings.Contains(v, "must be type:id") {
		t.Fatalf("submit did not flag the field:\n%s", v)
	}
	tm = typeSuggest(tm, "x")
	if v := ansi.Strip(tm.(Model).form.View()); strings.Contains(v, "must be type:id") {
		t.Fatalf("error still shown while typing:\n%s", v)
	}
}

func TestFormRelationSuggestsFromObjectType(t *testing.T) {
	m := formModel(t, formWriteTuple)
	m.form.SetValues([]string{"user:a", "", "repo:1"})
	tm, _ := m.Update(tabKey())
	tm = typeSuggest(tm, "re")
	if v := ansi.Strip(tm.(Model).form.View()); !strings.Contains(v, "reader") {
		t.Fatalf("relation ghost missing:\n%s", v)
	}
}

func TestQueryTabModeSwitchNamesModeOnlyWithText(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(1)
	tm := typeSuggest(m, "us") // no relation starts with "us"
	tm, _ = tm.Update(tabKey())
	mm := tm.(Model)
	if !strings.Contains(mm.status, "list objects") {
		t.Fatalf("status = %q, want it to name the new mode", mm.status)
	}
	if !mm.toasts.Active() {
		t.Fatalf("no toast naming the mode")
	}

	e := suggestModel(t)
	tm, _ = e.Update(tabKey())
	if em := tm.(Model); em.toasts.Active() || em.status != e.status {
		t.Fatalf("empty field must not announce the mode: status=%q", em.status)
	}
}

func TestFormFooterIsShared(t *testing.T) {
	const base = "tab/↑↓ move · enter next · ctrl+s save · esc cancel"
	for kind, want := range map[formKind]string{
		formCreateStore:    "enter create · esc cancel",
		formWriteTuple:     base,
		formTupleFilter:    "tab/↑↓ move · enter next · ctrl+s apply · esc cancel",
		formWriteAssertion: base + " · space toggle",
		formAddProfile:     "tab/↑↓ move · enter next · ←→ auth method · ctrl+s save · esc cancel",
		formEditProfile:    "tab/↑↓ move · enter next · ←→ auth method · ctrl+s save · esc cancel",
	} {
		if got := formFooterHint(kind); got != want {
			t.Errorf("kind %v hint = %q, want %q", kind, got, want)
		}
	}
}

// The completion candidates line has a blank row under it, in Write Tuple and
// Add Assertion alike, so the next label is never flush against it.
func TestFormCandidatesLineIsFollowedByABlankRow(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formWriteAssertion} {
		lines := strings.Split(ansi.Strip(formModel(t, kind).form.View()), "\n")
		at := -1
		for i, l := range lines {
			if strings.Contains(l, "organization:") && strings.Contains(l, "user:") {
				at = i
			}
		}
		if at < 0 || at+2 >= len(lines) {
			t.Fatalf("kind %v: no candidates line:\n%s", kind, strings.Join(lines, "\n"))
		}
		if strings.TrimSpace(lines[at+1]) != "" || !strings.Contains(lines[at+2], "Relation") {
			t.Errorf("kind %v: want a blank row between the candidates and the next label:\n%s", kind, strings.Join(lines, "\n"))
		}
	}
}

// TestFormKeepsItsHeightAsFocusMoves pins that the blank row under the
// candidates line stays put when focus leaves a suggesting field, so the
// rows below the form never shift by one.
func TestFormKeepsItsHeightAsFocusMoves(t *testing.T) {
	for _, kind := range []formKind{formWriteTuple, formWriteAssertion} {
		m := formModel(t, kind)
		want := lipgloss.Height(m.form.View())
		for i := 0; i < 4; i++ {
			nm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			m = nm.(Model)
			if got := lipgloss.Height(m.form.View()); got != want {
				t.Fatalf("kind %v: form height %d after %d focus moves, want %d:\n%s", kind, got, i+1, want, ansi.Strip(m.form.View()))
			}
		}
	}
}
