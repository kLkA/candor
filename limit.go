package candor

import (
	"context"
	"sync"
	"time"
)

// WithLimit returns a context that ends after d, as [context.WithTimeout] does, but the time in which
// [Apply] waits for the answer of a [Confirmer] does not count. So a short limit for the calls to a
// service gives a person as long as the plan lives.
func WithLimit(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	l := &limit{Context: parent, done: make(chan struct{}), left: d, since: time.Now()}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.timer = time.AfterFunc(d, func() { l.end(context.DeadlineExceeded) })
	stop := context.AfterFunc(parent, func() { l.end(parent.Err()) })
	return l, func() { stop(); l.end(context.Canceled) }
}

// limit is a context with a timer that can stand still.
type limit struct {
	context.Context // the parent
	done            chan struct{}

	mu    sync.Mutex
	err   error
	timer *time.Timer
	left  time.Duration // what was left at the time since
	since time.Time
	waits int // the questions that are open now
}

type limitKey struct{}

func (l *limit) Done() <-chan struct{} { return l.done }

func (l *limit) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

func (l *limit) Value(key any) any {
	if key == (limitKey{}) {
		return l
	}
	return l.Context.Value(key)
}

func (l *limit) end(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err == nil {
		l.err = err
		l.timer.Stop()
		close(l.done)
	}
}

// pauseLimit stops the time of every limit around ctx until the returned function is called.
func pauseLimit(ctx context.Context) (resume func()) {
	l, ok := ctx.Value(limitKey{}).(*limit)
	if !ok {
		return func() {}
	}
	outer := pauseLimit(l.Context)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.waits++; l.waits == 1 {
		l.timer.Stop()
		l.left -= time.Since(l.since)
	}
	return func() {
		outer()
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.waits--; l.waits == 0 && l.err == nil {
			l.since = time.Now()
			l.timer.Reset(l.left)
		}
	}
}
