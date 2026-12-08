package domain

import (
	"math"
	"testing"
	"time"
)

func TestWHOGrowthCalculations(t *testing.T) {
	// 1. Exact median check: 0-month boy weight median = 3.3464 kg -> Z ~= 0, P ~= 50%
	z, pct := EvaluateWHOGrowth("weight", "boy", 0, 3.3464)
	if z == nil || pct == nil {
		t.Fatalf("expected non-nil Z and percentile")
	}
	if math.Abs(*z) > 0.02 || math.Abs(*pct-50.0) > 0.5 {
		t.Fatalf("expected Z~0, pct~50, got Z=%.2f pct=%.1f", *z, *pct)
	}

	// 2. Reference curve monotonicity for all metrics and genders
	for _, metric := range []string{"weight", "height", "head"} {
		for _, gender := range []string{"boy", "girl"} {
			curve := BuildWHOReferenceCurve(metric, gender)
			if len(curve) < 18 {
				t.Fatalf("%s/%s curve too short: %d", metric, gender, len(curve))
			}
			for _, pt := range curve {
				if !(pt.P3 < pt.P15 && pt.P15 < pt.P50 && pt.P50 < pt.P85 && pt.P85 < pt.P97) {
					t.Fatalf("%s/%s at %.1fm not monotonic: %+v", metric, gender, pt.AgeMonths, pt)
				}
			}
		}
	}

	// 3. Out-of-range age (>60m for head, >72m for weight) returns nil cleanly
	zOut, pctOut := EvaluateWHOGrowth("head", "girl", 65, 51)
	if zOut != nil || pctOut != nil {
		t.Fatalf("expected nil for head circumference > 60m")
	}
}

func TestCalcGrowthCorrectedAge(t *testing.T) {
	loc := LoadLocation(DefaultTimeZone)
	bday := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	edd := time.Date(2026, 2, 1, 0, 0, 0, 0, loc) // 1 month preterm
	measured := time.Date(2026, 5, 1, 0, 0, 0, 0, loc)

	chron, appliedChron := CalcGrowthAgeMonths(bday, &edd, measured, false)
	corr, appliedCorr := CalcGrowthAgeMonths(bday, &edd, measured, true)
	if appliedChron {
		t.Fatalf("expected corrected=false when disabled")
	}
	if !appliedCorr {
		t.Fatalf("expected corrected=true for preterm <= 24m")
	}
	if !(corr < chron && chron-corr > 0.8) {
		t.Fatalf("expected corrected age (%.2f) < chronological age (%.2f)", corr, chron)
	}

	// Over 24 months chronological -> corrected age no longer applied
	late := time.Date(2028, 6, 1, 0, 0, 0, 0, loc)
	_, appliedLate := CalcGrowthAgeMonths(bday, &edd, late, true)
	if appliedLate {
		t.Fatalf("expected corrected age not applied > 24 months")
	}
}
