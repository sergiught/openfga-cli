package tui

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// threeOfEach has three of everything a delete can take, so a test can take the
// first, the middle and the last.
const threeOfEach = `version: "1"
rules:
  - name: alpha
    when: input.type == "a"
    variables:
      va: input.data.a
      vb: input.data.b
      vc: input.data.c
    tuple_filters:
      - {object: "doc:fa"}
      - {object: "doc:fb"}
      - {object: "doc:fc"}
    tuples:
      - {user: "user:ta", relation: viewer, object: "doc:1"}
      - {user: "user:tb", relation: viewer, object: "doc:1"}
      - {user: "user:tc", relation: viewer, object: "doc:1"}
  - name: beta
    when: input.type == "b"
    tuples:
      - {user: "user:b", relation: viewer, object: "doc:1"}
  - name: gamma
    when: input.type == "c"
    tuples:
      - {user: "user:c", relation: viewer, object: "doc:1"}
tests:
  - name: one
    input: {type: a, data: {a: x, b: y, c: z}}
    expect_tuples:
      - {user: "user:ta", relation: viewer, object: "doc:1", action: write}
  - name: two
    input: {type: b}
    expect_tuples:
      - {user: "user:b", relation: viewer, object: "doc:1", action: write}
  - name: three
    input: {type: c}
    expect_tuples:
      - {user: "user:c", relation: viewer, object: "doc:1", action: write}
`

const oneOfEach = `version: "1"
rules:
  - name: alpha
    when: input.type == "a"
    variables:
      va: input.data.a
    tuple_filters:
      - {object: "doc:fa"}
    tuples:
      - {user: "user:ta", relation: viewer, object: "doc:1"}
tests:
  - name: one
    input: {type: a, data: {a: x, b: y, c: z}}
    expect_tuples:
      - {user: "user:ta", relation: viewer, object: "doc:1", action: write}
`

// undoKinds is each thing d deletes: how to get to its list, and how many of it
// the document holds.
var undoKinds = []struct {
	kind  string
	open  func(h *wsHarness)
	count func(d *mapping.Document) int
}{
	{"rule", func(*wsHarness) {}, func(d *mapping.Document) int { return len(d.Rules) }},
	{"test", func(h *wsHarness) { h.press("3") }, func(d *mapping.Document) int { return len(d.Tests) }},
	{"tuple", func(h *wsHarness) { openPart(h, 5) }, func(d *mapping.Document) int { return len(d.Rules[0].Tuples) }},
	{"filter", func(h *wsHarness) { openPart(h, 4) }, func(d *mapping.Document) int { return len(d.Rules[0].Filters) }},
	{"variable", func(h *wsHarness) { openPart(h, 2) }, func(d *mapping.Document) int { return len(d.Rules[0].Variables) }},
}

func docText(t *testing.T, d *mapping.Document) string {
	t.Helper()
	b, err := mapping.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// deleteRow deletes row i of the list on screen.
func deleteRow(h *wsHarness, i int) {
	for range i {
		h.press("down")
	}
	h.press("d", "y")
	h.run()
}

func (h *wsHarness) undo() {
	h.press("u")
	h.run()
}

// selected is the ID of the row the list on top of the active pane is on.
func (h *wsHarness) selected() string {
	h.t.Helper()
	var l *uilist.List
	switch c := h.topOf(h.w.active).(type) {
	case *rulesHub:
		l = c.list
	case *testList:
		l = c.list
	case *tupleList:
		l = c.list
	case *filterList:
		l = c.list
	case *varList:
		l = c.list
	default:
		h.t.Fatalf("top is %T, want a list", c)
	}
	it, _ := l.Selected()
	return it.ID
}

var rowIDs = map[string]string{"rule": "rule-", "test": "own-", "tuple": "tuple-", "filter": "filter-", "variable": "var-"}

func TestUndoPutsBackWhatWasDeleted(t *testing.T) {
	t.Parallel()
	for _, k := range undoKinds {
		for _, c := range []struct {
			where, src string
			row        int
		}{{"first", threeOfEach, 0}, {"middle", threeOfEach, 1}, {"last", threeOfEach, 2}, {"only", oneOfEach, 0}} {
			t.Run(k.kind+" "+c.where, func(t *testing.T) {
				h := loadedWs(t, c.src)
				k.open(h)
				before, n := docText(t, &h.w.doc), k.count(&h.w.doc)
				deleteRow(h, c.row)
				if got := k.count(&h.w.doc); got != n-1 {
					t.Fatalf("%d left after the delete, want %d", got, n-1)
				}
				h.undo()
				if got := docText(t, &h.w.doc); got != before {
					t.Fatalf("after undo:\n%s\nwant:\n%s", got, before)
				}
				if want := rowIDs[k.kind] + strconv.Itoa(c.row); h.selected() != want {
					t.Fatalf("cursor on %q, want %q", h.selected(), want)
				}
				h.settleDebounce()
				if h.w.dirty || h.w.unsaved() {
					t.Fatalf("delete and undo left the document unsaved (dirty %v, unsaved %v)", h.w.dirty, h.w.unsaved())
				}
				h.undo()
				if got := docText(t, &h.w.doc); got != before {
					t.Fatalf("a second u changed the document:\n%s", got)
				}
			})
		}
	}
}

func TestTheDeleteToastAndFooterOfferUndo(t *testing.T) {
	t.Parallel()
	names := map[string]string{"rule": " alpha", "test": " one"}
	for _, k := range undoKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := loadedWs(t, threeOfEach)
			h.resize(120, 40)
			k.open(h)
			deleteRow(h, 0)
			if want := flat("Deleted " + k.kind + names[k.kind] + " · u undo"); !strings.Contains(h.toastText(), want) {
				t.Fatalf("toast %q lacks %q", h.toastText(), want)
			}
			if keys := h.w.keys(); !slices.Contains(keys, "u undo") {
				t.Fatalf("footer %v lacks u undo", keys)
			}
			h.press("?")
			if !strings.Contains(flat(h.view()), "undo") {
				t.Fatalf("the help does not list undo:\n%s", h.view())
			}
			h.press("esc")
			h.undo()
			if want := flat("Restored " + k.kind + names[k.kind]); !strings.Contains(h.toastText(), want) {
				t.Fatalf("toast %q lacks %q", h.toastText(), want)
			}
			if keys := h.w.keys(); slices.Contains(keys, "u undo") {
				t.Fatalf("footer %v still offers u undo", keys)
			}
		})
	}
}

func TestTheOnlyItemsEmptyListOffersUndo(t *testing.T) {
	for _, k := range undoKinds {
		h := loadedWs(t, oneOfEach)
		k.open(h)
		deleteRow(h, 0)
		if keys := h.w.keys(); !slices.Contains(keys, "u undo") {
			t.Errorf("%s: footer %v lacks u undo", k.kind, keys)
		}
	}
}

func TestALongNameIsCutInTheToast(t *testing.T) {
	long := strings.Repeat("verylong ", 20) + "end"
	h := loadedWs(t, strings.Replace(threeOfEach, "name: alpha", `name: "`+long+`"`, 1))
	deleteRow(h, 0)
	got := h.toastText()
	if !strings.Contains(got, "…·uundo") || strings.Contains(got, "end") {
		t.Fatalf("toast %q does not cut the name", got)
	}
}

func TestUndoWorksWhereverTheUserWent(t *testing.T) {
	t.Parallel()
	t.Run("one level up", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		openPart(h, 5)
		before := docText(t, &h.w.doc)
		deleteRow(h, 1)
		h.press("esc")
		h.undo()
		if got := docText(t, &h.w.doc); got != before {
			t.Fatalf("not restored:\n%s", got)
		}
	})
	t.Run("another section and the sidebar", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		before := docText(t, &h.w.doc)
		deleteRow(h, 0)
		h.press("2", "?")
		if !strings.Contains(flat(h.view()), "uundo") {
			t.Fatalf("the help does not list u away from the list:\n%s", h.view())
		}
		h.press("?")
		h.undo()
		if got := docText(t, &h.w.doc); got != before {
			t.Fatalf("not restored from Check:\n%s", got)
		}
		h.press("1")
		deleteRow(h, 0)
		h.press("esc")
		h.undo()
		if got := docText(t, &h.w.doc); got != before {
			t.Fatalf("not restored from the sidebar:\n%s", got)
		}
	})
	t.Run("footer click", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		before := docText(t, &h.w.doc)
		deleteRow(h, 0)
		lines := strings.Split(h.view(), "\n")
		footer := len(lines) - 1
		for !strings.Contains(lines[footer], "u undo") {
			footer--
		}
		x, _ := cellOf(t, lines[footer], "u undo")
		h.click(x, footer)
		if got := docText(t, &h.w.doc); got != before {
			t.Fatalf("a click on u undo restored nothing:\n%s", got)
		}
	})
}

// keys presses each key and delivers what it starts before the next.
func (h *wsHarness) keys(keys ...string) {
	for _, k := range keys {
		h.press(k)
		h.run()
	}
}

// Whatever is opened over a list after a delete, u and then esc leave a
// document that is the original, or the original less the item where a form
// or a question is open and u is not offered.
func TestUndoNeverWritesOverAnotherItem(t *testing.T) {
	t.Parallel()
	toPart := func(down int) []string {
		return append(append([]string{"enter"}, slices.Repeat([]string{"down"}, down)...), "enter")
	}
	for _, c := range []struct {
		name, kind string
		depth      int // how many are open with the list on top
		over       []string
		waits      bool // u is not offered until what is open closes
	}{
		{"a rule", "rule", 1, []string{"enter"}, false},
		{"a tuple list", "rule", 1, toPart(5), false},
		{"a tuple form", "rule", 1, append(toPart(5), "enter"), true},
		{"a tuple form under the path picker", "rule", 1, append(toPart(5), "enter", "ctrl+p"), true},
		{"a test editor", "test", 1, []string{"enter"}, false},
		{"a test's name", "test", 1, []string{"enter", "enter"}, true},
		{"a tuple form", "tuple", 3, []string{"enter"}, true},
		{"a tuple form under the path picker", "tuple", 3, []string{"enter", "ctrl+p"}, true},
		{"a filter form", "filter", 3, []string{"enter"}, true},
		{"a filter form under the path picker", "filter", 3, []string{"enter", "ctrl+p"}, true},
		{"a variable form", "variable", 3, []string{"enter"}, true},
		{"a variable form under the path picker", "variable", 3, []string{"enter", "tab", "ctrl+p"}, true},
		{"a delete question", "rule", 1, []string{"d"}, true},
		{"a delete question", "tuple", 3, []string{"d"}, true},
	} {
		t.Run(c.kind+", "+c.name, func(t *testing.T) {
			h := loadedWs(t, threeOfEach)
			for _, k := range undoKinds {
				if k.kind == c.kind {
					k.open(h)
				}
			}
			p := h.w.active
			original := docText(t, &h.w.doc)
			deleteRow(h, 0)
			less := docText(t, &h.w.doc)
			h.keys(c.over...)
			if h.w.stacks[p].Depth() <= c.depth {
				t.Fatalf("nothing opened: %v", h.toastText())
			}
			if strings.HasSuffix(c.name, "path picker") {
				if _, ok := h.topOf(p).(*pathPicker); !ok {
					t.Fatalf("top is %T, want the path picker: %v", h.topOf(p), h.toastText())
				}
			}
			// A field takes u as text, so only what takes none is asked.
			if !h.w.stacks[p].Typing() {
				keys, _ := h.w.helpFront(80)
				if got := flat(plain(keys)); strings.Contains(got, "uundo") == c.waits {
					t.Fatalf("u should wait: %v, and the help says:\n%s", c.waits, plain(keys))
				}
				h.keys("u")
			}
			for range 5 {
				if h.w.stacks[p].Depth() > c.depth {
					h.keys("esc")
				}
			}
			want := original
			if c.waits {
				want = less
			}
			if got := docText(t, &h.w.doc); got != want {
				t.Fatalf("document:\n%s\nwant:\n%s", got, want)
			}
			// Out of the form, undo is offered again.
			if c.waits {
				h.undo()
				if got := docText(t, &h.w.doc); got != original {
					t.Fatalf("u after the form closed:\n%s\nwant:\n%s", got, original)
				}
			}
		})
	}
}

func TestUndoGoesBackToTheListDeletedFrom(t *testing.T) {
	t.Parallel()
	t.Run("from over it", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		deleteRow(h, 1)
		openPart(h, 5)
		h.undo()
		if _, ok := h.topOf(paneRules).(*rulesHub); !ok || h.selected() != "rule-1" {
			t.Fatalf("top is %T, want the rules on beta", h.topOf(paneRules))
		}
	})
	t.Run("from another pane", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		h.keys("3")
		deleteRow(h, 0)
		h.keys("enter", "1")
		h.undo()
		h.keys("3")
		if _, ok := h.topOf(paneTests).(*testList); !ok || h.selected() != "own-0" {
			t.Fatalf("top is %T, want the tests on the restored one", h.topOf(paneTests))
		}
	})
	t.Run("a question left open in another pane", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		before := docText(t, &h.w.doc)
		deleteRow(h, 0)
		h.keys("d")
		h.w.show(paneCheck) // the question takes every key and press
		h.undo()
		h.keys("1")
		if _, ok := h.topOf(paneRules).(*rulesHub); !ok {
			t.Fatalf("top is %T: the question outlived the rows it was about", h.topOf(paneRules))
		}
		if got := docText(t, &h.w.doc); got != before {
			t.Fatalf("not restored:\n%s", got)
		}
	})
	t.Run("the list was left", func(t *testing.T) {
		h := loadedWs(t, threeOfEach)
		before := docText(t, &h.w.doc)
		openPart(h, 5)
		deleteRow(h, 0)
		h.keys("esc", "up", "up", "up", "enter", "enter", "ctrl+p") // a variable
		depth := h.w.stacks[paneRules].Depth()
		h.undo()
		if got := h.w.stacks[paneRules].Depth(); got != depth {
			t.Fatalf("%d open, want %d as before", got, depth)
		}
		if got := docText(t, &h.w.doc); got != before {
			t.Fatalf("not restored:\n%s", got)
		}
	})
}

func TestTheDeleteToastGoesWithItsUndo(t *testing.T) {
	for name, end := range map[string]func(h *wsHarness){
		"used":   func(h *wsHarness) { h.undo() },
		"edit":   func(h *wsHarness) { h.keys("enter", "down", "enter", "down", "enter") },
		"reload": func(h *wsHarness) { h.w.reload() },
	} {
		h := loadedWs(t, threeOfEach)
		deleteRow(h, 2)
		end(h)
		if got := h.toastText(); strings.Contains(got, "deleted") {
			t.Errorf("%s: the delete's toast stayed: %q", name, got)
		}
	}
}

func TestUndoLeavesAHidingFilterAndTheCursor(t *testing.T) {
	h := loadedWs(t, threeOfEach)
	deleteRow(h, 0)
	h.press("/")
	h.typeText("gam")
	h.press("enter")
	h.run() // the filter's matches, which the program delivers as they come
	h.undo()
	if len(h.w.doc.Rules) != 3 {
		t.Fatal("not restored")
	}
	if got := h.selected(); got != "rule-2" {
		t.Fatalf("cursor on %q, want gamma still", got)
	}
	if !h.w.stacks[paneRules].FilterApplied() {
		t.Fatal("the filter was dropped")
	}
}

func TestUndoIsForgottenByAnyOtherChange(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(h *wsHarness){
		"an edit": func(h *wsHarness) {
			h.press("enter", "down", "enter", "down", "enter")
		},
		"an add": func(h *wsHarness) {
			openPart(h, 5)
			h.press("a")
			h.typeText("user:new")
			h.press("esc", "esc", "esc")
		},
		"a reload": func(h *wsHarness) {
			h.w.reload()
		},
		"a reload that fails to load": func(h *wsHarness) {
			if err := os.WriteFile(h.w.path, []byte("rules: ["), 0o600); err != nil {
				h.t.Fatal(err)
			}
			h.w.reload()
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := loadedWs(t, threeOfEach)
			deleteRow(h, 2)
			if h.w.sess.undo == nil {
				t.Fatal("nothing to undo after the delete")
			}
			change(h)
			h.run()
			before := docText(t, &h.w.doc)
			if h.w.sess.undo != nil {
				t.Fatalf("still remembered after %s", name)
			}
			h.undo()
			if got := docText(t, &h.w.doc); got != before {
				t.Fatalf("u changed the document:\n%s", got)
			}
		})
	}
}

func TestUndoAfterASave(t *testing.T) {
	h := loadedWs(t, threeOfEach)
	before := docText(t, &h.w.doc)
	deleteRow(h, 1)
	h.press("ctrl+s")
	h.run()
	if h.w.dirty {
		t.Fatal("the save failed")
	}
	h.undo()
	h.settleDebounce()
	if got := docText(t, &h.w.doc); got != before {
		t.Fatalf("not restored:\n%s", got)
	}
	if !h.w.dirty {
		t.Fatal("restoring a saved delete leaves the document unsaved")
	}
}

func TestUIsTextWhereTextIsTaken(t *testing.T) {
	h := loadedWs(t, threeOfEach)
	deleteRow(h, 0)
	h.press("/", "u")
	if len(h.w.doc.Rules) != 2 {
		t.Fatal("u in the filter undid the delete")
	}
	h.press("esc")
	openPart(h, 5)
	h.press("enter", "u")
	h.run()
	if len(h.w.doc.Rules) != 2 {
		t.Fatal("u in a field undid the delete")
	}
	if got := h.w.doc.Rules[0].Tuples[0].User; !strings.HasSuffix(got, "u") {
		t.Fatalf("u was not typed: %q", got)
	}
}

func TestUWaitsForAnythingInFront(t *testing.T) {
	for name, front := range map[string]struct{ in, out func(h *wsHarness) }{
		"a dialog":  {func(h *wsHarness) { h.press("d") }, func(h *wsHarness) { h.press("esc") }},
		"the help":  {func(h *wsHarness) { h.press("?") }, func(h *wsHarness) { h.press("?") }},
		"too small": {func(h *wsHarness) { h.resize(40, 10) }, func(h *wsHarness) { h.resize(100, 40) }},
	} {
		t.Run(name, func(t *testing.T) {
			h := loadedWs(t, threeOfEach)
			deleteRow(h, 0)
			front.in(h)
			h.undo()
			if len(h.w.doc.Rules) != 2 {
				t.Fatal("u undid the delete from behind " + name)
			}
			front.out(h)
			h.undo()
			if len(h.w.doc.Rules) != 3 {
				t.Fatal("undo was lost")
			}
		})
	}
}

// With nothing to undo u keeps paging the list up, and read-only never has any.
func TestUWithNothingToUndo(t *testing.T) {
	var b strings.Builder
	b.WriteString("version: \"1\"\nrules:\n")
	for i := range 40 {
		b.WriteString("  - name: r" + string(rune('a'+i%26)) + string(rune('a'+i/26)) +
			"\n    when: input.type == \"x\"\n    tuples:\n      - {user: \"user:a\", relation: viewer, object: \"doc:1\"}\n")
	}
	h := loadedWs(t, b.String())
	h.press("right") // the list's next page
	moved := h.selected()
	h.press("u")
	if h.selected() == moved {
		t.Fatalf("u did not page up from %q", moved)
	}

	ro := loadedWs(t, threeOfEach)
	ro.w.sess.ReadOnly = true
	ro.press("d", "y", "u")
	if len(ro.w.doc.Rules) != 3 {
		t.Fatal("read-only changed the document")
	}
	if slices.Contains(ro.w.keys(), "u undo") {
		t.Fatalf("read-only offers undo: %v", ro.w.keys())
	}
}
