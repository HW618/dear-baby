package domain

import "testing"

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
