# The `einvoice_api` test description

`einvoice-api-test-description.json` is an OpenAPI 3.1 description written for this library's tests. It is **not**
UJP's published document: it describes only the three `/einvoice_api` operations the client calls (the server time,
a sales invoice's current status and its status history) and the nine schemas they use, as this library reads the
gateway's interface (`docs/specification-status.md`). Its error-code enum is the library's own eInvoiceApi catalogue.

- **sha256** is pinned in both conformance tests (`OpenApiConformanceTest`), so an edit is deliberate.
- **Scope.** The JSON Receiver, which takes the signed document, has no description here, so nothing in this folder
  can validate a `document` or the receiver's error body.

## What the conformance test can and cannot prove

The tests validate with a small helper in the test sources (`OpenApiSchema`), which reads `$ref`, `type`,
`properties`, `required`, `items`, `additionalProperties`, `enum` and the `date` and `date-time` formats. Before
trusting a green run:

- **It is a self-consistency check.** The description and the client are both this library's reading of the
  interface, so a green run proves they agree with each other, not that the gateway accepts them.
- **It checks shape, not optionality.** Few members are `required`, so "valid" mostly means every member that is
  present has the declared type. A JSON `null` is accepted for any member that is not `required`, because the
  gateway serves `"errorStatus": null` on every success.

What it does prove: the operations and methods the client calls exist in the description, every header it declares
required is sent, the request body is the declared `InvoiceSignedRequest`, each response body the transport tests feed
the client (`GatewayBodies`) validates against the schema declared for its HTTP status, every member of
`InvoiceStatus` and `DocumentStatusChange` is read by the client, and every eInvoiceApi code the library lists is in
the enum.
