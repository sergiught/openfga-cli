package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// wsHarness drives a workspace the way the program does, except that commands
// run only when the test says so.
type wsHarness struct {
	t    *testing.T
	w    *workspace
	cmds []tea.Cmd // returned, not run
	quit bool      // a command run returned tea.Quit
}

// newWsHarness opens o at 120×40. the model dialog is skipped (it opens from
// Init, which this does not call), so the workspace starts with no model.
func newWsHarness(t *testing.T, o opened, opts Options) *wsHarness {
	t.Helper()
	h := &wsHarness{t: t, w: newWorkspace(context.Background(), opts, o)}
	h.cmds = append(h.cmds, h.w.initStacks())
	h.resize(120, 40)
	return h
}

// loadedWs opens src written to a mapping file of its own.
func loadedWs(t *testing.T, src string) *wsHarness {
	t.Helper()
	return loadedWsWith(t, src, Options{})
}

// loadedWsWith is loadedWs with opts.
func loadedWsWith(t *testing.T, src string, opts Options) *wsHarness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mapping.yaml")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := openPath(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return newWsHarness(t, o, opts)
}

// applyStoreID is the store applyTarget writes to.
const applyStoreID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

// applyTarget is an Apply target on store: store acme, profile default.
func applyTarget(store *fakeStore) *ApplyTarget {
	return &ApplyTarget{
		StoreID: applyStoreID,
		Profile: "default",
		Name:    func(context.Context) string { return "acme" },
		Reader:  store,
		Writer:  store,
		Hints:   func(error) []string { return nil },
		Resume: func(path, eventsPath string, from int) string {
			return fmt.Sprintf("ofga mappings apply %s --events %s --from-event %d", path, eventsPath, from)
		},
	}
}

// applyWs opens src, written to a mapping file of its own, with an Apply
// target on store.
func applyWs(t *testing.T, src string, store *fakeStore) *wsHarness {
	t.Helper()
	return loadedWsWith(t, src, Options{Apply: applyTarget(store)})
}

// freshWs opens d as a file the first save creates.
func freshWs(t *testing.T, d *mapping.Document) *wsHarness {
	t.Helper()
	return newWsHarness(t, opened{path: filepath.Join(t.TempDir(), "mapping.yaml"), doc: d}, Options{})
}

// wsKey is key() plus the keys only the workspace binds, built the way the
// terminal sends them.
func wsKey(s string) tea.KeyPressMsg {
	switch s {
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	}
	return key(s)
}

func (h *wsHarness) press(keys ...string) {
	for _, k := range keys {
		h.send(wsKey(k))
	}
}

func (h *wsHarness) typeText(s string) {
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func (h *wsHarness) send(msg tea.Msg) {
	if cmd := h.w.Update(msg); cmd != nil {
		h.cmds = append(h.cmds, cmd)
	}
}

func (h *wsHarness) resize(w, ht int) { h.send(tea.WindowSizeMsg{Width: w, Height: ht}) }

func (h *wsHarness) view() string { return plain(h.w.View()) }

// run runs the queued commands once, feeding their messages back. What those
// return is queued, not run. A timer (a debounce, a toast's expiry, a cursor
// blink) is dropped, and so is a command still running after the round's
// deadline: settleDebounce stands in for the one that matters.
func (h *wsHarness) run() {
	// Long enough for a slow machine under -race, short of checkDelay. That
	// makes a debounce tick unlikely inside a round, not impossible: a slow
	// round can still let one through, which is why runWithin drops it.
	h.runWithin(200 * time.Millisecond)
}

func (h *wsHarness) runWithin(limit time.Duration) {
	cmds := h.cmds
	h.cmds = nil
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	for _, msg := range collect(ctx, cmds) {
		if _, ok := msg.(tea.QuitMsg); ok {
			h.quit = true
			continue
		}
		// debounceMsg is dropped: a slow round (the race detector) can outlast
		// checkDelay and let a tick through, and a test that did not ask for
		// it must not see one. Tests settle the debounce themselves.
		if _, ok := msg.(debounceMsg); ok {
			continue
		}
		h.send(msg)
	}
}

// collect runs cmds side by side and returns their messages in order, batches
// opened up, with timers and what has not returned by ctx's deadline left out.
//
// A command seen waiting in a timer (see waitsInTimer) is dropped there and
// then, so a round lasts as long as its real work and not until the deadline.
//
// A batch is told from a slow command structurally: its command returns at
// once, with a tea.BatchMsg, and collect marks the command as a batch before
// recursing. At the deadline a marked command is waited for, which is quick,
// because the commands inside it stop at the same deadline; any other one still
// running is dropped. A slow round can still let a debounce tick return before
// it is looked at; run drops those, since it discards every debounceMsg.
func collect(ctx context.Context, cmds []tea.Cmd) []tea.Msg {
	type result struct {
		msgs  chan []tea.Msg
		batch chan struct{} // closed once the command is known to be a batch
		id    atomic.Value  // the string goroutineID of the command
	}
	results := make([]*result, len(cmds))
	for i, cmd := range cmds {
		if cmd == nil {
			continue
		}
		r := &result{msgs: make(chan []tea.Msg, 1), batch: make(chan struct{})}
		results[i] = r
		go func() {
			r.id.Store(goroutineID())
			switch msg := cmd().(type) {
			case nil:
				r.msgs <- nil
			case tea.BatchMsg:
				close(r.batch)
				r.msgs <- collect(ctx, msg)
			default:
				r.msgs <- []tea.Msg{msg}
			}
		}()
	}
	var out []tea.Msg
next:
	for _, r := range results {
		if r == nil {
			continue
		}
		for wait, late := time.Millisecond, false; !late; wait = min(2*wait, 20*time.Millisecond) {
			select {
			case msgs := <-r.msgs:
				out = append(out, msgs...)
				continue next
			case <-ctx.Done():
				late = true
			case <-time.After(wait):
				if id, _ := r.id.Load().(string); waitsInTimer(id) {
					continue next
				}
			}
		}
		select {
		case <-r.batch:
			out = append(out, <-r.msgs...)
		case msgs := <-r.msgs:
			out = append(out, msgs...)
		default:
		}
	}
	return out
}

// goroutineID is the start of the calling goroutine's stack dump, "goroutine 7 ".
func goroutineID() string {
	buf := make([]byte, 64)
	id, _, _ := strings.Cut(string(buf[:runtime.Stack(buf, false)]), "[")
	return id
}

// waitsInTimer reports whether the goroutine called id sits in a tea.Tick or a
// cursor's blink. The stack tells, because the workspace wraps the commands of
// its panes and a wrapped timer looks like any other command from outside.
func waitsInTimer(id string) bool {
	buf := make([]byte, 1<<16)
	n := runtime.Stack(buf, true)
	for n == len(buf) {
		buf = make([]byte, 2*len(buf))
		n = runtime.Stack(buf, true)
	}
	for stack := range strings.SplitSeq(string(buf[:n]), "\n\n") {
		if id != "" && strings.HasPrefix(stack, id) {
			return strings.Contains(stack, "bubbletea/v2.Tick") || strings.Contains(stack, "/cursor.")
		}
	}
	return false
}

// settleDebounce sends the current debounce tick, as if typing had paused.
func (h *wsHarness) settleDebounce() { h.send(debounceMsg{gen: h.w.gen}) }

// topOf is the component on top of pane p's stack.
func (h *wsHarness) topOf(p pane) component { return h.w.stacks[p].top() }

func TestCollectKeepsNestedBatchesAndDropsTimers(t *testing.T) {
	timer := func(d time.Duration, msg tea.Msg) tea.Cmd {
		return func() tea.Msg { time.Sleep(d); return msg }
	}
	for range 20 {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		got := collect(ctx, []tea.Cmd{
			timer(3*time.Second, "toast"),
			timer(250*time.Millisecond, debounceMsg{gen: 1}),
			tea.Batch(timer(3*time.Second, "expiry"), tea.Batch(timer(3*time.Second, "x"), tea.Quit)),
		})
		cancel()
		if len(got) != 1 {
			t.Fatalf("collected %v, want only the quit", got)
		}
		if _, ok := got[0].(tea.QuitMsg); !ok {
			t.Fatalf("collected %T, want tea.QuitMsg", got[0])
		}
	}
}

// A round does not wait for its deadline because a timer is among its commands.
func TestCollectDropsATimerWithoutWaitingForTheDeadline(t *testing.T) {
	never := func(time.Time) tea.Msg { return "tick" }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := collect(ctx, []tea.Cmd{
		tea.Tick(time.Hour, never),
		tagged(paneRules, 0, tea.Tick(time.Hour, never)),
		tagged(paneRules, 0, tea.Batch(tea.Tick(time.Hour, never), tea.Quit)),
		func() tea.Msg { time.Sleep(50 * time.Millisecond); return "slow" },
	})
	if ctx.Err() != nil {
		t.Fatal("waited for the deadline")
	}
	if len(got) != 2 || got[1] != "slow" {
		t.Fatalf("collected %v, want the quit and the slow command's message", got)
	}
}
