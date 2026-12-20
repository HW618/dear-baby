package migrate

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNormalizeTimestampTruncatesToMillisecondsUTC(t *testing.T) {
	in := time.Date(2026, 6, 3, 1, 2, 3, 456789000, time.FixedZone("CST", 8*3600))
	got, err := normalizeValue(KindTimestamp, in)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06-02T17:02:03.456Z" {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeDateFromText(t *testing.T) {
	got, err := normalizeValue(KindDate, "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06-01" {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeBoolFromSQLiteInteger(t *testing.T) {
	got, err := normalizeValue(KindBool, int64(1))
	if err != nil {
		t.Fatal(err)
	}
	if got != true {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeJSONParsesTextAndKeepsNumbers(t *testing.T) {
	got, err := normalizeValue(KindJSON, `{"amount_ml":120}`)
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	if n, ok := m["amount_ml"].(json.Number); !ok || n.String() != "120" {
		t.Fatalf("got %#v", m["amount_ml"])
	}
}

func TestNormalizeJSONArrayRejectsObject(t *testing.T) {
	if _, err := normalizeValue(KindJSONArray, `{"a":1}`); err == nil {
		t.Fatal("expected error")
	}
}

func TestEncodeSQLiteTimestampAsFixedText(t *testing.T) {
	got, err := encodeValue(BackendSQLite, KindTimestamp, "", "2026-06-03T01:02:03.456Z")
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06-03T01:02:03.456Z" {
		t.Fatalf("got %v", got)
	}
}

func TestEncodePostgresDateAsTime(t *testing.T) {
	got, err := encodeValue(BackendPostgres, KindDate, "", "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.(time.Time); !ok {
		t.Fatalf("got %T", got)
	}
}

func TestNormalizeJSONRawMessageStringScalars(t *testing.T) {
	cases := map[string]string{
		`"/admin"`: "/admin",
		`""`:       "",
		`"123"`:    "123",
	}
	for in, want := range cases {
		got, err := normalizeValue(KindJSON, json.RawMessage(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got != want {
			t.Fatalf("%s: got %#v, want %q", in, got, want)
		}
	}
}

func TestEncodePostgresInetAcceptsPrefix(t *testing.T) {
	got, err := encodeValue(BackendPostgres, KindInet, "", "10.0.0.1/24")
	if err != nil {
		t.Fatal(err)
	}
	prefix, ok := got.(netip.Prefix)
	if !ok {
		t.Fatalf("got %T", got)
	}
	if prefix.String() != "10.0.0.1/24" {
		t.Fatalf("got %v", prefix)
	}
}

func TestNormalizeDateUTCNormalizesAcrossDayBoundary(t *testing.T) {
	in := time.Date(2026, 6, 1, 1, 0, 0, 0, time.FixedZone("CST", 8*3600))
	got, err := normalizeValue(KindDate, in)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-05-31" {
		t.Fatalf("got %v", got)
	}
}

func TestEncodeSQLiteDateUTCNormalizesAcrossDayBoundary(t *testing.T) {
	in := time.Date(2026, 6, 1, 1, 0, 0, 0, time.FixedZone("CST", 8*3600))
	got, err := encodeValue(BackendSQLite, KindDate, "", in)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-05-31" {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeIntRejectsFractionalFloat(t *testing.T) {
	if _, err := normalizeValue(KindInt, 1.9); err == nil {
		t.Fatal("expected error")
	}
}

func TestNormalizeIntAcceptsIntegralJSONNumberExponent(t *testing.T) {
	got, err := normalizeValue(KindInt, json.Number("1e3"))
	if err != nil {
		t.Fatal(err)
	}
	if got != int64(1000) {
		t.Fatalf("got %#v", got)
	}
}

func TestEncodePostgresJSONArrayRejectsNullElement(t *testing.T) {
	if _, err := encodeValue(BackendPostgres, KindJSONArray, "", []any{"a", nil}); err == nil {
		t.Fatal("expected error")
	}
}

func TestNormalizeUUIDStringRoundTrip(t *testing.T) {
	const id = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"
	const upper = "3F2504E0-4F89-41D3-9A0C-0305E82C3301"
	norm, err := normalizeValue(KindUUID, id)
	if err != nil {
		t.Fatal(err)
	}
	if norm != id {
		t.Fatalf("normalize got %v", norm)
	}
	upperNorm, err := normalizeValue(KindUUID, upper)
	if err != nil {
		t.Fatal(err)
	}
	if upperNorm != id {
		t.Fatalf("uppercase normalize got %v, want %v", upperNorm, id)
	}
	enc, err := encodeValue(BackendPostgres, KindUUID, "", norm)
	if err != nil {
		t.Fatal(err)
	}
	if enc != id {
		t.Fatalf("encode got %v", enc)
	}
}

func TestNormalizeUUIDUppercaseCanonicalizes(t *testing.T) {
	const upper = "3F2504E0-4F89-41D3-9A0C-0305E82C3301"
	const want = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"
	got, err := normalizeValue(KindUUID, upper)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := normalizeValue(KindUUID, "not-a-uuid"); err == nil {
		t.Fatal("expected error for invalid uuid")
	}
	arr, err := normalizeValue(KindJSONArray, `["3F2504E0-4F89-41D3-9A0C-0305E82C3301","not-uuid"]`)
	if err != nil {
		t.Fatal(err)
	}
	list, ok := arr.([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("got %#v", arr)
	}
	if list[0] != want {
		t.Fatalf("uuid element = %v, want %v", list[0], want)
	}
	if list[1] != "not-uuid" {
		t.Fatalf("non-uuid element = %v", list[1])
	}
}

func TestNormalizeBytesFromByteSlice(t *testing.T) {
	got, err := normalizeValue(KindBytes, []byte("abc"))
	if err != nil {
		t.Fatal(err)
	}
	if got != "YWJj" {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeIntFromJSONNumber(t *testing.T) {
	got, err := normalizeValue(KindInt, json.Number("42"))
	if err != nil {
		t.Fatal(err)
	}
	if got != int64(42) {
		t.Fatalf("got %#v", got)
	}
}

func TestNormalizeFloatFromJSONNumber(t *testing.T) {
	got, err := normalizeValue(KindFloat, json.Number("1.5"))
	if err != nil {
		t.Fatal(err)
	}
	if got != 1.5 {
		t.Fatalf("got %v", got)
	}
}

func TestEncodePostgresUUIDArray(t *testing.T) {
	const id = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"
	got, err := encodeValue(BackendPostgres, KindJSONArray, "_uuid", []any{id})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := got.([]uuid.UUID)
	if !ok {
		t.Fatalf("got %T", got)
	}
	if len(list) != 1 || list[0].String() != id {
		t.Fatalf("got %v", list)
	}
}

func TestNormalizeJSONArrayAcceptsNull(t *testing.T) {
	got, err := normalizeValue(KindJSONArray, json.RawMessage("null"))
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("got %#v, want nil", got)
	}
}
