package transport

import (
	"context"
	"sync"
	"time"
)

// throttle spaces requests at least interval apart. D1 „API Documentation": „На ниво на корисник има поставено
// ограничување од 1 request во секунда" (one request per second per user); E4007 is the refusal. Every request
// counts, including the server-time read that precedes a send or a status poll.
//
// The clock and the sleeper are injected so a test can run on a fake clock and never sleep for real. It is safe
// for concurrent use: concurrent callers are serialized and each is spaced from the one before.
type throttle struct {
	interval time.Duration
	clock    func() time.Duration
	sleep    func(ctx context.Context, d time.Duration) error

	mu      sync.Mutex
	last    time.Duration
	started bool
}

func newThrottle(interval time.Duration, clock func() time.Duration,
	sleep func(context.Context, time.Duration) error) *throttle {
	return &throttle{interval: interval, clock: clock, sleep: sleep}
}

func oncePerSecond() *throttle {
	origin := time.Now()
	return newThrottle(time.Second, func() time.Duration { return time.Since(origin) }, sleepContext)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// acquire waits until the next request may leave; it returns the context's error when the wait is cancelled.
func (t *throttle) acquire(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.clock()
	if t.started {
		if wait := t.last + t.interval - now; wait > 0 {
			if err := t.sleep(ctx, wait); err != nil {
				return err
			}
			now = t.clock()
		}
	}
	t.last = now
	t.started = true
	return nil
}
