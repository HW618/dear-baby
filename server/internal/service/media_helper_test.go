package service

import "testing"

func TestMimeExt(t *testing.T) {
	cases := map[string]string{
		"image/png":                 "png",
		"image/webp":                "webp",
		"image/jpeg":                "jpg",
		"image/jpeg; charset=utf-8": "jpg",
		"video/mp4":                 "mp4",
		"video/quicktime":           "mov",
		"application/octet-stream":  "bin",
	}
	for in, want := range cases {
		if got := mimeExt(in); got != want {
			t.Errorf("mimeExt(%q) = %q, want %q", in, got, want)
		}
	}
}
