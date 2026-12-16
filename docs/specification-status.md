# Specification status

This library is built from UJP's published e-Faktura documentation at
[efakturawiki.ujp.gov.mk](https://efakturawiki.ujp.gov.mk/), above all its „API Спецификација"
([`/тест_апи`](https://efakturawiki.ujp.gov.mk/тест_апи)), the per-document-type field tables, the worked JSON
examples, the code lists and the error catalogue. It is not affiliated with, endorsed by or reviewed by УЈП.

## Sources

Code comments cite these by label (D1, D5, ...). Each was retrieved with `curl` from `efakturawiki.ujp.gov.mk` on
2026-10-19 unless its row says otherwise (`updated-at` is the page's own stamp, `Last-Modified` the PDF's). The wiki
keeps no page history; its changelog (`/известувања`) is the only record of what changed.

| Source | State when retrieved | Role |
|---|---|---|
| D1 „API Спецификација", `/тест_апи` | `updated-at` 2026-10-16T14:36:59Z | Endpoints, headers, validations, formulas, response shapes; links D3' |
| D2 `downloads/api-documentation-public8.pdf` | 35 pp, `Last-Modified` 2026-08-20 | A subset of D1: lacks `/purchase-tax-indicators*`, calls `/reject-reasons` what D1 calls `/reject-reason` |
| **D3'' `downloads/primer_za_json_21.10.pdf`** | 87 pp, `Last-Modified` 2026-10-22, sha256 `60cdaa1a...`, fetched 2026-10-24 | **Replaces D3'.** The only set D1 links (D1 `updated-at` 2026-10-22T14:52:33Z). Every kind-100 example was rebuilt, six features have examples for the first time, and 110, 120, 130 and 310 are unchanged |
| D3' `downloads/primer_za_json_08.10.pdf` | 71 pp, `Last-Modified` 2026-10-08, sha256 `1011fc23...` | Superseded by D3'' (not re-fetched on 2026-10-24). It replaced D3, with one example changed: the exempt-from-tax one used `DDV-8-2` and carried members no table lists |
| D3 `primer_za_json_01.09.pdf` | 71 pp, `Last-Modified` 2026-09-07 | Superseded; still served |
| `primer_za_json_3.pdf`, `primer_za_json_2.pdf` | 23 pp (created 2026-07-29), 16 pp (created 2026-04-29) | Interim and older sets; superseded |
| D4 `sifrarnici_24042026.pdf` and `/шифрарници` | PDF 8 pp, created 2026-04-28; the page `updated-at` 2026-10-16T07:52Z | Code lists and markers, for code-list fields only |
| D5 `/error-codes` | `updated-at` 2026-10-05T21:17Z | The error catalogue (`UjpErrorCodes`) |
| D6 `/ДоделувањепристапвоеУЈП` | `updated-at` 2026-10-14; `pristap_eujp.pdf` 4 pp, 2026-06-13 | Privileges and certificate registration |
| The 23 per-type pages, `/100-faktura` to `/999-povrzani-dokumenti` | most `updated-at` 2026-10-14; `/100-faktura` 2026-10-16 | **A source of its own:** the field table of each kind (code `UJPnn-nn`, name, type, length, `З`/`О`), which the model and the serializer cite |
| `/json-struktura` | read 2026-10-19 | The legend, and the rounding rules (`ROUND_HALF_UP`, four decimals on a line, two on the totals) |
| `/status` | `updated-at` 2026-10-15 | The ten status codes (`SubmissionStatus` constants) |
| `/danocni-indikatori` | `updated-at` 2026-08-27 | The tax-indicator list, about 104 codes (`TaxIndicators`) |
| FAQ `/ЧПП` | `updated-at` 2026-06-09 | The JWS header `{"alg":"RS256","typ":"JWT"}` |
| Changelog `/известувања` | entries 02.01.2026 to 22.10.2026 (`updated-at` 2026-10-22T15:04:25Z, read 2026-10-24) | Dated changes; the only history the wiki exposes (next requirement). The entries since 16.10: the five Decimal 15.2 amounts (19.10), the new examples (21.10), the `ST` / `KR` split (22.10) |
| `einvoice_api` API description | fetched 2026-10-20 from the sandbox API host | The `einvoice_api` shapes; not the JSON Receiver |

None of these documents is copied into this repository. The fixtures under `testdata/` are synthetic: the worked
examples (`testdata/golden/`) are documents of an invented taxpayer whose amounts were computed independently under
the rounding rules of `/json-struktura`, and the API description in `testdata/ujp/` was written for the tests.

## The rule: nothing provisional is promoted without a citation

Every field, endpoint and code that no obtained document confirms carries `ProvisionalSpec`: a paragraph beginning
"ProvisionalSpec:" in its Go doc comment, and the `@ProvisionalSpec` annotation in Java. A marker is added, moved or
removed in both languages in the same commit, and this inventory changes with it.

A marker is removed only by citing the specific section of an official UJP document that confirms the behaviour. A
sandbox that behaves as expected is evidence, not confirmation: an integrator's own reconstruction can be
self-consistent and still wrong.

## Provisional inventory

The three groups, by what settles a row:

- **(a) The gateway's document schema, which UJP has not published.** The JSON Receiver, which takes the signed
  document, has no API description; the `einvoice_api` one does not describe the `document` (`InvoicePayload.payload`
  is an opaque string). Nine markers.
- **(b) The production URL.** No obtained document names a production host. One marker.
- **(c) Sandbox evidence or a UJP answer.** A rule, a default or a reading that no schema would state, or a catalogue
  the gateway serves and no obtained copy holds. Sandbox behaviour alone is evidence, not confirmation (above), so a
  row here closes on a UJP answer or on a served catalogue cited to its retrieval. Fourteen markers.

| Marker | What is provisional | Sources that conflict or are silent | What would settle it |
|---|---|---|---|
| **(a) The gateway's document schema** | | | |
| `UjpJsonSerializer` (class) | `null` for an absent scalar and `[]` for an empty list rather than omission; the envelope on 110, 120 and 130; one reason object where the 310 example writes both as null; no member written that no table documents (`source`, a trailing `requestTimestamp`, `sellerEinvoiceUser`, `buyerEinvoiceUser`, `sellerEntityType`, `buyerEntityType`, `docGlobalDiscountAmount`, `docItemUnitItemDiscountAmount`, `docItemHs`); which optional members are written when absent, among them a line's empty `attributes` | Every example writes explicit nulls; D1 states a rule for empty amounts alone ("празно или не се прати" is treated as 0). The 21.10 examples are bare on 110, 120, 130 and the ordinary 100s, a `document` with its reason and no timestamp on the 100 storno and correction, and enveloped on 310 alone; the members appear in some examples and in no table; a line's `attributes` is in the one example that has a line attribute and in no other | The JSON Receiver's JSON Schema |
| `UjpJsonSerializer.header()` | `docAlt`: written as a JSON boolean. `docIndicator` is written on every kind | `docAlt` is Boolean in the 14.09 changelog, Integer(4) in the 08.10 tables, `false` in every 21.10 example of 100 and absent from the others. Only the 100 table lists `docIndicator`; the 110, 120, 130 and 310 examples carry it | The schema's type for `docAlt` and its member list per kind |
| `UjpJsonSerializer.appendCurrencyRate` | `docCurrencyDate` and `docCurrencyExchRate` are the document date and 1 beside MKD, `null` for another currency | The 130 and 310 tables list them (UJP10-10 `О` on 310 and `ОП` on 130, UJP10-11 `О` on both) and say nothing of how they are filled; the 15.10 changelog removed them from 100, the 21.10 examples of 100 no longer print them, and the 130 and 310 examples still do | The schema, with the per-kind member list |
| `UjpJsonSerializer.item` | `docItemTotalOriginalPriceWoVat` is written on every kind | In every example and the 310 table (UJP07-15), not in the 100, 110, 120 or 130 tables; the 24.06 changelog made it no longer mandatory | The schema's member list per kind |
| `UjpJsonSerializer.totals` | The advance block and the increase and decrease are written on every kind | In every 100 example; the 110, 120, 130 and 310 examples print no increase or decrease, and the tables list UJP08-06 to UJP08-09 on the 100 and 170 tables alone | The schema's member list per kind |
| `UjpJsonSerializer.naturalPersonBuyer` | A 170's buyer is written as `buyerName`, `buyerAddress` and `buyerEmail` and nothing else | The 170 table lists those three (UJP05-06, UJP05-07, UJP05-12) and no other buyer member; no 170 example exists to show whether the business-buyer members are left out or written as `null` | The schema's member list for 170, or a 170 example |
| `UjpJsonSerializer.vatTotal` | An absent `vatTaxIndicatorNote` is `null` | Every 21.10 example writes `null` (the 08.10 examples of 100 wrote `""`, so that conflict is gone); nullability itself is unstated | The schema (nullability) |
| `UjpClient.JSON` | The send request's `Content-Type` is `application/json` | No obtained document states it for the JSON Receiver; the `einvoice_api` operations declare `application/json` | The JSON Receiver's API description |
| `UjpClient.refusal` | The JSON Receiver's error body is parsed as either `einvoice_api` shape (`GenericAPIResponse` or a bare `ErrorStatusBean`) and otherwise kept raw | D1, D2 and the flow chart show only "Враќање на грешка"; every example writes `"errorStatus": null` | The JSON Receiver's API description |
| `UjpClient.instant` | A receipt `timestamp` without an offset is read as Skopje time | D1's example is an instant (`2026-01-05T08:26:07.846Z`); the sandbox answered `2026-10-27T23:49:39` on 2026-10-27; no document states the zone | The JSON Receiver's schema, or a UJP answer |
| **(b) The production URL** | | | |
| `UjpEndpoints.PRODUCTION_BASE_URL` | The host, inferred from the sandbox name by removing "test"; used by nothing | Every URL in every obtained document names `efakturatest` or `eujptest`; no document uses the word production; the programme is described as test phases | A host UJP publishes or confirms, or the production portal |
| **(c) Sandbox evidence or a UJP answer** | | | |
| `DocumentKind.NATURAL_PERSON_INVOICE` | The code 170 | The 170 page prints the code as "????" (retrieved 2026-10-14 and again 2026-10-25); `/json-struktura`'s list of document types gives 170 | The 170 page corrected, a 170 example, or the served document-types catalogue read and cited |
| `DocumentKind.allowsPayment`, `DocumentKind.listsVatTotals` | No payment group and no VAT totals group on 170 | The 170 table lists neither UJP10 nor UJP09; every other table lists UJP09, and no 170 example exists. Without UJP09 a 170 has no place for `vatTaxIndicatorNote` (UJP09-01-02), so a line under a non-standard indicator (`NULA`, `OSLOBODEN`, ...) carries its code (UJP07-19) and its note is not written at all | A 170 example, or the schema's member list for 170 |
| `DocumentKind.requiresReferences` | Reported, not enforced: UJP02-01 is `З` on 110 and 120 | The 110 and 120 pages mark it `З (1..n)`; their examples send `[]` (unchanged from 08.10 to 21.10); the page's own note makes the four sub-fields conditional on a reference being used | A UJP answer, or the served document-types catalogue (`isReferenceMandatory`, `hasReference`) read and cited |
| `Mode` | A storno or correction is not refused on 110, 120 and 130 | `docStorno` has no row on those three pages and their examples send 0 | A UJP answer |
| `VoidReason.needsComment` | The free-text comment of "Друго" is mandatory | The code list says "Друго (внес на слободен текст)"; `VoidReasonDto` in the API description has no comment flag | A UJP answer |
| `CorrectionReason.needsComment` | The same, for the correction reasons | The same; `CorrectionReasonDto` has no comment flag | A UJP answer |
| `Payment` | An absent currency reads as MKD | Every example carries MKD; the tables mark the currency optional (`ОШ`) and say nothing of a default; the 28.07 changelog says it will be dropped | A UJP answer |
| `VatTotal.of` | The VAT shown under a `PRENESEN` indicator is the base times the group's rate | The API description says the indicator shows its VAT with a note; the one art. 32 example that shows an amount is not internally consistent | A UJP answer, or a worked example that reconciles |
| `TaxIndicators` | `vatImpact` of every entry except `DDV-A`, `DDV-V`, `DDV-B` and `DDV-G` is the library's reading of the name | `/danocni-indikatori` has no `vatImpact` column; the API description's `TaxIndicatorDto` serves it per indicator but no obtained copy holds the values | The served tax-indicators catalogue read and cited to its retrieval, or a UJP answer |
| `Money.whole` | `docGrossAmountR` rounds half-up (in MKD, where it stays a whole number) | The 28.04 changelog calls it banking rounding; `/json-struktura` says `ROUND_HALF_UP`; no example value is a tie (the 21.10 multi-item prints a gross of 667.5, from an unrounded 667.5032, and 668 is the answer under either mode) | A UJP answer, or a tie value in a worked example |
| `Money.grossRounded` | In a foreign currency `docGrossAmountR` is the gross at two decimals, not a whole number | The 19.10 changelog makes the field Decimal 15.2 and reserves decimals for foreign currencies, with no rounding rule; the two 21.10 EUR examples (kind 510, page 63; kind 630, page 76) have a whole gross (300, 295), which both readings print alike | A UJP answer, or a foreign-currency example whose gross has a fraction |
| `JwsRs256Signer.x5c` | The claim is written only when a chain is supplied | No obtained document mentions it; the certificate is identified by the registered certificate and `X-SERIAL-NUMBER` (`E5012`); the FAQ's header has two members; the API description's example header is a truncated `{"alg":"RS256"}` | A UJP answer |
| `UjpClient.prepareStatusHistory` (and so `statusHistory`) | `dateFrom` is written as a date and omitted when `null` | A date-time in D1 (`2025-12-25T13:07:30`); a date in the API description's example (`2026-01-01`, "on or after this date"); no document says it may be omitted | A UJP answer |

The synthetic multi-item example has a gross of exactly 636.5, so the golden pins the half-up reading of `Money.whole`
(637); it settles nothing about what the gateway does.
