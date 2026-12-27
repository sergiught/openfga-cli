package tui

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/openfga/mapper/language"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// failingWriter fails the at-th write with err, and passes the others on.
type failingWriter struct {
	store *fakeStore
	n, at int
	err   error
}

func (f *failingWriter) Write(ctx context.Context, writes, deletes []language.Tuple) error {
	f.n++
	if f.n == f.at {
		return f.err
	}
	return f.store.Write(ctx, writes, deletes)
}

const writeURL = "http://127.0.0.1:1/stores/s/write"

// The errors the client hands back, shaped as net/http shapes them.
var (
	errRefused = &url.Error{Op: "Post", URL: writeURL, Err: &net.OpError{Op: "dial", Net: "tcp",
		Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}}
	errTimedOut  = &url.Error{Op: "Post", URL: writeURL, Err: context.DeadlineExceeded}
	errCut       = &url.Error{Op: "Post", URL: writeURL, Err: io.EOF}
	errGateway   = &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusGatewayTimeout}, Message: "upstream timed out"}
	errNoSignIn  = &url.Error{Op: "Post", URL: writeURL, Err: &url.Error{Op: "Post", URL: "http://127.0.0.1:2/token", Err: errRefused.Err}}
	errRefusedIt = &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusBadRequest}, Message: "type not found"}
)

// failedApply applies events events, whose at-th write fails with err.
func failedApply(t *testing.T, events, at int, err error) *wsHarness {
	t.Helper()
	store := &fakeStore{}
	h := teamWs(t, store, added(events))
	h.w.opts.Apply.Writer = &failingWriter{store: store, at: at, err: err}
	h.resize(141, 38)
	h.planned()
	h.confirmApply()
	h.settleApply()
	return h
}

func TestAFailedApplySaysWhatIsApplied(t *testing.T) {
	for name, tc := range map[string]struct {
		events, at int
		err        error
		want       []string
		not        []string
	}{
		"refused before the first event": {6, 1, errRefused,
			[]string{"✗ The server did not answer. No events applied.", "r resumes.", "127.0.0.1:1 refused the connection"},
			[]string{"may or may not"}},
		"refused in the middle": {6, 3, errRefused,
			[]string{"✗ The server stopped answering at event 3 of 6. Events 1 and 2 are applied.", "r resumes with event 3."},
			[]string{"may or may not"}},
		"refused at the second event": {6, 2, errRefused,
			[]string{"at event 2 of 6. Event 1 is applied."}, nil},
		"refused late": {6, 5, errRefused,
			[]string{"at event 5 of 6. Events 1 to 4 are applied."}, nil},
		"timed out": {6, 3, errTimedOut,
			[]string{"at event 3 of 6. Events 1 and 2 are applied.",
				"Event 3 may or may not have been applied. r sends it again, which is safe.",
				"127.0.0.1:1 took too long to answer"},
			[]string{"r resumes"}},
		"timed out at the first event": {6, 1, errTimedOut,
			[]string{"✗ The server did not answer.", "Event 1 may or may not have been applied."},
			[]string{"No events applied", "not applied", "nothing"}},
		"cut answer": {6, 1, errCut,
			[]string{"Event 1 may or may not have been applied.", "the connection to 127.0.0.1:1 was cut"},
			[]string{"No events applied"}},
		"gateway timeout": {6, 3, errGateway,
			[]string{"✗ The server had an error at event 3 of 6.", "Event 3 may or may not have been applied.", "upstream timed out"},
			[]string{"504"}},
		"no sign-in server": {6, 1, errNoSignIn,
			[]string{"✗ The sign-in server did not answer. No events applied.", "127.0.0.1:2 refused the connection"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			useIcons(t, icons.ModeUnicode)
			h := failedApply(t, tc.events, tc.at, tc.err)
			body := h.applyBody()
			for _, want := range tc.want {
				if !strings.Contains(body, flat(want)) {
					t.Errorf("the report lacks %q:\n%s", want, h.view())
				}
			}
			for _, not := range append(tc.not, "ofga mappings", "ofga profiles", "OPENFGA", "dial tcp", `Post "`, "r resume from") {
				if strings.Contains(body, flat(not)) {
					t.Errorf("the report says %q:\n%s", not, h.view())
				}
			}
			if !slices.Contains(h.w.keys(), "r resume") {
				t.Errorf("keys = %v", h.w.keys())
			}
			mw, mh := h.w.mainSize()
			if raw := h.w.paneBody(paneApply, mw, mh); !strings.Contains(raw, viz.Fg(style.Red, "✗ The s")[:12]) {
				t.Errorf("the headline is not red:\n%q", raw)
			}
		})
	}
}

// A refusal is not a lost server: it keeps the report with the server's words.
func TestARefusedWriteKeepsItsReport(t *testing.T) {
	h := failedApply(t, 6, 3, errRefusedIt)
	body := h.applyBody()
	for _, want := range []string{"applied events 1-2; event 3 failed", "type not found", "r resume from event 3"} {
		if !strings.Contains(body, flat(want)) {
			t.Fatalf("the report lacks %q:\n%s", want, h.view())
		}
	}
}

func TestAWrittenPlanStaysUntilTheSelectionChanges(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	h := teamWs(t, &fakeStore{}, added(2))
	h.resize(141, 38)
	h.planned()
	h.confirmApply()
	h.settleApply()
	written := []string{"✓ Sent 2 writes and 0 deletes across 2 events to store acme",
		"+ user:1 member team:a", "+ user:2 member team:a"}
	h.press("1", "4") // leaving the pane keeps it
	for _, want := range written {
		if !strings.Contains(h.applyBody(), flat(want)) {
			t.Fatalf("after the apply the pane lacks %q:\n%s", want, h.view())
		}
	}
	h.press("space")
	if body := h.applyBody(); strings.Contains(body, "✓Sent") || strings.Contains(body, "+user:1") {
		t.Fatalf("the sent plan outlived the selection:\n%s", h.view())
	}
}

// The record kept for a store left behind is of runs that did not finish.
func TestAWrittenPlanIsNoRecordOfAnotherStore(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	h := teamWs(t, &fakeStore{}, added(2))
	h.planned()
	h.confirmApply()
	h.settleApply()
	h.w.apply.leaveStore(applyStoreID, "acme")
	if len(h.w.apply.earlier) != 0 {
		t.Fatalf("earlier = %+v", h.w.apply.earlier)
	}
}

func TestThePlanSaysTheStoreMayHaveSomeAlready(t *testing.T) {
	h := teamWs(t, &fakeStore{}, added(1))
	h.resize(141, 38)
	h.planned()
	if want := "The store may have some of these already."; !strings.Contains(h.applyBody(), flat(want)) {
		t.Fatalf("the plan lacks %q:\n%s", want, h.view())
	}
}

func TestOneBlankRowOverTheCount(t *testing.T) {
	h := teamWs(t, &fakeStore{}, added(3))
	h.resize(141, 38)
	check := func() {
		t.Helper()
		mw, mh := h.w.mainSize()
		rows := strings.Split(plain(h.w.paneBody(paneApply, mw, mh)), "\n")
		at := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, "3 events selected") })
		if at < 2 || strings.TrimSpace(rows[at-1]) != "" || !strings.Contains(rows[at-2], "paste 3") {
			t.Fatalf("over the count:\n%s", strings.Join(rows, "\n"))
		}
	}
	check()
	h.planned()
	check()
}

func TestAnEventNamedAfterItsTypeSaysItOnce(t *testing.T) {
	h := applyWs(t, twoRules, &fakeStore{})
	h.press("4")
	h.w.apply.events = []applyEvent{
		{label: "test organization.member.added", payload: map[string]any{"type": "organization.member.added"}},
		{label: "test added", payload: map[string]any{"type": "organization.member.added"}},
	}
	h.w.apply.refresh()
	body := h.applyBody()
	if strings.Contains(body, flat("test organization.member.added · ")) ||
		!strings.Contains(body, flat("test added · organization.member.added")) {
		t.Fatalf("the list:\n%s", h.view())
	}
}

func TestAStoreNameThatDidNotArriveIsAskedAgain(t *testing.T) {
	h := applyWs(t, teamRules, &fakeStore{})
	names := []string{"", "acme"}
	h.w.opts.Apply.Name = func(context.Context) string {
		name := names[0]
		names = names[1:]
		return name
	}
	h.press("4")
	h.run()
	h.press("1", "4")
	h.run()
	if h.w.storeName != "acme" {
		t.Fatalf("store name = %q", h.w.storeName)
	}
}

func TestChoosingAStoreIsAButton(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	h := loadedWsWith(t, twoRules, Options{
		Stores:   func(context.Context) ([]Store, error) { return nil, nil },
		UseStore: func(string) (*ApplyTarget, string) { return nil, "" },
	})
	h.resize(141, 38)
	h.press("4")
	mw, mh := h.w.mainSize()
	raw := h.w.paneBody(paneApply, mw, mh)
	want := widget.Button{ID: titleRegion + "s", Label: "Choose a store", Key: "s", Main: true}.View()
	if !strings.Contains(raw, want) {
		t.Fatalf("no button %q in:\n%q", want, raw)
	}
}

// An event of more tuples than one request takes can have had some of its
// requests through, though the last one was never sent.
func TestASplitEventMayBePartlyApplied(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	f, ok := serverFailure(&net.DNSError{Err: "no such host", Name: "fga.invalid"})
	if !ok {
		t.Fatal("a name that does not resolve is a lost server")
	}
	f.unsent = true
	c := newApplyView(nil, "")
	c.setLost(f, &mapping.Plan{Events: []mapping.EventPlan{{Index: 1, Atomic: false}}}, 0)
	got := flat(strings.Join(c.below(100), "\n"))
	for _, want := range []string{
		"✗ The server did not answer.", "Event 1 may be partly applied.",
		"r sends it again, which is safe.", "there is no server named fga.invalid",
	} {
		if !strings.Contains(got, flat(want)) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, flat("No events applied")) {
		t.Errorf("claims nothing was applied: %q", got)
	}
}
