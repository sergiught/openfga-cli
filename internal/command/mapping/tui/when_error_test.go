package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

const (
	brokenWhen = `input.type == "organization.member.added" || input.type == "organization.member.deleted" &&`
	tooEarly   = "The expression ends too early (column 91)."
)

// brokenDoc has one rule, matching events when when says so.
func brokenDoc(when string) *mapping.Document {
	return &mapping.Document{Rules: []mapping.Rule{{
		Name: "organization.member.added", When: when,
		Sample: &mapping.Sample{Label: "organization.member.added", Event: memberAddedEvent()},
		Tuples: []mapping.Tuple{{User: "user:a", Relation: "member", Object: "organization:b"}},
	}}}
}

func TestABrokenExpressionIsSaidInOneSentence(t *testing.T) {
	for when, want := range map[string]string{
		brokenWhen:                 tooEarly,
		`inpt.type == "a"`:         `There is nothing to read "type" from (column 6).`,
		`foo(input)`:               "It calls a function that does not exist (column 1).",
		`"a" + 1 == 2`:             `"+" does not work between text and a number (column 5).`,
		`input.type + 1 == 2`:      `"+" does not work between text and a number (column 12).`,
		`input.type == "abc`:       "A quote is not closed (column 19).",
		`input.type = "x"`:         `Unexpected token Operator("=") (column 12).`,
		`!input.type`:              "It needs true or false here, not text (column 1).",
		"true &&\n  input.type ==": "The expression ends too early (line 2, column 15).",
	} {
		c := previewOn(brokenDoc(when), Focus{})
		view := plain(c.View(100, 40))
		if !strings.Contains(view, want) {
			t.Errorf("%q: the preview lacks %q:\n%s", when, want, view)
		}
	}
}

// The preview shows the expression once under the sentence, as written, with a
// caret under the column, wrapped with it.
func TestThePreviewPointsAtTheColumn(t *testing.T) {
	for _, w := range []int{120, 50} {
		c := previewOn(brokenDoc(brokenWhen), Focus{})
		view := plain(c.View(w, 40))
		_, eval, _ := strings.Cut(view, "Preview")
		if strings.Contains(eval, `\"`) || strings.Contains(eval, "…") || strings.Contains(eval, "evaluation error") {
			t.Fatalf("%d columns: the raw message is shown:\n%s", w, eval)
		}
		if n := strings.Count(eval, `member.deleted"`); n != 1 {
			t.Fatalf("%d columns: the expression is shown %d times:\n%s", w, n, eval)
		}
		lines := strings.Split(eval, "\n")
		caret := -1
		for i, l := range lines {
			if strings.TrimSpace(l) == "^" {
				caret = i
			}
		}
		if caret < 1 {
			t.Fatalf("%d columns: no caret:\n%s", w, eval)
		}
		above := strings.TrimRight(lines[caret-1], " ")
		if !strings.HasSuffix(above, "&&") || strings.Index(lines[caret], "^") != len(above)-1 {
			t.Fatalf("%d columns: the caret is not under the last character:\n%s", w, eval)
		}
	}
}

func TestTheCheckRowLeadsWithTheSentence(t *testing.T) {
	d := brokenDoc(brokenWhen)
	fs := mapping.FindingsFrom(mapping.Evaluate(context.Background(), d, nil).Diagnostics)
	fs[0].Rule, fs[0].Section = 0, "trigger"
	h := newHarness(t, d, nil, openCheck(fs, "", "", nil))
	if v := plain(h.view(62, 14)); !strings.Contains(v, tooEarly+" — ") {
		t.Fatalf("the row does not lead with the sentence:\n%s", v)
	}
}

func TestTheTriggerFormSaysWhatIsWrongUnderWhen(t *testing.T) {
	d := brokenDoc(`input.type == "a`)
	h := newHarness(t, d, nil, openTrigger)
	lines := strings.Split(plain(h.view(60, 20)), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasSuffix(last, "A quote is not closed (column 17).") {
		t.Fatalf("no sentence under the When field:\n%s", strings.Join(lines, "\n"))
	}
	h.press("tab")
	h.typeText(`"`)
	if v := plain(h.view(60, 20)); strings.Contains(v, "A quote is not closed") {
		t.Fatalf("the sentence stays after the fix:\n%s", v)
	}
}

// Typing goes where the person was sent to fix something.
func TestTheTriggerFormStartsInTheFieldToFix(t *testing.T) {
	const src = "version: \"1\"\nrules:\n  - name: broken\n    when: 'true'\n" +
		"    tuples:\n      - user: user:a\n        relation: member\n        object: organization:b\n"
	focused := func(h *wsHarness) string {
		t.Helper()
		h.typeText("Z")
		r := h.w.doc.Rules[0]
		switch {
		case strings.HasSuffix(r.Name, "Z"):
			return "Rule name"
		case strings.HasSuffix(r.When, "Z"):
			return "When"
		}
		t.Fatalf("typing changed neither field: %+v\n%s", r, h.view())
		return ""
	}

	h := loadedWsWith(t, src, Options{})
	h.resize(141, 38)
	h.w.doc.Rules[0].When = "input.type =="
	h.w.runCheck()
	h.press("2", "enter")
	if got := focused(h); got != "When" {
		t.Fatalf("from the Check row the focus is in %s", got)
	}

	for _, tc := range []struct {
		isNew bool
		want  string
	}{{false, "When"}, {true, "Rule name"}} {
		d := brokenDoc("true")
		d.Rules[0].New = tc.isNew
		sp := newHarness(t, d, nil, openSpoke)
		sp.press("enter") // the Trigger row
		f := topAs[*triggerForm](t, sp)
		if got := f.form.FocusedLabel(); !strings.HasPrefix(got, tc.want) {
			t.Fatalf("new = %v: the focus is in %s, want %s", tc.isNew, got, tc.want)
		}
	}
}
