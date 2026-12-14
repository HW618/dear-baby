package migrate

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// timeLayout matches repo.sqliteTimeLayout: 24 chars, UTC, 3-digit millis.
const timeLayout = "2006-01-02T15:04:05.000Z"

var timeLayouts = []string{
	"2006-01-02T15:04:05.000Z",
	"2006-01-02T15:04:05.000000Z",
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func toTime(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x, nil
	case string:
		s := strings.TrimSpace(x)
		for _, layout := range timeLayouts {
			if t, err := time.Parse(layout, s); err == nil {
				return t, nil
			}
		}
		return time.Time{}, fmt.Errorf("unrecognized timestamp %q", x)
	}
	return time.Time{}, fmt.Errorf("cannot convert %T to time.Time", v)
}

func toBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case int:
		return x != 0, nil
	case int64:
		return x != 0, nil
	case float64:
		return x != 0, nil
	case json.Number:
		i, err := x.Int64()
		return i != 0, err
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "1", "true", "t":
			return true, nil
		case "0", "false", "f", "":
			return false, nil
		}
	}
	return false, fmt.Errorf("cannot convert %T to bool", v)
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case int:
		return int64(x), nil
	case int64:
		return x, nil
	case float64:
		return floatToInt64(x)
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, nil
		}
		f, err := x.Float64()
		if err != nil {
			return 0, err
		}
		return floatToInt64(f)
	case string:
		return strconv.ParseInt(strings.TrimSpace(x), 10, 64)
	}
	return 0, fmt.Errorf("cannot convert %T to int64", v)
}

// floatToInt64 converts an integral, in-range float64 to int64. Fractional or
// out-of-range values are rejected rather than silently truncated.
func floatToInt64(x float64) (int64, error) {
	if math.Trunc(x) != x {
		return 0, fmt.Errorf("cannot convert non-integral float %v to int64", x)
	}
	if x < math.MinInt64 || x >= float64(math.MaxInt64) {
		return 0, fmt.Errorf("float %v out of int64 range", x)
	}
	return int64(x), nil
}

func toFloat64(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case int64:
		return float64(x), nil
	case int:
		return float64(x), nil
	case json.Number:
		return x.Float64()
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	}
	return 0, fmt.Errorf("cannot convert %T to float64", v)
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case json.Number:
		return x.String()
	case time.Time:
		return x.UTC().Format(timeLayout)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(v)
	}
}

// normalizeValue converts a raw driver value into its canonical JSON value.
// JSON numbers are kept as json.Number so BIGINT precision survives.
func normalizeValue(kind ColumnKind, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch kind {
	case KindTimestamp:
		t, err := toTime(v)
		if err != nil {
			return nil, err
		}
		return t.UTC().Format(timeLayout), nil
	case KindDate:
		t, err := toTime(v)
		if err != nil {
			return nil, err
		}
		return t.UTC().Format("2006-01-02"), nil
	case KindBool:
		return toBool(v)
	case KindInt:
		return toInt64(v)
	case KindFloat:
		return toFloat64(v)
	case KindUUID:
		parsed, err := uuid.Parse(toString(v))
		if err != nil {
			return nil, fmt.Errorf("invalid uuid: %w", err)
		}
		return parsed.String(), nil
	case KindJSON, KindJSONArray:
		out, err := normalizeJSON(kind, v)
		if err != nil {
			return nil, err
		}
		if kind == KindJSONArray {
			return canonicalizeJSONArrayUUIDs(out)
		}
		return out, nil
	case KindBytes:
		switch b := v.(type) {
		case []byte:
			return base64.StdEncoding.EncodeToString(b), nil
		case string:
			if strings.HasPrefix(b, `\x`) {
				raw, err := hex.DecodeString(b[2:])
				if err != nil {
					return nil, fmt.Errorf("decode bytea: %w", err)
				}
				return base64.StdEncoding.EncodeToString(raw), nil
			}
			return b, nil
		}
		return nil, fmt.Errorf("cannot normalize %T as bytes", v)
	default:
		return toString(v), nil
	}
}

// normalizeJSON decodes JSON text, bytes, or a json.RawMessage into Go values.
// Numbers are kept as json.Number so BIGINT precision survives. A JSON literal
// null collapses to nil before the kind shape check, so a nullable JSON-array
// column does not abort export; the archive cannot distinguish it from SQL
// NULL, and NOT NULL constraints reject it on import. No sentinel type is used.
func normalizeJSON(kind ColumnKind, v any) (any, error) {
	switch x := v.(type) {
	case string:
		dec := json.NewDecoder(strings.NewReader(x))
		dec.UseNumber()
		var out any
		if err := dec.Decode(&out); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		if out == nil {
			return nil, nil
		}
		return checkJSONShape(kind, out)
	case json.RawMessage:
		return normalizeJSON(kind, string(x))
	case []byte:
		return normalizeJSON(kind, string(x))
	default:
		return checkJSONShape(kind, v)
	}
}

func checkJSONShape(kind ColumnKind, v any) (any, error) {
	if kind == KindJSONArray {
		if _, ok := v.([]any); !ok {
			return nil, fmt.Errorf("expected JSON array, got %T", v)
		}
	}
	return v, nil
}

// canonicalizeJSONArrayUUIDs lowercases string elements that parse as UUIDs
// (e.g. album_refs). Non-UUID strings and non-string elements are unchanged.
func canonicalizeJSONArrayUUIDs(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return v, nil
	}
	for i, item := range list {
		s, ok := item.(string)
		if !ok {
			continue
		}
		if parsed, err := uuid.Parse(s); err == nil {
			list[i] = parsed.String()
		}
	}
	return list, nil
}

// encodeValue converts a canonical value into the driver argument for the
// target backend. targetUDT is only consulted for PostgreSQL arrays.
func encodeValue(backend Backend, kind ColumnKind, targetUDT string, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch kind {
	case KindTimestamp:
		t, err := toTime(v)
		if err != nil {
			return nil, err
		}
		if backend == BackendSQLite {
			return t.UTC().Format(timeLayout), nil
		}
		return t.UTC(), nil
	case KindDate:
		if backend == BackendSQLite {
			t, err := toTime(v)
			if err != nil {
				return nil, err
			}
			return t.UTC().Format("2006-01-02"), nil
		}
		return toTime(v)
	case KindBool:
		return toBool(v)
	case KindInt:
		return toInt64(v)
	case KindFloat:
		return toFloat64(v)
	case KindJSON:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	case KindJSONArray:
		if backend == BackendPostgres {
			if targetUDT == "_uuid" {
				return toUUIDSlice(v)
			}
			return toStringSlice(v)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	case KindInet:
		if backend == BackendPostgres {
			s := toString(v)
			addr, addrErr := netip.ParseAddr(s)
			if addrErr == nil {
				return addr, nil
			}
			prefix, prefixErr := netip.ParsePrefix(s)
			if prefixErr == nil {
				return prefix, nil
			}
			return nil, fmt.Errorf("invalid inet %q: %v; %v", s, addrErr, prefixErr)
		}
		return toString(v), nil
	case KindBytes:
		return base64.StdEncoding.DecodeString(toString(v))
	default:
		return toString(v), nil
	}
}

func toStringSlice(v any) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		if s, ok := v.([]string); ok {
			return s, nil
		}
		return nil, fmt.Errorf("expected JSON array, got %T", v)
	}
	out := make([]string, len(list))
	for i, item := range list {
		if item == nil {
			return nil, fmt.Errorf("JSON array element %d is null", i)
		}
		out[i] = toString(item)
	}
	return out, nil
}

func toUUIDSlice(v any) ([]uuid.UUID, error) {
	list, err := toStringSlice(v)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, len(list))
	for i, s := range list {
		parsed, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("parse uuid %q: %w", s, err)
		}
		out[i] = parsed
	}
	return out, nil
}
