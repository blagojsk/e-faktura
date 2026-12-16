package refusal_test

import (
	"errors"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

func TestGo_eachConstructorMatchesOnlyItsOwnKind(t *testing.T) {
	cause := errors.New("root cause")
	cases := []struct {
		name string
		err  error
		kind error
	}{
		{"Argument", refusal.Argument("bad %s: %d", "x", 3), refusal.ErrInvalidArgument},
		{"ArgumentCause", refusal.ArgumentCause(cause, "bad %s: %d", "x", 3), refusal.ErrInvalidArgument},
		{"State", refusal.State("bad %s: %d", "x", 3), refusal.ErrIllegalState},
		{"StateCause", refusal.StateCause(cause, "bad %s: %d", "x", 3), refusal.ErrIllegalState},
		{"Unsupported", refusal.Unsupported("bad %s: %d", "x", 3), refusal.ErrUnsupported},
	}
	kinds := []error{refusal.ErrInvalidArgument, refusal.ErrIllegalState, refusal.ErrUnsupported}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.err.Error(); got != "bad x: 3" {
				t.Errorf("message = %q, want %q", got, "bad x: 3")
			}
			for _, k := range kinds {
				if want := k == c.kind; errors.Is(c.err, k) != want {
					t.Errorf("errors.Is(%v) = %v, want %v", k, !want, want)
				}
			}
			var e *refusal.Error
			if !errors.As(c.err, &e) {
				t.Fatalf("%T is not a *refusal.Error", c.err)
			}
		})
	}
}

func TestGo_theCauseIsWrappedWhenThereIsOneAndAbsentOtherwise(t *testing.T) {
	cause := errors.New("root cause")
	with := refusal.ArgumentCause(cause, "wrapped")
	if !errors.Is(with, cause) {
		t.Error("ArgumentCause must wrap its cause")
	}
	if !errors.Is(refusal.StateCause(cause, "wrapped"), cause) {
		t.Error("StateCause must wrap its cause")
	}
	if errors.Unwrap(refusal.Argument("plain")) != nil {
		t.Error("Argument has no cause")
	}
	if errors.Is(refusal.State("plain"), cause) {
		t.Error("State must not match an unrelated cause")
	}
}

func TestGo_theSentinelsAreDistinctAndWorded(t *testing.T) {
	sentinels := map[error]string{
		refusal.ErrInvalidArgument: "invalid argument",
		refusal.ErrIllegalState:    "illegal state",
		refusal.ErrUnsupported:     "unsupported operation",
	}
	for err, text := range sentinels {
		if err.Error() != text {
			t.Errorf("sentinel text = %q, want %q", err.Error(), text)
		}
		for other := range sentinels {
			if (err == other) != errors.Is(err, other) {
				t.Errorf("sentinel %v and %v are not distinct", err, other)
			}
		}
	}
}
