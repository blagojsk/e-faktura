package model_test

import (
	"testing"

	"github.com/blagojsk/e-faktura/golang/model"
)

func widget() *model.LineBuilder {
	return model.NewLineBuilder().Description("Widget").Quantity("2").UnitPrice("100").StandardRate(model.DdvA)
}

func TestLine_aLineDerivesEveryFigureFromQuantityPriceDiscountAndTax(t *testing.T) {
	line := must(widget().Quantity("3").UnitPrice("1694.9153").UnitDiscount("169.4915").Build())

	wantCmp(t, line.UnitPriceAfterDiscount(), "1525.4238")
	wantCmp(t, line.UnitVat(), "274.5763")
	wantCmp(t, line.TotalBeforeDiscount(), "5084.7459")
	wantCmp(t, line.TotalDiscount(), "508.4745")
	wantCmp(t, line.Total(), "4576.2714")
	wantCmp(t, line.TotalVat(), "823.7289")
	wantCmp(t, line.TotalWithVat(), "5400.0003")
}

func TestLine_derivedValuesAreCarriedToFourDecimalsAndNotRoundedFurther(t *testing.T) {
	line := must(widget().Quantity("1").UnitPrice("95.2381").StandardRate(model.DdvB).Build())

	wantScale(t, line.UnitVat(), 4)
	wantCmp(t, line.UnitVat(), "4.7619")
}

func TestLine_aNonStandardIndicatorCarriesNoVatOnTheLine(t *testing.T) {
	exempt := snapshotGet(t, "DDV-9-1")
	line := must(widget().Tax(model.DdvG, exempt).Build())

	wantCmp(t, line.UnitVat(), "0")
	wantCmp(t, line.TotalVat(), "0")
	wantCmp(t, line.TotalWithVat(), "200")
}

func TestLine_aQuantityAndAPriceBeyondFourDecimalsAreRefusedNotRounded(t *testing.T) {
	_, err := widget().Quantity("1.00001").Build()
	wantPrefix(t, err, "UJP07-08 quantity")
	_, err = widget().UnitPrice("0.00001").Build()
	wantPrefix(t, err, "UJP07-09 unitPrice")
	_, err = widget().UnitDiscount("0.00001").Build()
	wantPrefix(t, err, "UJP07-10 unitDiscount")
}

func TestLine_trailingZerosBeyondFourDecimalsAreNotDecimals(t *testing.T) {
	line := must(widget().UnitPrice("100.000000").Build())
	wantCmp(t, line.UnitPrice(), "100")
}

func TestLine_aZeroQuantityIsRefused(t *testing.T) {
	_, err := widget().Quantity("0").Build()
	wantMessage(t, err, "UJP07-08 quantity must not be zero")
}

func TestLine_aNegativePriceOrDiscountIsRefusedAndAStornoNegatesTheQuantityInstead(t *testing.T) {
	_, err := widget().UnitPrice("-1").Build()
	wantPrefix(t, err, "UJP07-09 unitPrice must not be negative")
	_, err = widget().UnitDiscount("-1").Build()
	wantMessage(t, err, "UJP07-10 unitDiscount must not be negative")
}

func TestLine_aDiscountLargerThanThePriceIsRefused(t *testing.T) {
	_, err := widget().UnitDiscount("100.01").Build()
	wantMessage(t, err, "UJP07-10 unitDiscount must not exceed the unit price")
}

func TestLine_aZeroPriceIsAccepted(t *testing.T) {
	line := must(widget().UnitPrice("0").Build())
	wantCmp(t, line.Total(), "0")
}

func TestLine_aBlankDescriptionIsRefused(t *testing.T) {
	_, err := widget().Description(" ").Build()
	wantMessage(t, err, "UJP07-06 description is required")
}

func TestLine_theGroupAndTheIndicatorMustAgree(t *testing.T) {
	_, err := widget().Tax(model.DdvB, model.StandardIndicator(model.DdvA)).Build()
	wantMessage(t, err, "UJP07-14 vatGroup is DDV-B but the tax indicator DDV-A belongs to DDV-A")
}

func TestLine_anIndicatorOfSeveralGroupsFollowsTheLinesGroup(t *testing.T) {
	several := snapshotGet(t, "DDV-14-4")

	if several.Group() != 0 {
		t.Errorf("DDV-14-4 group = %v, want none", several.Group())
	}
	if got := must(widget().Tax(model.DdvV, several).Build()).VatGroup(); got != model.DdvV {
		t.Errorf("VatGroup = %v, want DDV-V", got)
	}
	if got := must(widget().Tax(model.DdvB, several).Build()).VatGroup(); got != model.DdvB {
		t.Errorf("VatGroup = %v, want DDV-B", got)
	}
}

func TestLine_aMarginSchemeIndicatorIsRefusedBecauseNoDocumentSaysHowItIsComputed(t *testing.T) {
	margin := snapshotGet(t, "DDV-M-18")

	_, err := widget().Tax(model.DdvA, margin).Build()
	wantContaining(t, err, "margin-scheme")
}

func TestLine_aMissingGroupOrIndicatorIsRefused(t *testing.T) {
	_, err := model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("1").Build()
	wantMessage(t, err, "UJP07-14 vatGroup is required")
	// The Java case passes a null indicator; Go's absent indicator is the zero TaxIndicator.
	_, err = model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("1").
		Tax(model.DdvA, model.TaxIndicator{}).Build()
	wantMessage(t, err, "UJP07-19 taxIndicator is required")
	_, err = model.NewLineBuilder().Description("x").UnitPrice("1").StandardRate(model.DdvA).Build()
	wantMessage(t, err, "UJP07-08 quantity is required")
	_, err = model.NewLineBuilder().Description("x").Quantity("1").StandardRate(model.DdvA).Build()
	wantMessage(t, err, "UJP07-09 unitPrice is required")
}

func TestLine_aBasePriceMustAddUpToTheUnitPrice(t *testing.T) {
	excise := must(model.NewBasePrice(dec("80"), dec("30"), dec("10"), "excise"))

	if got := must(widget().BasePrice(excise).Build()).BasePrice(); got != excise {
		t.Errorf("BasePrice = %+v, want %+v", got, excise)
	}
	_, err := widget().UnitPrice("101").BasePrice(excise).Build()
	wantMessage(t, err, "UJP07-22 basePrice base + add - deduct must equal the unit price 101")
}

func TestLine_theBuilderTakesBigDecimalsAndAttributes(t *testing.T) {
	lot := must(model.NewAttribute("LOT", "3454/44", model.AttributeStr))
	line := must(model.NewLineBuilder().Description("x").QuantityOf(dec("1")).UnitPriceOf(dec("2")).
		UnitDiscountOf(dec("1")).StandardRate(model.DdvV).Sku("a").SenderCode("b").
		ReceiverCode("c").DomesticProduct(true).
		Attributes([]model.Attribute{lot}).Build())

	if got := len(line.Attributes()); got != 1 {
		t.Errorf("got %d attributes, want 1", got)
	}
	if !line.DomesticProduct() {
		t.Error("DomesticProduct = false")
	}
	wantCmp(t, line.UnitPriceAfterDiscount(), "1")
	if line.Sku() != "a" || line.SenderCode() != "b" || line.ReceiverCode() != "c" {
		t.Errorf("codes = %q %q %q", line.Sku(), line.SenderCode(), line.ReceiverCode())
	}
}

func TestLine_anAbsentAttributeListIsEmpty(t *testing.T) {
	if got := must(widget().Build()).Attributes(); len(got) != 0 {
		t.Errorf("Attributes = %v, want none", got)
	}
}

// TestGo_lineBuilderReportsATextThatIsNotADecimal: Java's builder takes a String and throws
// NumberFormatException from the setter; Go reports the first unparsable text from Build.
func TestGo_lineBuilderReportsATextThatIsNotADecimal(t *testing.T) {
	for name, builder := range map[string]*model.LineBuilder{
		"quantity":     widget().Quantity("two"),
		"unitPrice":    widget().UnitPrice("1,5"),
		"unitDiscount": widget().UnitDiscount("x"),
	} {
		if _, err := builder.Build(); err == nil {
			t.Errorf("%s: want an error for text that is not a decimal", name)
		}
	}
	// Only the first parse failure is kept.
	_, err := widget().Quantity("two").UnitPrice("three").Build()
	if err == nil || err.Error() == "" {
		t.Fatal("want the parse error")
	}
}

// TestGo_lineOptionalTextsAreCheckedByTheCanonicalConstructor: a blank optional text is refused with the same
// message Java gives (Go's "" is the absent value, so whitespace stands for Java's blank).
func TestGo_lineOptionalTextsAreCheckedByTheCanonicalConstructor(t *testing.T) {
	must(widget().Sku("S").SenderCode("x").Unit("U").Build())
	_, err := widget().Sku(" ").Build()
	wantMessage(t, err, "UJP07-02 sku must not be blank; omit it instead")
	_, err = widget().Unit("12345678901").Build()
	wantMessage(t, err, "UJP07-07 unit is at most 10 characters")
}
