package net.simonovski.efaktura.testsupport;

/**
 * Response bodies the transport tests feed the client: synthetic, in the shapes D1 shows. Invented
 * identifiers throughout; the host in a link is the reserved {@code .test} domain, never a UJP
 * host. {@code OpenApiConformanceTest} validates the {@code einvoice_api} ones against the
 * synthetic test description.
 */
public final class GatewayBodies {

  public static final String EUID = "01a00000-0000-7000-8000-000000000010";

  private GatewayBodies() {}

  public static String serverTime(String timestamp) {
    return "{\"timestamp\":\"" + timestamp + "\"}";
  }

  /** The accepted response, in the shape D1 „Праќање на документ" shows, on a .test host. */
  public static final String SUBMITTED =
      """
            {
              "euid": "01a00000-0000-7000-8000-000000000011",
              "message": "Фактура успешно зачувана",
              "qr_link": "https://gateway.test/euid/01a00000-0000-7000-8000-000000000011",
              "status": 200,
              "e_invoice_user": false,
              "timestamp": "2026-01-05T08:26:07.846Z"
            }""";

  /**
   * The response in the shape D1 „Тековен статус на излезна фактура" shows, with every member of
   * the description's InvoiceStatus.
   */
  public static final String CURRENT_STATUS =
      """
            {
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
            }""";

  /** A status code the statuses page does not list. */
  public static final String UNKNOWN_STATUS =
      """
            {"success":true,"createdDate":"2026-10-20T07:00:00","errorStatus":null,
             "docStatus":{"euid":"01a00000-0000-7000-8000-000000000010","statusCode":"99","statusName":"Нов статус"}}""";

  /**
   * The response in the shape D1 „Статус историја на документ" shows (the members the description
   * does not declare dropped).
   */
  public static final String STATUS_HISTORY =
      """
            {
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
            }""";

  /** An {@code einvoice_api} failure as the description shows it: a GenericAPIResponse. */
  public static String wrappedError(String code, String message) {
    return """
                {"success":false,"createdDate":"2025-11-19T09:27:18",
                 "errorStatus":{"errorCode":"%s","errorMessage":"%s","errorPropertyMap":null}}"""
        .formatted(code, message);
  }

  /** {@code current-status} declares its 400 and 500 as a bare ErrorStatusBean. */
  public static String bareError(String code, String message) {
    return """
                {"errorCode":"%s","errorMessage":"%s","errorPropertyMap":{"euid":["must not be blank"]}}"""
        .formatted(code, message);
  }
}
