// Package efaktura is the Go counterpart of the Java library net.simonovski:e-faktura, a client for the North
// Macedonian UJP e-Faktura e-invoicing gateway: UJP's sales document ([model]), its JSON ([serialization]), the
// RS256 compact JWS UJP's FAQ describes ([signing]) and the HTTP client ([transport]).
//
// This project is not affiliated with, endorsed by, or reviewed by УЈП. Do not use it to file: read
// docs/specification-status.md at the repository root first.
//
// # ProvisionalSpec
//
// Go has no annotations. What the Java library marks @ProvisionalSpec, a rule, wire name or code that no
// obtained UJP document settles, is marked here by a paragraph beginning "ProvisionalSpec:" in the doc comment
// of the element, stating what is open. Nothing so marked may be promoted to verified without citing the
// section of the official specification that confirms it (CLAUDE.md).
//
// # Refusals
//
// A refusal the Java library raises as one of the JDK's general exceptions is an error matching one of the
// three sentinels below with errors.Is, and carries the Java library's message. The domain refusals are typed:
// [model.DocumentValidationError], [signing.SigningError], [transport.UjpError],
// [transport.UjpTransportError] and [transport.PreparedRequestExpiredError].
//
// [model]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/model
// [serialization]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/serialization
// [signing]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/signing
// [transport]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/transport
// [model.DocumentValidationError]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/model#DocumentValidationError
// [signing.SigningError]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/signing#SigningError
// [transport.UjpError]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/transport#UjpError
// [transport.UjpTransportError]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/transport#UjpTransportError
// [transport.PreparedRequestExpiredError]: https://pkg.go.dev/github.com/blagojsk/e-faktura/golang/transport#PreparedRequestExpiredError
package efaktura

import "github.com/blagojsk/e-faktura/golang/internal/refusal"

var (
	// ErrInvalidArgument is an argument a call refuses: Java's IllegalArgumentException, and its
	// NullPointerException for an argument that must be given.
	ErrInvalidArgument = refusal.ErrInvalidArgument
	// ErrIllegalState is a call the receiver is not in a state to make: Java's IllegalStateException.
	ErrIllegalState = refusal.ErrIllegalState
	// ErrUnsupported is an operation the receiver does not offer: Java's UnsupportedOperationException.
	ErrUnsupported = refusal.ErrUnsupported
)
