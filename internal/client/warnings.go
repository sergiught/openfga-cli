package client

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
)

// A full-screen program owns the terminal: a line written to stderr lands
// across what it drew, or is lost under it. While one holds the warnings they
// wait for it, and it draws them itself.
var held struct {
	sync.Mutex
	on    int
	queue []string
}

// warnOut is where a warning goes when no program holds them.
var warnOut io.Writer = os.Stderr

// HoldWarnings keeps warnings for TakeWarnings until release is called. release
// prints the ones nobody took, such as when the program never started.
func HoldWarnings() (release func()) {
	held.Lock()
	defer held.Unlock()
	held.on++
	return sync.OnceFunc(func() {
		held.Lock()
		defer held.Unlock()
		if held.on--; held.on > 0 {
			return
		}
		for _, w := range held.queue {
			_, _ = fmt.Fprintln(warnOut, "warning: "+w)
		}
		held.queue = nil
	})
}

// TakeWarnings returns the warnings held since the last call, without their
// "warning:" prefix.
func TakeWarnings() []string {
	held.Lock()
	defer held.Unlock()
	q := held.queue
	held.queue = nil
	return q
}

// hold keeps msg if a program holds the warnings, and reports whether it did.
func hold(msg string) bool {
	held.Lock()
	defer held.Unlock()
	if held.on == 0 {
		return false
	}
	msg = strings.TrimPrefix(msg, "warning: ")
	if !slices.Contains(held.queue, msg) {
		held.queue = append(held.queue, msg)
	}
	return true
}

// Warn prints msg, which starts with "warning: ", to stderr, or keeps it for
// the program that holds the warnings.
func Warn(msg string) {
	if !hold(msg) {
		_, _ = fmt.Fprintln(warnOut, msg)
	}
}
