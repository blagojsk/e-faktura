package efaktura_test

import (
	"errors"
	"testing"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// The root package only re-exports the refusal package's sentinels, so a refusal raised anywhere in the library
// matches them with errors.Is.
func TestGo_theRootSentinelsAreTheRefusalPackagesOwn(t *testing.T) {
	if efaktura.ErrInvalidArgument != refusal.ErrInvalidArgument {
		t.Error("ErrInvalidArgument is not refusal.ErrInvalidArgument")
	}
	if efaktura.ErrIllegalState != refusal.ErrIllegalState {
		t.Error("ErrIllegalState is not refusal.ErrIllegalState")
	}
	if efaktura.ErrUnsupported != refusal.ErrUnsupported {
		t.Error("ErrUnsupported is not refusal.ErrUnsupported")
	}
	if !errors.Is(refusal.Argument("x"), efaktura.ErrInvalidArgument) ||
		!errors.Is(refusal.State("x"), efaktura.ErrIllegalState) ||
		!errors.Is(refusal.Unsupported("x"), efaktura.ErrUnsupported) {
		t.Error("a refusal does not match its root sentinel")
	}
}
