// Package refusal holds the three general refusals every package of the library raises, the counterparts of
// Java's IllegalArgumentException, IllegalStateException and UnsupportedOperationException, and the error that
// carries one with the Java library's own message. The root package re-exports the sentinels.
package refusal

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidArgument is an argument the call refuses: Java's IllegalArgumentException, and its
	// NullPointerException for an argument that must be given.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrIllegalState is a call the receiver is not in a state to make: Java's IllegalStateException.
	ErrIllegalState = errors.New("illegal state")
	// ErrUnsupported is an operation the receiver does not offer: Java's UnsupportedOperationException.
	ErrUnsupported = errors.New("unsupported operation")
)

// Error is a refusal of one of the three kinds, worded as the Java library words it.
type Error struct {
	kind    error
	message string
	cause   error
}

func (e *Error) Error() string { return e.message }

// Is matches the refusal's kind.
func (e *Error) Is(target error) bool { return target == e.kind }

// Unwrap returns the cause, when there is one.
func (e *Error) Unwrap() error { return e.cause }

// Argument is an ErrInvalidArgument with this message.
func Argument(format string, args ...any) error {
	return &Error{kind: ErrInvalidArgument, message: fmt.Sprintf(format, args...)}
}

// ArgumentCause is an ErrInvalidArgument with this message and cause.
func ArgumentCause(cause error, format string, args ...any) error {
	return &Error{kind: ErrInvalidArgument, message: fmt.Sprintf(format, args...), cause: cause}
}

// State is an ErrIllegalState with this message.
func State(format string, args ...any) error {
	return &Error{kind: ErrIllegalState, message: fmt.Sprintf(format, args...)}
}

// StateCause is an ErrIllegalState with this message and cause.
func StateCause(cause error, format string, args ...any) error {
	return &Error{kind: ErrIllegalState, message: fmt.Sprintf(format, args...), cause: cause}
}

// Unsupported is an ErrUnsupported with this message.
func Unsupported(format string, args ...any) error {
	return &Error{kind: ErrUnsupported, message: fmt.Sprintf(format, args...)}
}
