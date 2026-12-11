package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var allowedCareDetailKeys = map[string]struct{}{
	"amount_ml":           {},
	"brand":               {},
	"stage":               {},
	"left_sec":            {},
	"right_sec":           {},
	"duration_min":        {},
	"last_side":           {},
	"food_type":           {},
	"food_name":           {},
	"amount":              {},
	"unit":                {},
	"is_first_try":        {},
	"allergy_watch_until": {},
	"acceptance":          {},
	"red_butt":            {},
	"diaper_cream":        {},
	"pee_amount":          {},
	"pee_color":           {},
	"poop_amount":         {},
	"stool_color":         {},
	"is_abnormal_color":   {},
	"consistency":         {},
	"temp_c":              {},
	"site":                {},
	"medicine_name":       {},
	"dose":                {},
	"severity":            {},
	"mood":                {},
	"skin_status":         {},
	"is_custom":           {},
	"text":                {},
	"symptoms":            {},
	"temperature_c":       {},
	"visited":             {},
	"note":                {},
}

// ValidateAndNormalizeCarePayload strictly validates CareDetailPayload against
// OpenAPI CareDetailPayload (additionalProperties: false + x-subtype-required + field constraints)
// and normalizes derived fields such as allergy_watch_until, is_abnormal_color, and is_custom.
func ValidateAndNormalizeCarePayload(subType string, raw map[string]any, startTime time.Time) (map[string]any, error) {
	if raw == nil {
		raw = map[string]any{}
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if _, ok := allowedCareDetailKeys[k]; !ok {
			return nil, ErrValidation(fmt.Sprintf("unknown field %q in detail_payload", k))
		}
		if v != nil {
			out[k] = v
		}
	}

	switch subType {
	case SubTypeFormula, SubTypeBottle:
		amt, err := reqInt(out, "amount_ml", 0, 500)
		if err != nil {
			return nil, err
		}
		out["amount_ml"] = amt
		if err := optStrLen(out, "brand", 40); err != nil {
			return nil, err
		}
		if err := optStrLen(out, "stage", 20); err != nil {
			return nil, err
		}

	case SubTypeBreastDirect:
		left, err := reqInt(out, "left_sec", 0, 86400)
		if err != nil {
			return nil, err
		}
		right, err := reqInt(out, "right_sec", 0, 86400)
		if err != nil {
			return nil, err
		}
		if left+right < 1 {
			return nil, ErrValidation("left_sec + right_sec must be >= 1")
		}
		out["left_sec"] = left
		out["right_sec"] = right
		if _, has := out["duration_min"]; !has {
			dur := (left + right + 30) / 60
			if dur < 1 {
				dur = 1
			}
			out["duration_min"] = dur
		} else {
			dur, err := reqInt(out, "duration_min", 0, 1440)
			if err != nil {
				return nil, err
			}
			out["duration_min"] = dur
		}
		if err := optEnum(out, "last_side", "left", "right"); err != nil {
			return nil, err
		}

	case SubTypeFood:
		if err := reqEnum(out, "food_type", "solid", "water"); err != nil {
			return nil, err
		}
		if err := reqStrLen(out, "food_name", 1, 40); err != nil {
			return nil, err
		}
		if v, ok := out["amount"]; ok {
			f, ok := toFloat(v)
			if !ok || f < 0 {
				return nil, ErrValidation("amount must be >= 0")
			}
			out["amount"] = f
		}
		if err := optEnum(out, "unit", "ml", "g", "spoon"); err != nil {
			return nil, err
		}
		if err := optEnum(out, "acceptance", "like", "neutral", "reject"); err != nil {
			return nil, err
		}
		if v, ok := out["is_first_try"]; ok {
			b, ok := v.(bool)
			if !ok {
				return nil, ErrValidation("is_first_try must be boolean")
			}
			if b {
				if _, hasUntil := out["allergy_watch_until"]; !hasUntil {
					out["allergy_watch_until"] = startTime.UTC().Add(72 * time.Hour).Format(time.RFC3339)
				}
			}
		}
		if v, ok := out["allergy_watch_until"]; ok {
			s, ok := v.(string)
			if !ok {
				return nil, ErrValidation("allergy_watch_until must be RFC3339 string")
			}
			if _, err := time.Parse(time.RFC3339, s); err != nil {
				return nil, ErrValidation("allergy_watch_until must be RFC3339 date-time")
			}
		}

	case SubTypeDry:
		if err := optBool(out, "red_butt"); err != nil {
			return nil, err
		}
		if err := optBool(out, "diaper_cream"); err != nil {
			return nil, err
		}

	case SubTypePee:
		if err := reqEnum(out, "pee_amount", "small", "medium", "large"); err != nil {
			return nil, err
		}
		if err := optEnum(out, "pee_color", "clear", "light_yellow", "dark_yellow"); err != nil {
			return nil, err
		}
		if err := optBool(out, "red_butt"); err != nil {
			return nil, err
		}
		if err := optBool(out, "diaper_cream"); err != nil {
			return nil, err
		}

	case SubTypePoop:
		if err := validatePoopFields(out); err != nil {
			return nil, err
		}
		if err := optBool(out, "red_butt"); err != nil {
			return nil, err
		}
		if err := optBool(out, "diaper_cream"); err != nil {
			return nil, err
		}

	case SubTypeBoth:
		if err := reqEnum(out, "pee_amount", "small", "medium", "large"); err != nil {
			return nil, err
		}
		if err := optEnum(out, "pee_color", "clear", "light_yellow", "dark_yellow"); err != nil {
			return nil, err
		}
		if err := validatePoopFields(out); err != nil {
			return nil, err
		}
		if err := optBool(out, "red_butt"); err != nil {
			return nil, err
		}
		if err := optBool(out, "diaper_cream"); err != nil {
			return nil, err
		}

	case SubTypeNap, SubTypeNightSleep:
		if _, has := out["duration_min"]; has {
			d, err := reqInt(out, "duration_min", 0, 1440)
			if err != nil {
				return nil, err
			}
			out["duration_min"] = d
		}

	case SubTypeTemp:
		v, ok := out["temp_c"]
		if !ok {
			return nil, ErrValidation("temp_c is required")
		}
		f, ok := toFloat(v)
		if !ok || f < 34.0 || f > 43.0 {
			return nil, ErrValidation("temp_c must be between 34.0 and 43.0")
		}
		out["temp_c"] = f
		if _, hasSite := out["site"]; !hasSite {
			out["site"] = "axillary"
		} else if err := optEnum(out, "site", "axillary", "oral", "rectal", "ear", "forehead"); err != nil {
			return nil, err
		}

	case SubTypeMed:
		if err := reqStrLen(out, "medicine_name", 1, 30); err != nil {
			return nil, err
		}
		if err := optStrLen(out, "dose", 30); err != nil {
			return nil, err
		}

	case SubTypeSpitUp:
		if err := reqEnum(out, "severity", "small", "large", "projectile"); err != nil {
			return nil, err
		}

	case SubTypeMood:
		if err := reqEnum(out, "mood", "happy", "fussy", "crying", "sleepy"); err != nil {
			return nil, err
		}

	case SubTypeSkin:
		if err := reqStrLen(out, "skin_status", 1, 20); err != nil {
			return nil, err
		}
		statusVal := strings.TrimSpace(out["skin_status"].(string))
		out["skin_status"] = statusVal
		out["is_custom"] = !IsFixedSkinStatus(statusVal)

	case SubTypeIllness:
		hasSymptom := false
		if raw, ok := out["symptoms"]; ok {
			items, ok := toStringSlice(raw)
			if !ok || len(items) == 0 {
				return nil, ErrValidation("symptoms must be a non-empty string array")
			}
			if len(items) > 10 {
				return nil, ErrValidation("symptoms supports at most 10 items")
			}
			trimmed := make([]string, 0, len(items))
			for _, item := range items {
				s := strings.TrimSpace(item)
				if n := utf8.RuneCountInString(s); n < 1 || n > 20 {
					return nil, ErrValidation("each symptom must be 1–20 characters")
				}
				trimmed = append(trimmed, s)
			}
			out["symptoms"] = trimmed
			hasSymptom = true
		}
		hasTemp := false
		if raw, ok := out["temperature_c"]; ok {
			f, ok := toFloat(raw)
			if !ok || f < 34.0 || f > 43.0 {
				return nil, ErrValidation("temperature_c must be between 34.0 and 43.0")
			}
			out["temperature_c"] = f
			hasTemp = true
		}
		if !hasSymptom && !hasTemp {
			return nil, ErrValidation("illness requires a non-empty symptoms list or temperature_c")
		}
		if err := optBool(out, "visited"); err != nil {
			return nil, err
		}
		if err := optStrLen(out, "note", 500); err != nil {
			return nil, err
		}

	case SubTypeOther:
		if err := reqStrLen(out, "text", 1, 100); err != nil {
			return nil, err
		}

	default:
		return nil, ErrValidation(fmt.Sprintf("unsupported sub_type %q", subType))
	}

	return out, nil
}

func validatePoopFields(out map[string]any) error {
	if err := reqEnum(out, "poop_amount", "small", "medium", "large"); err != nil {
		return err
	}
	if err := reqEnum(out, "stool_color", "golden_yellow", "yellow_green", "dark_green", "gray_white", "red_blood", "black"); err != nil {
		return err
	}
	sc := out["stool_color"].(string)
	out["is_abnormal_color"] = IsAbnormalStoolColor(sc)

	rawCons, ok := out["consistency"]
	if !ok {
		return ErrValidation("consistency is required")
	}
	items, ok := toStringSlice(rawCons)
	if !ok || len(items) == 0 {
		return ErrValidation("consistency must be a non-empty string array")
	}
	validCons := map[string]bool{
		"watery": true, "mushy": true, "soft": true, "formed": true,
		"hard": true, "mucus": true, "curds": true, "foamy": true,
	}
	for _, it := range items {
		if !validCons[it] {
			return ErrValidation(fmt.Sprintf("invalid consistency item %q", it))
		}
	}
	out["consistency"] = items
	return nil
}

func reqInt(m map[string]any, key string, min, max int) (int, error) {
	v, ok := m[key]
	if !ok {
		return 0, ErrValidation(fmt.Sprintf("%s is required", key))
	}
	iv, ok := toInt(v)
	if !ok {
		return 0, ErrValidation(fmt.Sprintf("%s must be an integer", key))
	}
	if iv < min || iv > max {
		return 0, ErrValidation(fmt.Sprintf("%s must be between %d and %d", key, min, max))
	}
	return iv, nil
}

func reqStrLen(m map[string]any, key string, minRunes, maxRunes int) error {
	v, ok := m[key]
	if !ok {
		return ErrValidation(fmt.Sprintf("%s is required", key))
	}
	s, ok := v.(string)
	if !ok {
		return ErrValidation(fmt.Sprintf("%s must be a string", key))
	}
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < minRunes || n > maxRunes {
		return ErrValidation(fmt.Sprintf("%s length must be between %d and %d", key, minRunes, maxRunes))
	}
	m[key] = s
	return nil
}

func optStrLen(m map[string]any, key string, maxRunes int) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return ErrValidation(fmt.Sprintf("%s must be a string", key))
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxRunes {
		return ErrValidation(fmt.Sprintf("%s max length is %d", key, maxRunes))
	}
	m[key] = s
	return nil
}

func reqEnum(m map[string]any, key string, allowed ...string) error {
	v, ok := m[key]
	if !ok {
		return ErrValidation(fmt.Sprintf("%s is required", key))
	}
	return checkEnumVal(key, v, allowed...)
}

func optEnum(m map[string]any, key string, allowed ...string) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	return checkEnumVal(key, v, allowed...)
}

func checkEnumVal(key string, v any, allowed ...string) error {
	s, ok := v.(string)
	if !ok {
		return ErrValidation(fmt.Sprintf("%s must be a string", key))
	}
	for _, a := range allowed {
		if s == a {
			return nil
		}
	}
	return ErrValidation(fmt.Sprintf("%s has invalid value %q", key, s))
}

func optBool(m map[string]any, key string) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	if _, ok := v.(bool); !ok {
		return ErrValidation(fmt.Sprintf("%s must be boolean", key))
	}
	return nil
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		if x != float64(int(x)) {
			return 0, false
		}
		return int(x), true
	case json.Number:
		iv, err := x.Int64()
		return int(iv), err == nil
	default:
		return 0, false
	}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		fv, err := x.Float64()
		return fv, err == nil
	default:
		return 0, false
	}
}

func toStringSlice(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}
