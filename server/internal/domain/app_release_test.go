package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.3.0", "1.3.0", 0},
		{"1.3.1", "1.3.0", 1},
		{"1.9.0", "1.10.0", -1},
		{"v1.10.0", "1.9.9", 1},
		{"1.3.0+4", "1.3.0", 0},
		{"1.3.0-rc.1", "1.3.0", 0},
		{"1.3", "1.3.0", 0},
		{"1.3.0-rc.1", "1.3.0-rc.2", 0},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); (got > 0) != (tc.want > 0) || (got < 0) != (tc.want < 0) {
			t.Fatalf("CompareSemver(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCompareReleaseUpdate(t *testing.T) {
	if CompareReleaseUpdate("1.3.0", 4, "1.3.0", 3) <= 0 {
		t.Fatal("higher build number must win")
	}
	if CompareReleaseUpdate("1.4.0", 3, "1.3.9", 3) <= 0 {
		t.Fatal("higher semver must win when builds match")
	}
	if CompareReleaseUpdate("1.3.0", 3, "1.3.0", 3) != 0 {
		t.Fatal("same release must compare equal")
	}
}

func TestAppReleaseStatusJSONShape(t *testing.T) {
	raw, err := json.Marshal(AppReleaseStatus{
		Platform:            AppReleasePlatformAndroid,
		Channel:             AppReleaseChannelStable,
		MinSupportedVersion: "1.3.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"latest":null`) {
		t.Fatalf("nil latest must marshal as null: %s", raw)
	}

	raw, err = json.Marshal(AppRelease{ID: "r1", StorageObjectID: "app-releases/android/1.3.1/obj.apk"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "storage_object_id") || strings.Contains(string(raw), "obj.apk") {
		t.Fatalf("storage object key must never reach clients: %s", raw)
	}
}
