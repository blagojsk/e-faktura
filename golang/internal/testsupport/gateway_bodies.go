package testsupport

import "fmt"

// Response bodies the transport tests feed the client, synthetic, in the shapes D1 shows: the Go port of the
// Java suite's GatewayBodies. Invented identifiers throughout; the host in a link is the reserved .test domain,
// never a UJP host. The transport package's OpenAPI conformance test validates the einvoice_api ones against
// the synthetic test description.

// EUID is the identifier the status and history tests ask about.
const EUID = "01a00000-0000-7000-8000-000000000010"

// ServerTime is the answer of the server-time service for timestamp.
func ServerTime(timestamp string) string {
	return `{"timestamp":"` + timestamp + `"}`
}

// Submitted is the accepted response in the shape D1 „Праќање на документ" shows, on a .test host.
const Submitted = `{
  "euid": "01a00000-0000-7000-8000-000000000011",
  "message": "Фактура успешно зачувана",
  "qr_link": "https://gateway.test/euid/01a00000-0000-7000-8000-000000000011",
  "status": 200,
  "e_invoice_user": false,
  "timestamp": "2026-01-05T08:26:07.846Z"
}`

// CurrentStatus is the response in the shape D1 „Тековен статус на излезна фактура" shows, with every member of the
// description's InvoiceStatus.
const CurrentStatus = `{
  "success": true,
  "createdDate": "2025-10-21T07:00:00",
  "errorStatus": null,
  "docStatus": {
    "euid": "01a00000-0000-7000-8000-000000000010",
    "statusCode": "03",
    "statusName": "Прифатена",
    "docNumber": "100-1007/2026",
    "docDate": "2026-05-20",
    "docDeliveryDate": "2026-05-20",
    "docNetAmount": 1500.5,
    "docVatAmount": 270,
    "docGrossAmountR": 1771,
    "docAvansAmount": 100,
    "docFinalAmount": 1671,
    "sellerTin": "4030026123456",
    "buyerTin": "4030026123457",
    "senderTin": "",
    "receiverTin": "",
    "docType": "100",
    "docTypeName": "Фактура",
    "comment": "Пример коментар",
    "cancelComment": "Пример: погрешен износ",
    "voidComment": "Пример: погрешен износ",
    "voidReason": "Рекламација",
    "voidReasonCode": "S-1",
    "rejectReason": "Invalid date",
    "rejectReasonCode": "O-2",
    "correctionReasonComment": "Пример: погрешна цена",
    "correctionReason": "Грешка во цена",
    "correctionReasonCode": "C01"
  }
}`

// UnknownStatus is a status code the statuses page does not list.
const UnknownStatus = `{"success":true,"createdDate":"2026-10-20T07:00:00","errorStatus":null,
 "docStatus":{"euid":"01a00000-0000-7000-8000-000000000010","statusCode":"99","statusName":"Нов статус"}}`

// StatusHistory is the response in the shape D1 „Статус историја на документ" shows (the members the description does
// not declare left out).
const StatusHistory = `{
  "success": true,
  "createdDate": "2025-10-21T07:00:00",
  "errorStatus": null,
  "statusHistory": [
    {
      "euid": "01a00000-0000-7000-8000-000000000010",
      "oldStatus": {"code": "01", "name": "Испратена (Нова)"},
      "newStatus": {"code": "07", "name": "Сторнирана"},
      "timestamp": "2024-07-20T16:25:39",
      "comment": "коментар",
      "cancelComment": "Пример: погрешен износ",
      "voidComment": "Пример: погрешен износ",
      "voidReasonCode": "S-1",
      "voidReason": "Рекламација",
      "rejectReasonCode": "O-2",
      "rejectReason": "Invalid date"
    }
  ]
}`

// WrappedError is an einvoice_api failure as the description shows it: a GenericAPIResponse.
func WrappedError(code, message string) string {
	return fmt.Sprintf(`{"success":false,"createdDate":"2025-11-19T09:27:18",
 "errorStatus":{"errorCode":"%s","errorMessage":"%s","errorPropertyMap":null}}`, code, message)
}

// BareError is current-status's 400 and 500, declared as a bare ErrorStatusBean.
func BareError(code, message string) string {
	return fmt.Sprintf(`{"errorCode":"%s","errorMessage":"%s","errorPropertyMap":{"euid":["must not be blank"]}}`,
		code, message)
}
