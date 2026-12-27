package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// openExpected opens a loaded file's test and, on it, the form that adds an
// expected tuple.
func openExpected(t *testing.T) *wsHarness {
	t.Helper()
	h := loadedWs(t, contextSrc)
	h.press("3", "enter", "a")
	return h
}

// typeTuple fills the three parts, leaving the focus on the last typed.
func typeTuple(h *wsHarness) {
	h.typeText("user:bob")
	h.press("tab")
	h.typeText("member")
	h.press("tab")
	h.typeText("organization:acme")
}

// inOrder fails unless view holds each of want after the one before.
func inOrder(t *testing.T, view string, want ...string) {
	t.Helper()
	rest := view
	for _, s := range want {
		_, after, found := strings.Cut(rest, s)
		if !found {
			t.Fatalf("%q is missing or out of order:\n%s", s, view)
		}
		rest = after
	}
}

func TestTheExpectedTupleAsksUserRelationObject(t *testing.T) {
	h := newHarness(t, editorDoc(t), nil, openTestEditor)
	h.press("a")
	inOrder(t, plain(h.view(100, 40)),
		"User", "e.g. user:anne", "Relation", "e.g. viewer", "Object", "e.g. document:roadmap",
		"Action", "Condition", "e.g. non_expired_grant")
	// The context is asked once there is a condition to give it to.
	h.press("tab", "tab", "tab", "tab")
	h.typeText("in_region")
	inOrder(t, plain(h.view(100, 40)), "Condition context", "e.g. grant_duration=10m")
}

func TestTheExpectedTupleExamplesComeFromTheModel(t *testing.T) {
	ix := &mapping.ModelIndex{
		Types:     map[string][]string{"employee": nil, "folder": {"owner"}},
		UserTypes: map[string][]string{"folder#owner": {"employee"}},
	}
	h := newHarness(t, editorDoc(t), ix, openTestEditor)
	h.press("a")
	inOrder(t, plain(h.view(100, 40)), "e.g. employee:anne", "e.g. owner", "e.g. folder:roadmap")
}

func TestTheExpectedTupleFooterSaysNextUntilTheLastField(t *testing.T) {
	h := newHarness(t, editorDoc(t), nil, openTestEditor)
	h.press("a")
	want := func(keys ...string) {
		t.Helper()
		if got := h.st.Keys(); !slices.Equal(got, keys) {
			t.Fatalf("keys = %v, want %v", got, keys)
		}
	}
	want("↵ next", "esc cancel")
	h.typeText("user:bob")
	h.press("enter")
	h.typeText("member")
	h.press("enter")
	want("↵ next", "esc cancel")
	h.typeText("organization:acme")
	want("↵ next", "ctrl+s add", "esc cancel")
	h.press("enter", "enter") // past Action, to Condition
	want("↵ add", "esc cancel")
	h.typeText("in_region") // which brings the context after it
	want("↵ next", "ctrl+s add", "esc cancel")
}

func TestCtrlSAddsTheExpectedTupleFromAnyField(t *testing.T) {
	h := openExpected(t)
	typeTuple(h)
	h.press("shift+tab", "shift+tab")
	if v := h.view(); !strings.Contains(v, "ctrl+s add") {
		t.Fatalf("the footer does not offer ctrl+s:\n%s", v)
	}
	h.press("ctrl+s")
	if _, ok := h.topOf(paneTests).(*testEditor); !ok {
		t.Fatalf("the form is still open:\n%s", h.view())
	}
	got := h.w.doc.Tests[0].ExpectTuples
	if len(got) != 2 || got[1].User != "user:bob" || got[1].Object != "organization:acme" {
		t.Fatalf("tuples = %+v", got)
	}
}

// With a part still empty there is nothing to add, so ctrl+s is the save it is
// everywhere.
func TestCtrlSOnAHalfTypedExpectedTupleSavesTheFile(t *testing.T) {
	h := openExpected(t)
	h.typeText("user:bob")
	h.press("ctrl+s")
	if _, ok := h.topOf(paneTests).(*expectForm); !ok || len(h.w.doc.Tests[0].ExpectTuples) != 1 {
		t.Fatalf("the form did not stay:\n%s", h.view())
	}
}

// The file's order of keys is its own, whatever order the form asks in.
func TestAnAddedExpectedTupleKeepsTheFilesKeyOrder(t *testing.T) {
	h := openExpected(t)
	typeTuple(h)
	h.press("ctrl+s", "ctrl+s")
	h.run()
	disk, err := os.ReadFile(h.w.path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := mapping.LoadBytes("m.yaml", disk)
	if err != nil || len(f.Doc.Tests[0].ExpectTuples) != 2 {
		t.Fatalf("the saved file: %v\n%s", err, disk)
	}
	_, added, _ := strings.Cut(string(disk), "organization:other")
	inOrder(t, added, `user: "user:bob"`, `relation: "member"`, `object: "organization:acme"`)
}

func TestEscAsksBeforeDroppingATypedExpectedTuple(t *testing.T) {
	h := openExpected(t)
	h.typeText("user:bob")
	for _, keep := range []string{"esc", "enter"} {
		h.press("esc")
		if v := h.view(); !strings.Contains(v, "Discard this tuple?") {
			t.Fatalf("no question:\n%s", v)
		}
		h.press(keep)
		if v := h.view(); strings.Contains(v, "Discard this tuple?") || !strings.Contains(v, "user:bob") {
			t.Fatalf("%s did not keep what was typed:\n%s", keep, v)
		}
	}
	h.press("esc", "y")
	if _, ok := h.topOf(paneTests).(*testEditor); !ok || len(h.w.doc.Tests[0].ExpectTuples) != 1 {
		t.Fatalf("discard did not close the form:\n%s", h.view())
	}
}

func TestEscClosesAnUntouchedExpectedTupleAtOnce(t *testing.T) {
	for _, open := range [][]string{{"a"}, {"down", "down", "enter"}} {
		h := loadedWs(t, contextSrc)
		h.press(append([]string{"3", "enter"}, open...)...)
		h.press("esc")
		if _, ok := h.topOf(paneTests).(*testEditor); !ok {
			t.Fatalf("%v: still open:\n%s", open, h.view())
		}
	}
}

// An edit that is dropped loses the change, not the tuple.
func TestEscAsksAboutTheChangesOfAnEditedExpectedTuple(t *testing.T) {
	h := loadedWs(t, contextSrc)
	h.press("3", "enter", "down", "down", "enter")
	h.typeText("x")
	h.press("esc")
	if v := h.view(); !strings.Contains(v, "Discard the changes?") {
		t.Fatalf("no question:\n%s", v)
	}
}

// On the last field the footer names ↵ alone, yet ctrl+s still adds: the
// palette must not call it a save.
func TestTheExpectedTupleIsNotOfferedAsASaveOnItsLastField(t *testing.T) {
	h := openExpected(t)
	typeTuple(h)
	h.press("tab", "tab")
	for _, a := range h.w.paneActions() {
		if a.key == "ctrl+s" {
			t.Fatalf("ctrl+s is offered as %q, but it adds the tuple", a.name)
		}
	}
}
