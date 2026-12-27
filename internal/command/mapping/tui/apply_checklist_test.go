package tui

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func TestAWrittenPlanIsHeadedByWhatWasWritten(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for n, want := range map[int]string{
		1: "✓ Written: 1 write, 0 deletes to acme.",
		2: "✓ Written: 2 writes, 0 deletes to acme.",
	} {
		h := teamWs(t, &fakeStore{}, added(n))
		h.w.storeName = "acme"
		h.resize(80, 24)
		h.planned()
		h.confirmApply()
		h.settleApply()
		if !strings.Contains(h.applyBody(), flat(want)) {
			t.Fatalf("after the apply the pane lacks %q:\n%s", want, h.view())
		}
		mw, mh := h.w.mainSize()
		if raw := h.w.paneBody(paneApply, mw, mh); !strings.Contains(raw, viz.Fg(style.Green, "✓ W")[:12]) {
			t.Errorf("the line is not green:\n%q", raw)
		}
	}
}

// A step that is true reads and is marked so, whichever step is needed now.
func TestTheChecklistSaysHowEachStepStands(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for name, tc := range map[string]struct {
		h    func(t *testing.T) *wsHarness
		want []string
	}{
		"saved, no store": {func(t *testing.T) *wsHarness { return loadedWs(t, twoRules) },
			[]string{"✓ File loads", "✗ No store chosen", "✓ File saved"}},
		"neither saved nor a store": {func(t *testing.T) *wsHarness {
			return freshWs(t, recipeDoc(t, "organization.member.added"))
		}, []string{"✗ No store chosen", "○ Not saved yet"}},
		"broken file, store set": {func(t *testing.T) *wsHarness {
			h := brokenWs(t)
			h.w.opts.Apply = applyTarget(&fakeStore{})
			return h
		}, []string{"✗ File does not load", "✓ Store: " + applyStoreID, "✓ File saved"}},
		"unusable store": {func(t *testing.T) *wsHarness {
			h := brokenWs(t)
			h.w.opts.ApplyErr = "bad id"
			return h
		}, []string{"○ Store not usable"}},
		"no events": {func(t *testing.T) *wsHarness {
			h := applyWs(t, noSamples, &fakeStore{})
			h.w.opts.Apply.Name = nil
			return h
		}, []string{"✓ Store: " + applyStoreID, "✓ File saved", "✗ No events chosen"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := tc.h(t)
			h.resize(141, 38)
			h.press("4")
			body := h.applyBody()
			for _, want := range tc.want {
				if !strings.Contains(body, flat(want)) {
					t.Errorf("the pane lacks %q:\n%s", want, h.view())
				}
			}
		})
	}
}

// noSamples is a file with a rule and no event to try it on.
const noSamples = `version: "1"
rules:
  - name: r
    when: input.type == "x"
    tuples:
      - {user: "user:1", relation: member, object: "organization:1"}
`

// The plan says what it was made from, and never that the store was not looked
// at when a rule's filter read it.
func TestThePlanSaysWhatItWasComparedWith(t *testing.T) {
	const (
		unread = "What the events produce. The store is not compared."
		read   = "What the events produce. Rules with a filter read the store."
	)
	for name, tc := range map[string]struct{ events, want, not string }{
		"no filter":        {added(1), unread, read},
		"a filter":         {`{"type": "roster", "team": "a", "users": ["1"]}`, read, unread},
		"a filter and not": {added(1) + `{"type": "roster", "team": "b", "users": ["2"]}`, read, unread},
	} {
		t.Run(name, func(t *testing.T) {
			h := teamWs(t, &fakeStore{}, tc.events)
			h.resize(141, 38)
			h.planned()
			body := h.applyBody()
			if !strings.Contains(body, flat(tc.want)) || strings.Contains(body, flat(tc.not)) ||
				strings.Contains(body, flat("may have some of these")) {
				t.Fatalf("want %q:\n%s", tc.want, h.view())
			}
			mw, mh := h.w.mainSize()
			if raw := h.w.paneBody(paneApply, mw, mh); !strings.Contains(raw, style.Faint.Render(tc.want)) {
				t.Errorf("the line is not dim:\n%q", raw)
			}
		})
	}
}

// Edits on top of a loaded file are not saved: no tick says they are.
func TestTheChecklistDoesNotTickAnEditedFileAsSaved(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for name, open := range map[string]func(t *testing.T) *wsHarness{
		"no store": func(t *testing.T) *wsHarness { return loadedWs(t, twoRules) },
		"no events": func(t *testing.T) *wsHarness {
			h := applyWs(t, noSamples, &fakeStore{})
			h.w.opts.Apply.Name = nil
			return h
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := open(t)
			h.resize(141, 38)
			h.rename(0, "renamed")
			h.press("4")
			body := h.applyBody()
			if !strings.Contains(body, flat("○ Not saved yet")) || strings.Contains(body, flat("File saved")) {
				t.Fatalf("want the file not saved:\n%s", h.view())
			}
			h.press("ctrl+s")
			if body := h.applyBody(); !strings.Contains(body, flat("✓ File saved")) {
				t.Errorf("after the save the pane lacks the tick:\n%s", h.view())
			}
		})
	}
}
