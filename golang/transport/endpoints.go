package transport

// Every UJP e-Faktura HTTP endpoint this library calls, gathered in one place so a corrected value only ever
// needs to change here.
//
// One host serves two path roots: /einvoice_api (the services: server time, status, code lists) and
// /JSONReceiver (the intake of a signed document). The paths below carry their root in full, so a client needs
// only the host as its base URL.
//
// Sources, as of the pages retrieved 2026-10-19 and the API description fetched 2026-10-20: D1, „API
// Спецификација" (https://efakturawiki.ujp.gov.mk/тест_апи), sections „API Documentation", „Време на сервер",
// „Праќање на документ", „Статус историја на документ" and „Тековен статус на излезна фактура"; and the API
// description UJP publishes for einvoice_api (its Swagger UI on the sandbox host; see docs/specification-status.md),
// which covers the /einvoice_api paths only. The JSON
// Receiver has no published description. The one constant that no obtained document states is
// ProductionBaseURL; it keeps its marker and is used by nothing.
const (
	// TestBaseURL is the sandbox host. D1 „API Documentation": https://efakturatest.ujp.gov.mk/einvoice_api/ for
	// the services and https://efakturatest.ujp.gov.mk/JSONReceiver/api/v1/sales-invoices/send for the intake.
	// The client never defaults to it: pass it to the client deliberately.
	TestBaseURL = "https://efakturatest.ujp.gov.mk"

	// ProductionBaseURL is the production environment base URL. No obtained document names a production host:
	// every URL in D1 and in the API description is the sandbox. This is the sandbox name with "test" removed,
	// never observed. The client does not use it as a default, and it must be confirmed with УЈП before any use.
	//
	// ProvisionalSpec: inferred from the sandbox hostname by pattern; no obtained document names a production
	// host.
	ProductionBaseURL = "https://efaktura.ujp.gov.mk"

	// ServerTime is GET: the gateway's clock, in the format requestTimestamp takes. D1 „Време на сервер": GET -
	// /api/v1/server-time, answering {"timestamp": "2025-11-19T10:45:51"}; the API description's operation
	// getServerTime places it under the /einvoice_api server.
	ServerTime = "/einvoice_api/api/v1/server-time"

	// SalesInvoiceSend is POST: submit a signed sales invoice. D1 „Праќање на документ":
	// https://efakturatest.ujp.gov.mk/JSONReceiver/api/v1/sales-invoices/send, body {requestTimestamp, jws}.
	// The only endpoint under /JSONReceiver.
	SalesInvoiceSend = "/JSONReceiver/api/v1/sales-invoices/send"

	// SalesInvoiceCurrentStatus is POST: a sales invoice's current status. D1 „Тековен статус на излезна
	// фактура": POST /api/v1/documents/sales-invoice/current-status; the API description's operation
	// getSalesInvoicesCurrentStatus, body {jws}, answering a DocumentCurrentStatusResponse.
	SalesInvoiceCurrentStatus = "/einvoice_api/api/v1/documents/sales-invoice/current-status"

	// SalesInvoiceStatusHistory is POST: a sales invoice's status history. D1 „Статус историја на документ":
	// POST /api/v1/documents/sales-invoice/status; the API description's operation getStatusSalesInvoice, body
	// {jws}, answering a DocumentStatusChangesResponse.
	SalesInvoiceStatusHistory = "/einvoice_api/api/v1/documents/sales-invoice/status"
)
