// Package apilog captures OpenFGA HTTP traffic. It is transport-level and
// independent of the TUI: the playground buffers entries in a Recorder for its
// API Logs view, and `ofga --debug` streams them to stderr via a TraceWriter.
package apilog

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Entry is one captured HTTP attempt. Bodies are stored capped (see Transport);
// Err is set only on a transport-level failure, not on an HTTP error status.
type Entry struct {
	Time                time.Time
	Method              string
	URL                 string
	ReqHeaders          http.Header
	ReqBody             []byte
	Status              int
	StatusText          string
	RespHeaders         http.Header
	RespBody            []byte
	Elapsed             time.Duration
	RequestID           string
	ServerQueryDuration string
	Err                 string
	Attempt             int

	// ID tells one attempt from the others, from the time it is sent.
	ID uint64
	// Pending is that no answer has come yet.
	Pending bool
	// Stopped is that the program cancelled the request itself: Err is then
	// no fault of the server's.
	Stopped bool
	// Tag is what WithTag put on the request's context.
	Tag int
	// ReqCut is that ReqBody is only the start of what was sent.
	ReqCut bool
}

type tagKey struct{}

// WithTag marks the requests made with ctx, so that what made them can find
// their entries.
func WithTag(ctx context.Context, tag int) context.Context {
	return context.WithValue(ctx, tagKey{}, tag)
}

// Sink receives each captured entry as it completes. The playground buffers
// them in a Recorder to render its API Logs view; the CLI's --debug streams
// them straight to stderr through a TraceWriter. Transport talks to this
// interface so neither consumer has to care what the other does.
//
// Add is called from HTTP goroutines and may run concurrently, so
// implementations must be safe for concurrent use.
type Sink interface {
	Add(Entry)
}

// Recorder is a concurrency-safe ring buffer of the most recent entries. Add is
// called from HTTP goroutines; Snapshot is read from the UI goroutine.
type Recorder struct {
	mu      sync.Mutex
	entries []Entry
	cap     int
	index   int
	full    bool
	total   int // entries ever added, cleared ones too
	notify  func()
	ids     uint64
	version uint64 // counts the changes to what is listed
	cleared uint64 // the last ID given out before the latest Clear
	// waiting are the requests sent and not yet answered, oldest first. They
	// stay out of the ring, which holds finished attempts only.
	waiting []Entry
}

// NewRecorder returns a Recorder holding at most capacity entries.
func NewRecorder(capacity int) *Recorder {
	return &Recorder{
		entries: make([]Entry, capacity),
		cap:     capacity,
	}
}

// Add appends e, evicting the oldest entry past capacity, then fires notify.
func (r *Recorder) Add(e Entry) {
	r.mu.Lock()
	// A request answered after a Clear does not come back.
	if e.ID != 0 && e.ID <= r.cleared {
		r.mu.Unlock()
		return
	}
	if e.ID == 0 {
		r.ids++
		e.ID = r.ids
	}
	r.waiting = slices.DeleteFunc(r.waiting, func(w Entry) bool { return w.ID == e.ID })
	r.entries[r.index] = e
	r.index++
	r.total++
	r.version++
	if r.index >= r.cap {
		r.index = 0
		r.full = true
	}
	n := r.notify
	r.mu.Unlock()

	if n != nil {
		n()
	}
}

// Start lists e as sent and not yet answered, and returns the ID under which
// Add finishes it.
func (r *Recorder) Start(e Entry) uint64 {
	r.mu.Lock()
	r.ids++
	e.ID, e.Pending = r.ids, true
	r.waiting = append(r.waiting, e)
	r.version++
	n := r.notify
	r.mu.Unlock()

	if n != nil {
		n()
	}
	return e.ID
}

// Tagged is whether a request made WithTag(tag) is listed.
func (r *Recorder) Tagged(tag int) bool {
	return slices.ContainsFunc(r.All(), func(e Entry) bool { return e.Tag == tag })
}

// Has is whether the request with this ID is still listed.
func (r *Recorder) Has(id uint64) bool {
	return slices.ContainsFunc(r.All(), func(e Entry) bool { return e.ID == id })
}

// Version differs whenever All would answer differently.
func (r *Recorder) Version() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.version
}

// Held is how many entries All lists, without copying them.
func (r *Recorder) Held() int {
	n := r.Len()
	r.mu.Lock()
	defer r.mu.Unlock()
	return n + len(r.waiting)
}

// Waiting returns the requests still unanswered, oldest first.
func (r *Recorder) Waiting() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.waiting)
}

// All returns the finished attempts and then the waiting ones, oldest first,
// taken at one moment so that none is missed or listed twice.
func (r *Recorder) All() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append(r.snapshot(), r.waiting...)
}

// Snapshot returns an independent copy of the buffer, oldest first.
func (r *Recorder) Snapshot() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot()
}

func (r *Recorder) snapshot() []Entry {
	var result []Entry
	if !r.full {
		result = make([]Entry, r.index)
		copy(result, r.entries[:r.index])
		return result
	}

	result = make([]Entry, r.cap)
	copy(result, r.entries[r.index:])
	copy(result[r.cap-r.index:], r.entries[:r.index])
	return result
}

// Since returns the entries added after the first seen ones that the buffer
// still holds, oldest first, and how many have been added in all.
func (r *Recorder) Since(seen int) ([]Entry, int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	held := r.index
	if r.full {
		held = r.cap
	}
	n := max(min(r.total-seen, held), 0)
	result := make([]Entry, n)
	for i := range result {
		result[i] = r.entries[(r.index-n+i+r.cap)%r.cap]
	}
	return result, r.total
}

// Len returns how many entries the buffer currently holds (0..capacity),
// without copying them — cheap enough to call on every render.
func (r *Recorder) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.full {
		return r.cap
	}
	return r.index
}

// Clear empties the buffer.
func (r *Recorder) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.entries = make([]Entry, r.cap)
	r.index = 0
	r.full = false
	r.waiting, r.cleared = nil, r.ids
	r.version++
}

// SetNotify registers a callback fired after each Add (e.g. program.Send).
func (r *Recorder) SetNotify(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.notify = fn
}
