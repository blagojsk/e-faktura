package model_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/model"
)

// dec parses a decimal literal, keeping its scale.
func dec(text string) decimal.Decimal {
	return decimal.MustParse(text)
}

// validationMessage is the message of a *model.DocumentValidationError, failing the test when err is nil or of
// another kind: Java's isInstanceOf(DocumentValidationException).
func validationMessage(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("want a DocumentValidationError, got no error")
	}
	var validation *model.DocumentValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("want a DocumentValidationError, got %T: %v", err, err)
	}
	return validation.Message
}

// wantMessage is hasMessage on a DocumentValidationException.
func wantMessage(t *testing.T, err error, message string) {
	t.Helper()
	if got := validationMessage(t, err); got != message {
		t.Errorf("message:\n got %q\nwant %q", got, message)
	}
}

// wantPrefix is hasMessageStartingWith on a DocumentValidationException.
func wantPrefix(t *testing.T, err error, prefix string) {
	t.Helper()
	if got := validationMessage(t, err); !strings.HasPrefix(got, prefix) {
		t.Errorf("message %q does not start with %q", got, prefix)
	}
}

// wantContaining is hasMessageContaining on a DocumentValidationException.
func wantContaining(t *testing.T, err error, fragment string) {
	t.Helper()
	if got := validationMessage(t, err); !strings.Contains(got, fragment) {
		t.Errorf("message %q does not contain %q", got, fragment)
	}
}

// wantCmp is isEqualByComparingTo.
func wantCmp(t *testing.T, got decimal.Decimal, want string) {
	t.Helper()
	if !got.Defined() || got.Cmp(dec(want)) != 0 {
		t.Errorf("got %s, want %s", got, want)
	}
}

// wantScale is the scale of a BigDecimal.
func wantScale(t *testing.T, got decimal.Decimal, want int32) {
	t.Helper()
	if got.Scale() != want {
		t.Errorf("%s has scale %d, want %d", got, got.Scale(), want)
	}
}

// must returns v, or panics with err: a fixture that does not build is a broken test, not a case under test. Go
// cannot pass a multi-value call after a leading argument, so it takes no *testing.T.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
