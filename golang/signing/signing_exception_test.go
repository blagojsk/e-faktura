package signing

import (
	"errors"
	"testing"
)

func TestSigningException_carriesMessageAndCause(t *testing.T) {
	cause := errors.New("root cause")
	exception := &SigningError{Message: "could not sign", Cause: cause}

	if exception.Error() != "could not sign" {
		t.Fatalf("message %q", exception.Error())
	}
	if exception.Unwrap() != cause {
		t.Fatal("another cause")
	}
	if !errors.Is(exception, cause) {
		t.Fatal("errors.Is does not reach the cause")
	}
}

func TestGo_aSigningErrorWithoutACauseUnwrapsToNothing(t *testing.T) {
	if (&SigningError{Message: "m"}).Unwrap() != nil {
		t.Fatal("a cause from nowhere")
	}
}
