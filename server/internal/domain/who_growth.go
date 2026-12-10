package domain

import (
	"math"
	"time"
)

type lmsPoint struct {
	AgeMonths float64
	L         float64
	M         float64
	S         float64
}

var (
	whoWeightBoys = []lmsPoint{
		{0, 0.3487, 3.3464, 0.14602},
		{1, 0.2297, 4.4709, 0.13395},
		{2, 0.1970, 5.5675, 0.12385},
		{3, 0.1738, 6.3762, 0.11727},
		{4, 0.1553, 7.0023, 0.11316},
		{5, 0.1395, 7.5105, 0.11080},
		{6, 0.1257, 7.9340, 0.10958},
		{9, 0.0906, 8.9049, 0.10903},
		{12, 0.0604, 9.6479, 0.11002},
		{15, 0.0329, 10.3016, 0.11127},
		{18, 0.0074, 10.9410, 0.11258},
		{24, -0.0398, 12.1515, 0.11496},
		{30, -0.0836, 13.3075, 0.11730},
		{36, -0.1256, 14.3429, 0.11991},
		{42, -0.1665, 15.3249, 0.12302},
		{48, -0.2063, 16.3489, 0.12649},
		{54, -0.2446, 17.3457, 0.13022},
		{60, -0.2810, 18.3366, 0.13426},
		{66, -0.3050, 19.4200, 0.13800},
		{72, -0.3250, 20.5100, 0.14200},
	}

	whoWeightGirls = []lmsPoint{
		{0, 0.3809, 3.2322, 0.14171},
		{1, 0.1714, 4.1873, 0.13724},
		{2, 0.0962, 5.1282, 0.13000},
		{3, 0.0402, 5.8458, 0.12619},
		{4, -0.0050, 6.4237, 0.12402},
		{5, -0.0430, 6.8985, 0.12274},
		{6, -0.0756, 7.2970, 0.12204},
		{9, -0.1518, 8.2259, 0.12138},
		{12, -0.2060, 8.9481, 0.12174},
		{15, -0.2452, 9.5964, 0.12242},
		{18, -0.2738, 10.2265, 0.12329},
		{24, -0.3088, 11.4775, 0.12573},
		{30, -0.3259, 12.7124, 0.12881},
		{36, -0.3352, 13.8503, 0.13250},
		{42, -0.3408, 14.9560, 0.13671},
		{48, -0.3452, 16.0697, 0.14130},
		{54, -0.3497, 17.1636, 0.14605},
		{60, -0.3547, 18.2193, 0.15080},
		{66, -0.3600, 19.2200, 0.15500},
		{72, -0.3650, 20.2200, 0.15900},
	}

	whoHeightBoys = []lmsPoint{
		{0, 1, 49.8842, 0.03795},
		{1, 1, 54.7244, 0.03557},
		{2, 1, 58.4249, 0.03424},
		{3, 1, 61.4292, 0.03328},
		{4, 1, 63.8860, 0.03257},
		{5, 1, 65.9026, 0.03204},
		{6, 1, 67.6236, 0.03165},
		{9, 1, 71.9687, 0.03117},
		{12, 1, 75.7488, 0.03137},
		{15, 1, 79.1458, 0.03196},
		{18, 1, 82.2587, 0.03274},
		{24, 1, 87.1161, 0.03465},
		{30, 1, 91.9306, 0.03651},
		{36, 1, 96.0835, 0.03814},
		{42, 1, 99.7848, 0.03951},
		{48, 1, 103.3273, 0.04065},
		{54, 1, 106.7097, 0.04166},
		{60, 1, 109.9992, 0.04261},
		{66, 1, 113.0000, 0.04340},
		{72, 1, 116.0000, 0.04410},
	}

	whoHeightGirls = []lmsPoint{
		{0, 1, 49.1477, 0.03790},
		{1, 1, 53.6872, 0.03640},
		{2, 1, 57.0673, 0.03568},
		{3, 1, 59.8029, 0.03520},
		{4, 1, 62.0899, 0.03486},
		{5, 1, 64.0301, 0.03463},
		{6, 1, 65.7311, 0.03448},
		{9, 1, 70.1435, 0.03433},
		{12, 1, 74.0150, 0.03447},
		{15, 1, 77.5236, 0.03484},
		{18, 1, 80.7079, 0.03538},
		{24, 1, 85.7153, 0.03686},
		{30, 1, 90.7429, 0.03835},
		{36, 1, 95.0515, 0.03966},
		{42, 1, 98.9765, 0.04081},
		{48, 1, 102.7312, 0.04182},
		{54, 1, 106.1977, 0.04274},
		{60, 1, 109.4426, 0.04358},
		{66, 1, 112.4000, 0.04430},
		{72, 1, 115.1000, 0.04490},
	}

	whoHeadBoys = []lmsPoint{
		{0, 1, 34.4618, 0.03686},
		{1, 1, 37.2759, 0.03133},
		{2, 1, 39.1285, 0.02997},
		{3, 1, 40.5135, 0.02928},
		{4, 1, 41.6317, 0.02883},
		{5, 1, 42.5597, 0.02850},
		{6, 1, 43.3306, 0.02825},
		{9, 1, 45.0342, 0.02776},
		{12, 1, 46.0937, 0.02755},
		{15, 1, 46.8473, 0.02753},
		{18, 1, 47.4348, 0.02762},
		{24, 1, 48.3208, 0.02795},
		{30, 1, 48.9830, 0.02832},
		{36, 1, 49.5008, 0.02868},
		{42, 1, 49.9140, 0.02900},
		{48, 1, 50.2512, 0.02929},
		{54, 1, 50.5269, 0.02955},
		{60, 1, 50.7446, 0.02977},
	}

	whoHeadGirls = []lmsPoint{
		{0, 1, 33.8787, 0.03496},
		{1, 1, 36.5463, 0.03141},
		{2, 1, 38.2521, 0.03037},
		{3, 1, 39.5328, 0.02980},
		{4, 1, 40.5817, 0.02941},
		{5, 1, 41.4547, 0.02911},
		{6, 1, 42.1920, 0.02887},
		{9, 1, 43.8350, 0.02840},
		{12, 1, 44.8981, 0.02819},
		{15, 1, 45.6761, 0.02811},
		{18, 1, 46.2995, 0.02812},
		{24, 1, 47.2435, 0.02826},
		{30, 1, 47.9690, 0.02847},
		{36, 1, 48.5506, 0.02870},
		{42, 1, 49.0268, 0.02892},
		{48, 1, 49.4237, 0.02914},
		{54, 1, 49.7568, 0.02935},
		{60, 1, 50.0352, 0.02954},
	}
)

const avgDaysPerMonth = 30.4375

// CalcGrowthAgeMonths computes fractional age in months at measuredAt,
// optionally applying preterm corrected age based on expectedBirthday (for babies <= 24 months chronological age).
func CalcGrowthAgeMonths(birthday time.Time, expectedBirthday *time.Time, measuredAt time.Time, useCorrected bool) (ageMonths float64, correctedApplied bool) {
	loc := LoadLocation(DefaultTimeZone)
	bLocal := time.Date(birthday.Year(), birthday.Month(), birthday.Day(), 0, 0, 0, 0, loc)
	mLocal := measuredAt.In(loc)
	chronDays := mLocal.Sub(bLocal).Hours() / 24.0
	if chronDays < 0 {
		chronDays = 0
	}
	chronMonths := chronDays / avgDaysPerMonth

	if useCorrected && expectedBirthday != nil {
		eLocal := time.Date(expectedBirthday.Year(), expectedBirthday.Month(), expectedBirthday.Day(), 0, 0, 0, 0, loc)
		if eLocal.After(bLocal) && chronMonths <= 24.0 {
			corrDays := mLocal.Sub(eLocal).Hours() / 24.0
			if corrDays < 0 {
				corrDays = 0
			}
			return roundTo2(corrDays / avgDaysPerMonth), true
		}
	}
	return roundTo2(chronMonths), false
}

func whoTable(metric, gender string) ([]lmsPoint, bool) {
	isGirl := gender == "girl"
	switch metric {
	case "weight":
		if isGirl {
			return whoWeightGirls, true
		}
		return whoWeightBoys, true
	case "height":
		if isGirl {
			return whoHeightGirls, true
		}
		return whoHeightBoys, true
	case "head":
		if isGirl {
			return whoHeadGirls, true
		}
		return whoHeadBoys, true
	default:
		return nil, false
	}
}

func interpolateLMS(table []lmsPoint, ageMonths float64) (lmsPoint, bool) {
	if len(table) == 0 {
		return lmsPoint{}, false
	}
	if ageMonths < 0 {
		ageMonths = 0
	}
	maxAge := table[len(table)-1].AgeMonths
	if ageMonths > maxAge {
		return lmsPoint{}, false
	}
	if ageMonths == table[0].AgeMonths {
		return table[0], true
	}
	for i := 1; i < len(table); i++ {
		if ageMonths <= table[i].AgeMonths {
			p0, p1 := table[i-1], table[i]
			t := (ageMonths - p0.AgeMonths) / (p1.AgeMonths - p0.AgeMonths)
			return lmsPoint{
				AgeMonths: ageMonths,
				L:         p0.L + t*(p1.L-p0.L),
				M:         p0.M + t*(p1.M-p0.M),
				S:         p0.S + t*(p1.S-p0.S),
			}, true
		}
	}
	return table[len(table)-1], true
}

func lmsValueForZ(p lmsPoint, z float64) float64 {
	if math.Abs(p.L) < 1e-6 {
		return p.M * math.Exp(p.S*z)
	}
	base := 1.0 + p.L*p.S*z
	if base <= 0 {
		return p.M * math.Exp(p.S*z)
	}
	return p.M * math.Pow(base, 1.0/p.L)
}

// EvaluateWHOGrowth computes Z-score and percentile (0.1..99.9) for a metric at ageMonths.
func EvaluateWHOGrowth(metric, gender string, ageMonths, value float64) (zScore *float64, percentile *float64) {
	if value <= 0 {
		return nil, nil
	}
	table, ok := whoTable(metric, gender)
	if !ok {
		return nil, nil
	}
	p, inRange := interpolateLMS(table, ageMonths)
	if !inRange || p.M <= 0 || p.S <= 0 {
		return nil, nil
	}
	var z float64
	if math.Abs(p.L) < 1e-6 {
		z = math.Log(value/p.M) / p.S
	} else {
		z = (math.Pow(value/p.M, p.L) - 1.0) / (p.L * p.S)
	}
	// WHO standard restriction for extreme tails (|Z| > 3 uses linear SD extrapolation, optional; keeping exact CDF clamped nicely)
	cdf := 0.5 * (1.0 + math.Erf(z/math.Sqrt2))
	pct := math.Round(cdf*1000.0) / 10.0
	if pct < 0.1 {
		pct = 0.1
	} else if pct > 99.9 {
		pct = 99.9
	}
	zr := roundTo2(z)
	return &zr, &pct
}

// BuildWHOReferenceCurve returns P3/P15/P50/P85/P97 curve points for the given metric and gender.
func BuildWHOReferenceCurve(metric, gender string) []WHOCurvePoint {
	table, ok := whoTable(metric, gender)
	if !ok {
		return []WHOCurvePoint{}
	}
	const (
		z3  = -1.8807936
		z15 = -1.0364334
		z50 = 0.0
		z85 = 1.0364334
		z97 = 1.8807936
	)
	out := make([]WHOCurvePoint, 0, len(table))
	for _, pt := range table {
		out = append(out, WHOCurvePoint{
			AgeMonths: pt.AgeMonths,
			P3:        roundTo2(lmsValueForZ(pt, z3)),
			P15:       roundTo2(lmsValueForZ(pt, z15)),
			P50:       roundTo2(lmsValueForZ(pt, z50)),
			P85:       roundTo2(lmsValueForZ(pt, z85)),
			P97:       roundTo2(lmsValueForZ(pt, z97)),
		})
	}
	return out
}

func roundTo2(v float64) float64 {
	return math.Round(v*100.0) / 100.0
}
