package model_test

import (
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/model"
)

var snapshot = model.TaxIndicatorsSnapshot20260827

func snapshotGet(t *testing.T, code string) model.TaxIndicator {
	t.Helper()
	return must(snapshot.Get(code))
}

func TestTaxIndicators_theSnapshotIsDatedAndHoldsTheNinetySalesIndicatorsOfThePage(t *testing.T) {
	if got := snapshot.RetrievedOn(); got != civil.DateOf(2026, 10, 19) {
		t.Errorf("RetrievedOn = %v, want 2026-10-19", got)
	}
	if got := len(snapshot.All()); got != 90 {
		t.Errorf("All() has %d indicators, want 90", got)
	}
}

func TestTaxIndicators_theFourRateGroupsAreStandardExceptGWhichTheGatewayCallsNula(t *testing.T) {
	if got := snapshotGet(t, "DDV-A"); got != model.StandardIndicator(model.DdvA) {
		t.Errorf("DDV-A = %+v, want %+v", got, model.StandardIndicator(model.DdvA))
	}
	if got := snapshotGet(t, "DDV-V").Group(); got != model.DdvV {
		t.Errorf("DDV-V group = %v", got)
	}
	if got := snapshotGet(t, "DDV-B").VatImpact(); got != model.Standard {
		t.Errorf("DDV-B impact = %v", got)
	}
	if got := snapshotGet(t, "DDV-G").VatImpact(); got != model.Nula {
		t.Errorf("DDV-G impact = %v", got)
	}
	if got, want := snapshotGet(t, "DDV-G").Note(), "ДДВ не е пресметан согласно член 51 став 3 од ЗДДВ"; got != want {
		t.Errorf("DDV-G note = %q, want %q", got, want)
	}
}

func TestTaxIndicators_everyIndicatorThatIsNotStandardCarriesTheNoteTheGatewayWants(t *testing.T) {
	for _, indicator := range snapshot.All() {
		if indicator.VatImpact() != model.Standard && strings.TrimSpace(indicator.Note()) == "" {
			t.Errorf("%s (%v) carries no note", indicator.Code(), indicator.VatImpact())
		}
	}
}

func TestTaxIndicators_theImpactsFollowTheNamesOfTheIndicators(t *testing.T) {
	rows := []struct {
		code   string
		impact model.VatImpact
	}{
		{"DDV-8-2", model.Nula},
		{"DDV-9-1", model.Osloboden},
		{"DDV-10-13-1-1", model.Osloboden},
		{"DDV-11-A-G", model.Prenesen},
		{"DDV-12-4", model.Prenesen},
		{"DDV-M-18", model.Marginalna},
		{"ZDSJD-18", model.Standard},
		{"DDV-10-BN", model.Standard},
	}
	for _, row := range rows {
		if got := snapshotGet(t, row.code).VatImpact(); got != row.impact {
			t.Errorf("%s impact = %v, want %v", row.code, got, row.impact)
		}
	}
}

func TestTaxIndicators_anIndicatorOfSeveralGroupsHasNoGroupOfItsOwn(t *testing.T) {
	for _, code := range []string{"DDV-uvoz", "DDV-vaucer-E"} {
		if got := snapshotGet(t, code).Group(); got != 0 {
			t.Errorf("%s group = %v, want none", code, got)
		}
	}
}

func TestTaxIndicators_codesAreStoredAsThePagePrintsThem(t *testing.T) {
	// The page writes a Cyrillic О in DDV-11-A-О and a Cyrillic А in DDV-PNPI-А; a Latin spelling is another code.
	if _, ok := snapshot.Find("DDV-11-A-О"); !ok {
		t.Error("the Cyrillic DDV-11-A-О is missing")
	}
	if _, ok := snapshot.Find("DDV-11-A-O"); ok {
		t.Error("the Latin DDV-11-A-O must not be found")
	}
	if _, ok := snapshot.Find("DDV-PNPI-А"); !ok {
		t.Error("the Cyrillic DDV-PNPI-А is missing")
	}
}

func TestTaxIndicators_theSecondRowPrintedAsDdv10144sixIsStoredUnderTheChangelogsCode(t *testing.T) {
	if note := snapshotGet(t, "DDV-10-14-4-6").Note(); !strings.Contains(note, "14 став 4 точка 6") {
		t.Errorf("DDV-10-14-4-6 note = %q", note)
	}
	if note := snapshotGet(t, "DDV-10-14-6").Note(); !strings.Contains(note, "14 став 6") {
		t.Errorf("DDV-10-14-6 note = %q", note)
	}
}

func TestTaxIndicators_anUnknownCodeIsRefusedByNameAndAnExplicitIndicatorIsPossible(t *testing.T) {
	_, err := snapshot.Get("DDV-NEW")
	wantMessage(t, err, "UJP07-19 taxIndicator DDV-NEW is not in the snapshot of 2026-10-19; "+
		"state its vatImpact explicitly")
	indicator := must(model.NewTaxIndicator("DDV-NEW", model.Osloboden, model.DdvG, "note"))
	if indicator.Code() != "DDV-NEW" {
		t.Errorf("Code = %q", indicator.Code())
	}
}

func TestTaxIndicators_aNoteIsRequiredUnlessTheImpactIsStandard(t *testing.T) {
	_, err := model.NewTaxIndicator("DDV-NEW", model.Prenesen, model.DdvA, "")
	wantMessage(t, err, "UJP09-01-02 vatTaxIndicatorNote is required for DDV-NEW, whose impact is PRENESEN")
	standard := must(model.NewTaxIndicator("DDV-NEW", model.Standard, model.DdvA, ""))
	if standard.Note() != "" {
		t.Errorf("Note = %q, want none", standard.Note())
	}
	_, err = model.NewTaxIndicator("DDV-NEW", 0, model.DdvA, "")
	wantMessage(t, err, "UJP07-19 taxIndicator.vatImpact is required")
	_, err = model.NewTaxIndicator(" ", model.Standard, 0, "")
	wantMessage(t, err, "UJP07-19 taxIndicator.code is required")
}
