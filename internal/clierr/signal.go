package clierr

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// SignalCause is the context cause NotifyContext records when a signal
// cancels the context, so the exit code can name the signal.
type SignalCause struct{ Sig os.Signal }

func (c SignalCause) Error() string { return "canceled" }

// Is makes a signal cancellation match context.Canceled, as the plain
// signal.NotifyContext cause does.
func (SignalCause) Is(target error) bool { return target == context.Canceled }

// NotifyContext is signal.NotifyContext whose cancellation cause is a
// SignalCause carrying the signal that arrived.
func NotifyContext(parent context.Context, sigs ...os.Signal) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sigs...)
	done := make(chan struct{})
	go func() {
		select {
		case s := <-ch:
			cancel(SignalCause{Sig: s})
		case <-ctx.Done():
		case <-done:
		}
	}()
	return ctx, func() {
		signal.Stop(ch)
		close(done)
		cancel(context.Canceled)
	}
}

// CancelCode is the exit code for a cancelled ctx: 128 plus the signal
// number when a signal caused it (SIGINT 130, SIGHUP 129, SIGTERM 143),
// otherwise CodeCanceled.
func CancelCode(ctx context.Context) int {
	if c, ok := context.Cause(ctx).(SignalCause); ok {
		if s, ok := c.Sig.(syscall.Signal); ok {
			return 128 + int(s)
		}
	}
	return CodeCanceled
}
