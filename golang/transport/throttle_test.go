package transport

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

// rFakeThrottle is a throttle on a fake clock whose sleeps are recorded and move the clock, so nothing sleeps.
type rFakeThrottle struct {
	elapsed  time.Duration
	sleeps   []time.Duration
	throttle *throttle
}

func newRFakeThrottle() *rFakeThrottle {
	f := &rFakeThrottle{}
	f.throttle = newThrottle(time.Second, func() time.Duration { return f.elapsed },
		func(_ context.Context, wait time.Duration) error {
			f.sleeps = append(f.sleeps, wait)
			f.elapsed += wait
			return nil
		})
	return f
}

func (f *rFakeThrottle) acquire(t *testing.T) {
	t.Helper()
	if err := f.throttle.acquire(rCtx); err != nil {
		t.Fatal(err)
	}
}

func TestThrottle_theFirstRequestIsNeverDelayed(t *testing.T) {
	f := newRFakeThrottle()

	f.acquire(t)

	if len(f.sleeps) != 0 {
		t.Errorf("sleeps = %v", f.sleeps)
	}
}

func TestThrottle_aRequestRightAfterAnotherWaitsTheWholeInterval(t *testing.T) {
	f := newRFakeThrottle()

	f.acquire(t)
	f.acquire(t)

	if !reflect.DeepEqual(f.sleeps, []time.Duration{time.Second}) {
		t.Errorf("sleeps = %v", f.sleeps)
	}
}

func TestThrottle_aRequestWaitsOnlyTheRemainderOfTheInterval(t *testing.T) {
	f := newRFakeThrottle()

	f.acquire(t)
	f.elapsed += 300 * time.Millisecond
	f.acquire(t)

	if !reflect.DeepEqual(f.sleeps, []time.Duration{700 * time.Millisecond}) {
		t.Errorf("sleeps = %v", f.sleeps)
	}
}

func TestThrottle_aRequestAfterTheIntervalIsNotDelayedAndRestartsIt(t *testing.T) {
	f := newRFakeThrottle()

	f.acquire(t)
	f.elapsed += 2 * time.Second
	f.acquire(t)
	f.acquire(t)

	if !reflect.DeepEqual(f.sleeps, []time.Duration{time.Second}) {
		t.Errorf("sleeps = %v", f.sleeps)
	}
}

func TestThrottle_theShippedThrottleDelaysNothingBeforeItsFirstRequest(t *testing.T) {
	before := time.Now()

	if err := oncePerSecond().acquire(rCtx); err != nil {
		t.Fatal(err)
	}

	if elapsed := time.Since(before); elapsed >= 500*time.Millisecond {
		t.Errorf("the first request waited %v", elapsed)
	}
}

// ---- Go-specific ----

// Java's sleeper throws InterruptedException; the Go sleeper's equivalent is a cancelled context.
func TestGo_throttleReturnsTheContextsErrorWhenTheWaitIsCancelled(t *testing.T) {
	throttle := oncePerSecond()
	if err := throttle.acquire(rCtx); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(rCtx)
	cancel()

	err := throttle.acquire(cancelled)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestGo_throttleDoesNotRecordARequestWhoseWaitWasCancelled(t *testing.T) {
	var elapsed time.Duration
	fail := true
	var sleeps []time.Duration
	throttle := newThrottle(time.Second, func() time.Duration { return elapsed },
		func(_ context.Context, wait time.Duration) error {
			sleeps = append(sleeps, wait)
			if fail {
				return context.Canceled
			}
			elapsed += wait
			return nil
		})
	if err := throttle.acquire(rCtx); err != nil {
		t.Fatal(err)
	}
	if err := throttle.acquire(rCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}

	fail = false
	if err := throttle.acquire(rCtx); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(sleeps, []time.Duration{time.Second, time.Second}) {
		t.Errorf("sleeps = %v: a cancelled wait must not move the last request", sleeps)
	}
}

func TestGo_sleepContextWaitsOrReturnsWhenCancelled(t *testing.T) {
	if err := sleepContext(rCtx, time.Millisecond); err != nil {
		t.Errorf("a short sleep failed: %v", err)
	}
	cancelled, cancel := context.WithCancel(rCtx)
	cancel()
	if err := sleepContext(cancelled, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled sleep gave %v", err)
	}
}

func TestGo_throttleSpacesConcurrentCallersApart(t *testing.T) {
	var mu sync.Mutex
	var elapsed time.Duration
	var sleeps []time.Duration
	throttle := newThrottle(time.Second, func() time.Duration { return elapsed },
		func(_ context.Context, wait time.Duration) error {
			mu.Lock()
			defer mu.Unlock()
			sleeps = append(sleeps, wait)
			elapsed += wait
			return nil
		})

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := throttle.acquire(rCtx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	if len(sleeps) != 4 {
		t.Fatalf("sleeps = %v, want four waits for five callers", sleeps)
	}
	for _, wait := range sleeps {
		if wait != time.Second {
			t.Errorf("sleeps = %v, want each one the whole interval", sleeps)
		}
	}
}
