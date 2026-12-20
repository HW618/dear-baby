package discovery

import (
	"slices"
	"testing"
)

func TestResolvePort(t *testing.T) {
	tests := []struct {
		name       string
		listenAddr string
		lanBaseURL string
		want       int
		wantErr    bool
	}{
		{"host and port", "0.0.0.0:8080", "", 8080, false},
		{"colon port only", ":9090", "", 9090, false},
		{"fallback to lan url explicit port", "", "http://192.168.1.50:8181", 8181, false},
		{"fallback to lan url https default", "", "https://nas.local", 443, false},
		{"fallback to lan url http default", "", "http://nas.local", 80, false},
		{"listen addr takes precedence", ":8080", "http://192.168.1.50:9999", 8080, false},
		{"both empty errors", "", "", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolvePort(tc.listenAddr, tc.lanBaseURL)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got port %d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("port = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBuildInstanceName(t *testing.T) {
	got := BuildInstanceName("亲亲宝贝.家庭", "srv_01jfk7a8b9c0d1e2f3g4h5j6k7")
	if got != "亲亲宝贝家庭-h5j6k7" {
		t.Fatalf("instance = %q, want %q", got, "亲亲宝贝家庭-h5j6k7")
	}
	if len(got) > 63 {
		t.Fatalf("instance exceeds 63 bytes: %d", len(got))
	}

	empty := BuildInstanceName("", "srv_abc123")
	if empty != "dear-baby-abc123" {
		t.Fatalf("empty display name = %q, want %q", empty, "dear-baby-abc123")
	}

	longName := BuildInstanceName("这是一个非常非常非常非常非常非常非常非常非常非常长的家庭服务器名字用于测试字节截断", "srv_123456")
	if len(longName) > 63 {
		t.Fatalf("long instance exceeds 63 bytes: %d (%q)", len(longName), longName)
	}
}

func TestBuildTXTRecords(t *testing.T) {
	txt := BuildTXTRecords(Options{
		ServerID:      "srv_test_001",
		DisplayName:   "我家服务器",
		ServerVersion: "v1.3.0",
	})
	for _, want := range []string{"v=1", "id=srv_test_001", "name=我家服务器", "ver=v1.3.0"} {
		if !slices.Contains(txt, want) {
			t.Fatalf("txt %v missing %q", txt, want)
		}
	}
}

func TestStartDisabledIsNoop(t *testing.T) {
	adv, err := Start(Options{Enabled: false}, nil)
	if err != nil || adv != nil {
		t.Fatalf("expected (nil, nil), got (%v, %v)", adv, err)
	}
}
