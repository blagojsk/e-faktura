package model_test

import (
	"math/rand/v2"
	"testing"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/money"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
)

// UJP's rule (/json-struktura): line values are not rounded, they are summed unrounded and the sums are rounded
// once. Rounding each line first, as 0.2.0 did, gives other totals; the gateway recomputes them and refuses a
// mismatch beyond 0.1.

func TestRounding_totalsSummedFromUnroundedLinesDifferFromTotalsOfRoundedLines(t *testing.T) {
	// Three lines of 0.335 at 18%: each line's VAT is 0.0603, its gross 0.3953. Summed unrounded and rounded
	// once the gross is 1.19; rounded per line (0.40 each) it is 1.20.
	builder := testsupport.Invoice()
	for i := 0; i < 3; i++ {
		builder.Line(must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("0.335").
			StandardRate(model.DdvA).Build()))
	}
	document := must(builder.Build())

	roundedPerLine := decimal.Zero
	for _, line := range document.EffectiveLines() {
		roundedPerLine = roundedPerLine.Add(money.Total(line.TotalWithVat()))
	}
	wantCmp(t, document.Totals().Gross, "1.19")
	if roundedPerLine.Cmp(dec("1.20")) != 0 {
		t.Errorf("rounded per line = %s, want 1.20", roundedPerLine)
	}
	if document.Totals().Gross.Cmp(roundedPerLine) == 0 {
		t.Errorf("gross %s equals the per-line rounded sum, which must differ", document.Totals().Gross)
	}
}

func TestRounding_theFourGroupsOfTheSupersededExampleStillSumBeforeTheyRound(t *testing.T) {
	// UJP's earlier primer (08.10) multi-item example, which the 21.10 primer replaced with a two-group
	// example. It is the only worked document with all four groups and with unrounded line sums (2000.0001 and
	// 3417.1001) that differ from the rounded ones, so its figures stay as a model test, not as a golden.
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("a").Quantity("1").UnitPrice("100").StandardRate(model.DdvB).Build())).
		Line(must(model.NewLineBuilder().Description("b").Quantity("1").UnitPrice("1694.9153").StandardRate(model.DdvA).Build())).
		Line(must(model.NewLineBuilder().Description("c").Quantity("1").UnitPrice("1111").StandardRate(model.DdvV).Build())).
		Line(must(model.NewLineBuilder().Description("d").Quantity("1").UnitPrice("90").
			Tax(model.DdvG, must(model.TaxIndicatorsSnapshot20260827.Get("DDV-G"))).Build())).
		Build())

	lines := document.EffectiveLines()
	if len(lines) != 4 {
		t.Fatalf("got %d effective lines, want 4", len(lines))
	}
	for i, want := range []string{"105", "2000.0001", "1222.1", "90"} {
		wantCmp(t, lines[i].TotalWithVat(), want)
	}
	wantCmp(t, document.Totals().Net, "2995.92")
	wantCmp(t, document.Totals().Vat, "421.18")
	wantCmp(t, document.Totals().Gross, "3417.1")
	wantCmp(t, document.Totals().GrossRounded, "3417")
	vatTotals := document.VatTotals()
	if len(vatTotals) != 4 {
		t.Fatalf("got %d VAT totals, want 4", len(vatTotals))
	}
	for i, want := range []string{"100", "1694.92", "1111", "90"} {
		wantCmp(t, vatTotals[i].Taxable, want)
	}
}

func TestRounding_theLibraryAlwaysSumsBeforeItRounds(t *testing.T) {
	random := rand.New(rand.NewPCG(20261020, 1))
	groups := []model.VatGroup{model.DdvA, model.DdvV, model.DdvB}
	sawADifference := false
	for round := 0; round < 500; round++ {
		builder := testsupport.Invoice()
		var lines []model.Line
		for i := 0; i < 1+random.IntN(6); i++ {
			group := groups[random.IntN(3)]
			line := must(model.NewLineBuilder().Description("x").
				QuantityOf(decimal.New(int64(1+random.IntN(50_000)), 4)).
				UnitPriceOf(decimal.New(int64(random.IntN(2_000_000)), 4)).
				StandardRate(group).Build())
			lines = append(lines, line)
			builder.Line(line)
		}
		document := must(builder.Build())

		unroundedGross, unroundedVat, roundedLinesGross := decimal.Zero, decimal.Zero, decimal.Zero
		for _, line := range lines {
			unroundedGross = unroundedGross.Add(line.TotalWithVat())
			unroundedVat = unroundedVat.Add(line.TotalVat())
			roundedLinesGross = roundedLinesGross.Add(money.Total(line.TotalWithVat()))
		}
		totals := document.Totals()
		if totals.Gross.Cmp(money.Total(unroundedGross)) != 0 {
			t.Fatalf("round %d: gross %s, want %s", round, totals.Gross, money.Total(unroundedGross))
		}
		if totals.Vat.Cmp(money.Total(unroundedVat)) != 0 {
			t.Fatalf("round %d: vat %s, want %s", round, totals.Vat, money.Total(unroundedVat))
		}
		if totals.GrossRounded.Cmp(money.Whole(unroundedGross)) != 0 {
			t.Fatalf("round %d: grossRounded %s, want %s", round, totals.GrossRounded, money.Whole(unroundedGross))
		}
		if money.Total(unroundedGross).Cmp(roundedLinesGross) != 0 {
			sawADifference = true
		}
	}
	if !sawADifference {
		t.Error("the generated cases include ones where per-line rounding would differ")
	}
}
