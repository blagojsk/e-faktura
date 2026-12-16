package transport

import (
	"regexp"
	"strings"
	"testing"
)

func rNamespaceOf(t *testing.T, name string) ErrorNamespace {
	t.Helper()
	switch name {
	case "JSON_RECEIVER":
		return JSONReceiver
	case "EINVOICE_API":
		return EinvoiceAPI
	case "WEB_APP":
		return WebApp
	}
	t.Fatalf("no namespace %s", name)
	return 0
}

func TestUjpErrorCodes_theCatalogueHoldsEveryEntryD5ListsPerNamespace(t *testing.T) {
	if got := len(ErrorCodes(EinvoiceAPI)); got != 55 {
		t.Errorf("eInvoiceApi lists %d", got)
	}
	if got := len(ErrorCodes(JSONReceiver)); got != 104 {
		t.Errorf("JSON Receiver lists %d", got)
	}
	if got := len(ErrorCodes(WebApp)); got != 32 {
		t.Errorf("Web App lists %d", got)
	}
}

func TestUjpErrorCodes_everyEntryBelongsToTheNamespaceItIsListedUnderAndNoCodeRepeatsWithinOne(t *testing.T) {
	codePattern := regexp.MustCompile(`^E\d+$`)
	for _, namespace := range ErrorNamespaces() {
		t.Run(namespace.String(), func(t *testing.T) {
			seen := map[string]bool{}
			for _, entry := range ErrorCodes(namespace) {
				if entry.Namespace != namespace {
					t.Errorf("%s is listed under %v but says %v", entry.Code, namespace, entry.Namespace)
				}
				if !codePattern.MatchString(entry.Code) {
					t.Errorf("code %q does not match E\\d+", entry.Code)
				}
				if strings.TrimSpace(entry.Meaning) == "" {
					t.Errorf("%s has no meaning", entry.Code)
				}
				if found, ok := LookupErrorCode(namespace, entry.Code); !ok || found != entry {
					t.Errorf("lookup of %s gave %+v (%v), want %+v", entry.Code, found, ok, entry)
				}
				if seen[entry.Code] {
					t.Errorf("%s repeats", entry.Code)
				}
				seen[entry.Code] = true
			}
		})
	}
}

// Java's list refuses add; Go returns a copy, so changing it changes nothing the catalogue keeps.
func TestUjpErrorCodes_theListedEntriesAreImmutable(t *testing.T) {
	entries := ErrorCodes(EinvoiceAPI)
	first := entries[0]

	entries[0] = UjpErrorCode{Namespace: WebApp, Code: "E0", Meaning: "changed"}
	_ = append(entries, first)

	if got := ErrorCodes(EinvoiceAPI)[0]; got != first {
		t.Errorf("the catalogue's first entry became %+v", got)
	}
	if got, ok := LookupErrorCode(EinvoiceAPI, first.Code); !ok || got != first {
		t.Errorf("lookup of %s became %+v (%v)", first.Code, got, ok)
	}
}

func TestUjpErrorCodes_specificCodesResolveWithTheMeaningD5States(t *testing.T) {
	for _, row := range []struct{ namespace, code, meaning string }{
		{"EINVOICE_API", "E1012", "Certificate not found"},
		{"JSON_RECEIVER", "E1012", "Certificate not found"},
		{"WEB_APP", "E5004", "Certificate validation failed"},
		{"JSON_RECEIVER", "E5004", "Certificate validation failed"},
		{"EINVOICE_API", "E5004", "Certificate validation failed"},
		{"JSON_RECEIVER", "E10001", "Missing TIN during company validation process"},
		{"JSON_RECEIVER", "E10002", "An incorrect company name was provided"},
		{"JSON_RECEIVER", "E10003", "An incorrect VAT number was provided for the company"},
		{"JSON_RECEIVER", "E1033", "Invalid DocIndicator"},
		{"JSON_RECEIVER", "E1034", "Invalid DocAlt"},
		{"JSON_RECEIVER", "E1035", "Invalid Attribute"},
		{"JSON_RECEIVER", "E500719", "docIndicator mismatch"},
		{"JSON_RECEIVER", "E500720", "docAlt mismatch"},
		{"EINVOICE_API", "E5014", "The allowed period for modifying Purchase VAT totals has expired"},
		{"EINVOICE_API", "E5018", "Attribute value validation failed."},
		{"EINVOICE_API", "E5019", "Attribute type is required."},
		{"JSON_RECEIVER", "E4007", "Rate limit exceeded"},
		{"JSON_RECEIVER", "E40122", "The requestTimestamp difference is greater than 5 minutes"},
		{"JSON_RECEIVER", "E1023", "Invoice already exists for that ID"},
		{"JSON_RECEIVER", "E1013", "User is not authorized to sign documents for this company"},
	} {
		t.Run(row.namespace+"/"+row.code, func(t *testing.T) {
			namespace := rNamespaceOf(t, row.namespace)

			got, ok := LookupErrorCode(namespace, row.code)

			want := UjpErrorCode{Namespace: namespace, Code: row.code, Meaning: row.meaning}
			if !ok || got != want {
				t.Errorf("got %+v (%v), want %+v", got, ok, want)
			}
		})
	}
}

func TestUjpErrorCodes_theSameCodeResolvesDifferentlyWhereD5SaysSo(t *testing.T) {
	meaning := func(namespace ErrorNamespace, code string) (string, bool) {
		entry, ok := LookupErrorCode(namespace, code)
		return entry.Meaning, ok
	}
	for _, row := range []struct {
		namespace ErrorNamespace
		code      string
		meaning   string
	}{
		{EinvoiceAPI, "E1020", "This certificate for this company already exists!"},
		{JSONReceiver, "E1020", "Invalid calculated totals"},
		{EinvoiceAPI, "E4023", "Notification with ID was not found"},
		{JSONReceiver, "E4023", "Invalid X-EDB"},
		{WebApp, "E1019", "Selected date range exceeds allowed maximum limit of days"},
		{EinvoiceAPI, "E1019", "Status History List not found."},
	} {
		if got, ok := meaning(row.namespace, row.code); !ok || got != row.meaning {
			t.Errorf("%v %s = %q (%v), want %q", row.namespace, row.code, got, ok, row.meaning)
		}
	}
	if _, ok := LookupErrorCode(WebApp, "E1020"); ok {
		t.Error("Web App lists E1020")
	}
}

func TestUjpErrorCodes_aCodeListedUnderOneNamespaceIsNotFoundUnderAnother(t *testing.T) {
	if _, ok := LookupErrorCode(JSONReceiver, "E10001"); !ok {
		t.Error("JSON Receiver does not list E10001")
	}
	if _, ok := LookupErrorCode(EinvoiceAPI, "E10001"); ok {
		t.Error("eInvoiceApi lists E10001")
	}
	if _, ok := LookupErrorCode(WebApp, "E10001"); ok {
		t.Error("Web App lists E10001")
	}
}

func TestUjpErrorCodes_theOpenApiOnlyCodesAreNotInventedForEinvoiceApi(t *testing.T) {
	for _, code := range []string{"E1003", "E1005", "E1007", "E1008", "E4006", "E4017", "E4018", "E4019", "E4020",
		"E4021", "E4022", "E4024", "E4027", "E5009", "E5010", "E5012", "E5013"} {
		if entry, ok := LookupErrorCode(EinvoiceAPI, code); ok {
			t.Errorf("%s resolves to %+v", code, entry)
		}
	}
}

// Java's last two cases pass null; Go's absent code is "" and its absent namespace the zero ErrorNamespace.
func TestUjpErrorCodes_lookupOfAnUnlistedOrAbsentCodeIsEmpty(t *testing.T) {
	if _, ok := LookupErrorCode(JSONReceiver, "E9999"); ok {
		t.Error("E9999 resolves")
	}
	if _, ok := LookupErrorCode(JSONReceiver, "e1012"); ok {
		t.Error("e1012 resolves")
	}
	if _, ok := LookupErrorCode(JSONReceiver, ""); ok {
		t.Error("the absent code resolves")
	}
	if _, ok := LookupErrorCode(0, "E1012"); ok {
		t.Error("the absent namespace resolves")
	}
}

func TestUjpErrorCodes_meaningsKeepThePagesOwnSpelling(t *testing.T) {
	if got, _ := LookupErrorCode(JSONReceiver, "E1024"); got.Meaning != "Voided document must refrence a document" {
		t.Errorf("E1024 = %q", got.Meaning)
	}
	if got, _ := LookupErrorCode(JSONReceiver, "E10005"); got.Meaning !=
		"An incorrect postal code was provided for the company" {
		t.Errorf("E10005 = %q", got.Meaning)
	}
}

func TestUjpErrorCodes_namespacesNameTheirD5Heading(t *testing.T) {
	var names []string
	for _, namespace := range ErrorNamespaces() {
		names = append(names, namespace.CatalogueName())
	}

	if strings.Join(names, ",") != "JSON Receiver,eInvoiceApi,Web App" {
		t.Errorf("names = %v", names)
	}
}

// Java's UjpErrorCode record refuses a null namespace, code or meaning. Go's UjpErrorCode is a plain struct of
// zero-valued absences with no constructor, so anErrorCodeEntryRequiresAllThreeParts is dropped.

// ---- Go-specific ----

func TestGo_errorNamespaceNamesTheJavaConstantAndTheUnknownOneNoHeading(t *testing.T) {
	for namespace, want := range map[ErrorNamespace]string{
		JSONReceiver: "JSON_RECEIVER", EinvoiceAPI: "EINVOICE_API", WebApp: "WEB_APP", 0: "null",
	} {
		if namespace.String() != want {
			t.Errorf("String() of %d = %s, want %s", int(namespace), namespace.String(), want)
		}
	}
	if ErrorNamespace(0).CatalogueName() != "" {
		t.Errorf("the unknown namespace is headed %q", ErrorNamespace(0).CatalogueName())
	}
	if codes := ErrorCodes(0); len(codes) != 0 {
		t.Errorf("the unknown namespace lists %d codes", len(codes))
	}
}
