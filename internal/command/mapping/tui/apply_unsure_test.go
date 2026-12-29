package tui

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/openfga/mapper/language"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// failNext makes the next write of h fail with err, plans from where r says,
// and applies.
func failNext(h *wsHarness, store *fakeStore, err error) {
	h.t.Helper()
	h.w.opts.Apply.Writer = &failingWriter{store: store, at: 1, err: err}
	h.press("r")
	h.settleApply()
	h.run()
	if h.confirming() == nil {
		h.t.Fatalf("r opened no question:\n%s", h.view())
	}
	h.press("y")
	h.settleApply()
}

// A second try that fails says nothing about what the first one did.
func TestAResumeKeepsTheDoubtAboutItsEvent(t *testing.T) {
	const doubt1 = "Event 1 may or may not have been applied."
	for name, tc := range map[string]struct {
		at          int
		again       error
		want, never []string
	}{
		"then refused": {1, errRefused,
			[]string{"✗ The server did not answer.", doubt1, "r sends it again, which is safe."},
			[]string{"No events applied"}},
		"then refused in the middle": {3, errRefused,
			[]string{"Events 1 and 2 are applied.", "Event 3 may or may not have been applied."},
			[]string{"r resumes"}},
		"then a refusal": {1, errRefusedIt,
			[]string{"event 1 failed", "type not found", doubt1},
			[]string{"no events applied"}},
	} {
		t.Run(name, func(t *testing.T) {
			useIcons(t, icons.ModeUnicode)
			store := &fakeStore{}
			h := teamWs(t, store, added(6))
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: tc.at, err: errTimedOut}
			h.resize(141, 38)
			h.planned()
			h.confirmApply()
			h.settleApply()
			// Twice, so that a try that was not sent does not drop the doubt.
			for range 2 {
				failNext(h, store, tc.again)
				body := h.applyBody()
				for _, want := range tc.want {
					if !strings.Contains(body, flat(want)) {
						t.Fatalf("the report lacks %q:\n%s", want, h.view())
					}
				}
				for _, never := range tc.never {
					if strings.Contains(body, flat(never)) {
						t.Fatalf("the report says %q:\n%s", never, h.view())
					}
				}
			}
		})
	}
}

func TestTheDoubtEndsWithItsEventOrTheSelection(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for name, end := range map[string]func(*wsHarness, *fakeStore){
		"the event is sent": func(h *wsHarness, store *fakeStore) {
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: 2, err: errRefused}
			h.press("r")
			h.settleApply()
			h.run()
			h.press("y")
			h.settleApply()
		},
		"the selection changes": func(h *wsHarness, _ *fakeStore) {
			h.press("space", "space")
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			h := teamWs(t, store, added(3))
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: 1, err: errTimedOut}
			h.resize(141, 38)
			h.planned()
			h.confirmApply()
			h.settleApply()
			end(h, store)
			if h.w.apply.unsure != 0 {
				t.Fatalf("unsure = %d:\n%s", h.w.apply.unsure, h.view())
			}
		})
	}
}

// A certificate or a redirect the client will not take is no lost server:
// trying again does not help, and the hints say what would.
func TestAnErrorThatIsNoLostServerKeepsItsReport(t *testing.T) {
	for name, why := range map[string]error{
		"certificate": &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}},
		"redirect":    errors.New("refusing HTTP redirect from http://a to http://b"),
		"tls alert":   &net.OpError{Op: "remote error", Err: errors.New("tls: bad certificate")},
	} {
		t.Run(name, func(t *testing.T) {
			err := &url.Error{Op: "Post", URL: writeURL, Err: why}
			if _, ok := serverFailure(err); ok {
				t.Fatalf("%v is taken for a lost server", err)
			}
			useIcons(t, icons.ModeUnicode)
			store := &fakeStore{}
			h := teamWs(t, store, added(2))
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: 1, err: err}
			h.w.opts.Apply.Hints = func(error) []string { return []string{"the hint"} }
			h.resize(141, 38)
			h.planned()
			h.confirmApply()
			h.settleApply()
			body := h.applyBody()
			for _, want := range []string{"event 1 failed", "the hint"} {
				if !strings.Contains(body, flat(want)) {
					t.Fatalf("the report lacks %q:\n%s", want, h.view())
				}
			}
			if strings.Contains(body, flat("may or may not")) || strings.Contains(body, flat("which is safe")) {
				t.Fatalf("the report:\n%s", h.view())
			}
		})
	}
}

func TestABrokenWriteIsALostServer(t *testing.T) {
	f, ok := serverFailure(&url.Error{Op: "Post", URL: writeURL,
		Err: &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}})
	if !ok || f.unsent || f.cause != "the connection to 127.0.0.1:1 was cut" {
		t.Fatalf("ok = %v, %+v", ok, f)
	}
}

// A load balancer's error page is no JSON, so the SDK has no message for it.
func TestAServerErrorWithNoReasonSaysSo(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	h := failedApply(t, 2, 1, &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusBadGateway}})
	body := h.applyBody()
	if !strings.Contains(body, flat("it answered with an error and no reason")) ||
		strings.Contains(body, flat("it answered:")) || strings.Contains(body, "502") {
		t.Fatalf("the report:\n%s", h.view())
	}
}

// p plans from the first event again, which does not undo the doubt either.
func TestANewPlanDoesNotSayNoEventsAppliedOverADoubt(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for name, tc := range map[string]struct {
		err    error
		failed string
	}{
		"refused":   {errRefused, "✗ The server did not answer."},
		"a refusal": {errRefusedIt, "event 1 failed"},
	} {
		t.Run(name, func(t *testing.T) {
			err, failed := tc.err, tc.failed
			store := &fakeStore{}
			h := teamWs(t, store, added(3))
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: 3, err: errTimedOut}
			h.resize(141, 38)
			h.planned()
			h.confirmApply()
			h.settleApply()
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: 1, err: err}
			h.planned()
			h.confirmApply()
			h.settleApply()
			// With its punctuation: the temp path holds the test's name.
			body := h.applyBody()
			if !strings.Contains(body, flat(failed)) || strings.Contains(body, flat("No events applied.")) ||
				strings.Contains(body, flat("no events applied;")) {
				t.Fatalf("the report:\n%s", h.view())
			}
		})
	}
}

type writerFunc func() error

func (f writerFunc) Write(context.Context, []language.Tuple, []language.Tuple) error { return f() }

// What is left of an event sent in several requests can fit in one. A try of
// it that is never sent does not undo what an earlier request wrote.
func TestARestOfAnEventDoesNotSayNoEventsApplied(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for name, tc := range map[string]struct {
		first, second error
		doubt         bool
	}{
		"then never sent":    {nil, errRefused, true},
		"then refused":       {nil, errRefusedIt, true},
		"then stopped":       {nil, nil, true},
		"refused from start": {errRefusedIt, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			h := teamWs(t, store, added(1))
			var stop context.CancelFunc
			n := 0
			h.w.opts.Apply.Writer = writerFunc(func() error {
				if n++; n == 1 {
					if tc.second == nil {
						stop()
					}
					return tc.first
				}
				return tc.second
			})
			h.resize(141, 38)
			ep := &h.planned().Events[0]
			gone := ep.Changes[0]
			gone.Action = language.ActionDelete
			ep.Atomic, ep.Changes = false, append(ep.Changes, gone)
			h.confirmApply()
			stop = h.w.applyCancel
			h.settleApply()
			require.Contains(t, h.applyBody(), flat("may be partly"))
			for range 2 {
				failNext(h, store, errRefused)
				body := h.applyBody()
				require.Equal(t, tc.doubt, strings.Contains(body, flat(mayBeApplied(1))), body)
				require.Equal(t, !tc.doubt, strings.Contains(body, flat("No events applied.")), body)
			}
		})
	}
}
