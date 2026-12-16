package model

import (
	"testing"

	"github.com/blagojsk/e-faktura/golang/decimal"
)

// Tests of the unexported functions Java tests as package-private ones: needsComment, notionalVat, negated and
// BasePrice.unitPrice.

func mustValue[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func internalWidget() *LineBuilder {
	return NewLineBuilder().Description("Widget").Quantity("2").UnitPrice("100").StandardRate(DdvA)
}

func requireCmp(t *testing.T, got decimal.Decimal, want string) {
	t.Helper()
	if !got.Defined() || got.Cmp(decimal.MustParse(want)) != 0 {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestLine_aTransferredLineCarriesNoVatButKnowsWhatTheRateWouldAdd(t *testing.T) {
	transferred := mustValue(TaxIndicatorsSnapshot20260827.Get("DDV-11-A-G"))
	line := mustValue(internalWidget().Tax(DdvA, transferred).Build())

	requireCmp(t, line.TotalVat(), "0")
	requireCmp(t, line.notionalVat(), "36")
}

func TestValueTypes_aBasePriceAddsUpAndNeverGoesNegative_unitPrice(t *testing.T) {
	basePrice := mustValue(NewBasePrice(decimal.MustParse("80"), decimal.Decimal{}, decimal.Decimal{}, ""))

	requireCmp(t, basePrice.unitPrice(), "80")
}

func TestValueTypes_aStornoAndACorrectionNeedAReasonAndOtherAskForFreeText_needsComment(t *testing.T) {
	// Only S-5 ("Друго") and C08 ("Друго") ask for the free text; every other known reason goes without.
	for _, reason := range []VoidReason{S1, S2, S3, S4} {
		if reason.needsComment() {
			t.Errorf("%s should not need a comment", reason.Code())
		}
	}
	if !S5.needsComment() {
		t.Error("S-5 should need a comment")
	}
	for _, reason := range []CorrectionReason{C01, C02, C03, C04, C05, C06, C07} {
		if reason.needsComment() {
			t.Errorf("%s should not need a comment", reason.Code())
		}
	}
	if !C08.needsComment() {
		t.Error("C08 should need a comment")
	}
}

// TestGo_negatedFlipsTheQuantityAndNothingElse: a storno's lines are the described ones with the sign written.
func TestGo_negatedFlipsTheQuantityAndNothingElse(t *testing.T) {
	line := mustValue(internalWidget().Build())
	negated := line.negated()

	requireCmp(t, negated.Quantity(), "-2")
	requireCmp(t, line.Quantity(), "2")
	negated.quantity = line.quantity
	if negated.Description() != line.Description() || negated.UnitPrice() != line.UnitPrice() {
		t.Errorf("negated changed more than the quantity: %+v", negated)
	}
}

// TestGo_vatImpactOfRefusesAnUnknownName: the snapshot's rows are checked when the package loads.
func TestGo_vatImpactOfRefusesAnUnknownName(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("want a panic for an impact name that is none of the five")
		}
	}()
	vatImpactOf("BOGUS")
}
