package playground

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

func modelPickerOf(t *testing.T, n int) Model {
	t.Helper()
	m := sizedModel(t, 141, 38)
	m.section, m.modelPicking = secModel, true
	m.models = nil
	for _, id := range []string{"model-4", "model-3", "model-2", "model-1"}[:n] {
		m.models = append(m.models, openfga.AuthorizationModel{ID: id})
	}
	m.populateModels()
	return m
}

func pressAll(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		m = press(t, m, k)
	}
	return m
}

func TestEscInAPickerClearsTheFilterFirst(t *testing.T) {
	pickers := map[string]struct {
		open    func(t *testing.T) Model
		picking func(m Model) bool
	}{
		"models": {
			func(t *testing.T) Model { return modelPickerOf(t, 3) },
			func(m Model) bool { return m.modelPicking },
		},
		"history": {
			func(t *testing.T) Model {
				m := sizedModel(t, 141, 38)
				m.section, m.historyPicking = secQuery, true
				m.history = []histEntry{{mode: "check"}, {mode: "list objects"}}
				m.populateHistory()
				return m
			},
			func(m Model) bool { return m.historyPicking },
		},
	}
	for name, p := range pickers {
		for state, keys := range map[string][]string{
			"typed":   {"/", "z", "z"},
			"blank":   {"/"},
			"applied": {"/", "e", "down"},
		} {
			for _, out := range []string{"esc", "q"} {
				if out == "q" && state != "applied" {
					continue // typed into the filter
				}
				t.Run(name+" "+state+" "+out, func(t *testing.T) {
					m := p.open(t)
					_, total := m.activeList().Counts()
					m = pressAll(t, m, keys...)
					// A filter being typed has the footer of every list.
					want := "esc cancel"
					if state == "applied" {
						want = "esc clear filter"
					}
					if !strings.Contains(statusRow(m), want) {
						t.Errorf("footer does not say what esc does: %q", statusRow(m))
					}
					m = press(t, m, out)
					if !p.picking(m) {
						t.Fatal("the first press closed the dialog")
					}
					l := m.activeList()
					if shown, _ := l.Counts(); shown != total || l.SettingFilter() || l.FilterApplied() {
						t.Fatalf("filter left: %d of %d rows", shown, total)
					}
					if m = press(t, m, out); p.picking(m) {
						t.Fatal("the second press did not close the dialog")
					}
				})
			}
		}
	}
}

func isCancel(b widget.Button) bool { return b.Label == "Cancel" }

// Cancel and a press beside the dialog are not the key: they close at once.
func TestCancelClosesAFilteredPicker(t *testing.T) {
	for name, cancel := range map[string]func(t *testing.T, m Model) Model{
		"button pressed": func(t *testing.T, m Model) Model {
			return clickID(t, m, "type:"+closeKey)
		},
		"button focused": func(t *testing.T, m Model) Model {
			for range 3 {
				bs := m.dialogButtons()
				if at := m.buttonAt(bs); at >= 0 && at == slices.IndexFunc(bs, isCancel) {
					return press(t, m, "enter")
				}
				m = press(t, m, "tab")
			}
			t.Fatal("tab never reached Cancel")
			return m
		},
		"press outside": func(t *testing.T, m Model) Model {
			m.dlg.opened = m.clock.Now().Add(-2 * outsideGrace)
			var tm tea.Model
			tm, _ = m.pressOutside()
			return tm.(Model)
		},
	} {
		for state, keys := range map[string][]string{"typed": {"/", "z"}, "applied": {"/", "4", "down"}} {
			t.Run(name+" "+state, func(t *testing.T) {
				m := pressAll(t, modelPickerOf(t, 4), keys...)
				if m.modelsList.SettingFilter() == (state == "applied") || !m.modelPicking {
					t.Fatal("setup: filter not " + state)
				}
				if m = cancel(t, m); m.modelPicking {
					t.Fatal("the dialog stayed open")
				}
				if m.modelsList.FilterApplied() || m.modelsList.SettingFilter() {
					t.Fatal("the filter is still on for the next open")
				}
			})
		}
	}
}

func TestTheFooterHintClearsThePickersFilterFirst(t *testing.T) {
	m := pressAll(t, modelPickerOf(t, 4), "/", "4", "down")
	m = clickID(t, m, "type:esc")
	if !m.modelPicking || m.modelsList.FilterApplied() {
		t.Fatalf("picking=%v applied=%v", m.modelPicking, m.modelsList.FilterApplied())
	}
}

func TestModelPickerIsNoTallerThanItsRows(t *testing.T) {
	for n := 1; n <= 4; n++ {
		m := modelPickerOf(t, n)
		_, body := m.dialogContent()
		lines := strings.Split(ansi.Strip(body), "\n")
		// The filter's row, two per model, then the note on what the version changed.
		if last := 2 * n; len(lines) != 1+last+versionNoteRows || strings.TrimSpace(lines[last]) == "" {
			t.Errorf("%d models in %d lines:\n%s", n, len(lines), ansi.Strip(body))
		}
	}
}
