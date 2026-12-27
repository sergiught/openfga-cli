package tui

import (
	"bufio"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// A reason that quotes a sample value with a newline in it still reads as one
// sentence.
func TestAReasonOverTwoLinesIsStillSaidInOneSentence(t *testing.T) {
	d := brokenDoc(`int(input.data.n) > 0`)
	d.Rules[0].Sample.Event = map[string]any{"data": map[string]any{"n": "a\nb"}}
	view := plain(previewOn(d, Focus{}).View(100, 40))
	if !strings.Contains(view, "(column 1).") || strings.Contains(view, "evaluation error") {
		t.Fatalf("the preview:\n%s", view)
	}
}

// A sample value can hold what reads as a position. The position of the fault is
// the one before the source line.
func TestAPositionInASampleValueIsNotTheFaultsPosition(t *testing.T) {
	const when = `int(input.data.n) > 0`
	d := brokenDoc(when)
	d.Rules[0].Sample.Event = map[string]any{"data": map[string]any{"n": "build (2:14) failed"}}
	ds := mapping.Evaluate(t.Context(), d, d.Rules[0].Sample.Event).Diagnostics
	if len(ds) == 0 {
		t.Fatal("no diagnostic")
	}
	say, code, column, ok := expressionFault(ds[0].Message)
	if !ok || column != 1 || code != when || !strings.Contains(say, "build (2:14) failed") {
		t.Fatalf("ok = %v, column = %d, line %q, sentence %q", ok, column, code, say)
	}
}

// cutInStatus is the error of a server that reads the request and closes the
// connection partway through its status line.
func cutInStatus(t *testing.T, sent string) error {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err == nil {
			_, _ = conn.Write([]byte(sent))
		}
	}()
	res, err := http.Post("http://"+l.Addr().String(), "application/json", strings.NewReader(""))
	if err == nil {
		_ = res.Body.Close()
		t.Fatal("the server answered")
	}
	return err
}

func TestAnAnswerCutInItsStatusLineLeavesDoubt(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for _, sent := range []string{"HTT", "HTTP/1.1 2", "HTTP/1.x 200 OK\r\n"} {
		t.Run(sent, func(t *testing.T) {
			h := failedApply(t, 2, 1, cutInStatus(t, sent))
			if body := h.applyBody(); !strings.Contains(body, flat("Event 1 may or may not have been applied.")) {
				t.Fatalf("the report:\n%s", h.view())
			}
		})
	}
}

// The test's own settings are not one more thing it expects.
func TestTheTestSettingsStandUnderChecks(t *testing.T) {
	d := editorDoc(t)
	h := newHarness(t, d, nil, openTestEditor)
	inOrder(t, plain(h.view(100, 40)), "EXPECTS", "member", "CHECKS", "Filter coverage")

	d = editorDoc(t)
	d.Rules[0].Filters = []mapping.TupleFilter{{Object: "organization:{{ input.data.object.organization.id }}"}}
	d.Tests[0].ExpectTupleFilters = []language.TupleFilter{}
	h = newHarness(t, d, nil, openTestEditor)
	inOrder(t, plain(h.view(100, 40)), "EXPECTS", "CHECKS", "Filters: not checked", "Filter coverage")
}

// Inside an iterator the preview shows one item, and the switch, the footer,
// the palette and the help all call it by the item's name.
func TestThePreviewCallsAnItemByItsName(t *testing.T) {
	h := freshWs(t, recipeDoc(t, "user.updated"))
	h.resize(150, 42)
	check := func(word, other string) {
		t.Helper()
		var names []string
		for _, a := range h.w.paneActions() {
			if a.key == "ctrl+t" {
				names = append(names, a.name)
			}
		}
		if len(names) != 1 || !strings.EqualFold(names[0], "preview "+word) {
			t.Fatalf("the palette offers %q, want preview %s", names, word)
		}
		if v := h.view(); !strings.Contains(v, "ctrl+t") || !strings.Contains(v, word) || strings.Contains(v, other) {
			t.Fatalf("the switch does not say %q:\n%s", word, v)
		}
		h.press("?")
		if v := h.view(); !strings.Contains(v, "the preview: file or "+word+";") {
			t.Fatalf("the help does not say %q:\n%s", word, v)
		}
		h.press("esc")
	}
	h.press("enter", "down", "down", "down", "enter") // the rule's Iterator row
	check("event", "preview input")
	h.press("down", "down", "enter") // its Tuples row
	check("identity", "preview identity payload")
	// The half on show is headed the same way, its tab too.
	h.press("ctrl+t")
	h.view() // the draw names the section
	if head, tabs := h.w.preview.Heading(); head != "identity payload" || !strings.Contains(plain(tabs), "identity") || strings.Contains(plain(tabs), "event") {
		t.Fatalf("heading %q, tabs %q", head, plain(tabs))
	}
}

// A server lost while the plan is made: nothing was sent, so it says only that
// the server did not answer, and r makes the plan again.
func TestAPlanThatLosesTheServerSaysSo(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	store := &fakeStore{readErr: errRefused}
	h := teamWs(t, store, `{"type": "roster", "team": "a", "users": ["1"]}`)
	h.resize(141, 38)
	h.press("p")
	h.settleApply()
	body := h.applyBody()
	for _, want := range []string{"✗ The server did not answer.", "r tries again.", "127.0.0.1:1 refused the connection"} {
		if !strings.Contains(body, flat(want)) {
			t.Fatalf("no %q:\n%s", want, h.view())
		}
	}
	if strings.Contains(body, flat("may or may not")) || strings.Contains(body, "dialtcp") {
		t.Fatalf("the screen:\n%s", h.view())
	}
	if v := h.view(); !strings.Contains(v, "r try again") {
		t.Fatalf("the footer does not offer r:\n%s", v)
	}
	store.readErr = nil
	h.press("r")
	h.settleApply()
	if h.w.apply.plan == nil || h.w.overlay != nil || strings.Contains(h.applyBody(), flat("did not answer")) {
		t.Fatalf("r did not plan again:\n%s", h.view())
	}
}

// With an apply still to resume, r stays the resume, and p is what tries the
// plan again.
func TestAPlanLostBesideAResumeLeavesRToTheResume(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	store := &fakeStore{failAt: 1}
	h := teamWs(t, store, `{"type": "roster", "team": "a", "users": ["1"]}`)
	h.resize(141, 38)
	h.planned()
	h.confirmApply()
	h.settleApply()
	store.readErr = errRefused
	h.press("p")
	h.settleApply()
	body := h.applyBody()
	if !strings.Contains(body, flat("p tries again.")) || strings.Contains(body, flat("r tries again.")) {
		t.Fatalf("the screen:\n%s", h.view())
	}
	if v := h.view(); !strings.Contains(v, "r resume") {
		t.Fatalf("the footer lost the resume:\n%s", v)
	}
	// The resume, lost the same way, is what r tries again.
	h.press("r")
	h.settleApply()
	if body := h.applyBody(); !strings.Contains(body, flat("r tries again.")) {
		t.Fatalf("the resume:\n%s", h.view())
	}
	store.readErr = nil
	h.press("r")
	h.settleApply()
	h.run()
	if h.confirming() == nil {
		t.Fatalf("r did not plan the resume and ask:\n%s", h.view())
	}
}

// An expected tuple half typed is asked about on the way out, as esc asks.
func TestQuitAsksAboutAHalfTypedExpectedTuple(t *testing.T) {
	for name, tc := range map[string]struct {
		open  []string
		title string
	}{
		"a new one": {[]string{"a"}, "Discard this tuple?"},
		"an edit":   {[]string{"down", "down", "enter"}, "Discard the changes?"},
	} {
		t.Run(name, func(t *testing.T) {
			h := loadedWs(t, contextSrc)
			h.press(append([]string{"3", "enter"}, tc.open...)...)
			h.typeText("x")
			h.press("ctrl+c")
			if v := h.view(); h.quit || !strings.Contains(v, tc.title) {
				t.Fatalf("no question:\n%s", v)
			}
			h.press("esc")
			if _, ok := h.topOf(paneTests).(*expectForm); !ok || h.quit {
				t.Fatalf("cancel did not keep the form:\n%s", h.view())
			}
			h.press("ctrl+c", "y")
			h.run()
			if !h.quit {
				t.Fatalf("y did not quit:\n%s", h.view())
			}
		})
	}
}

func TestQuitDoesNotAskAboutAnUntouchedExpectedTuple(t *testing.T) {
	h := openExpected(t)
	h.press("ctrl+c")
	h.run()
	if !h.quit {
		t.Fatalf("did not quit:\n%s", h.view())
	}
}
