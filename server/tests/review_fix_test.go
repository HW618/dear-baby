package tests

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestReviewFix_IncrWithTTLDoesNotRefreshWindow guards the fixed-window rate
// limiter: later increments must not extend the expiry of an existing counter.
func TestReviewFix_IncrWithTTLDoesNotRefreshWindow(t *testing.T) {
	h := setupHarness(t)
	ctx := context.Background()
	key := "rl:test:review_fix:" + uuid.NewString()
	t.Cleanup(func() { _ = h.rdb.Del(context.Background(), key) })

	n, err := h.rdb.IncrWithTTL(ctx, key, 250*time.Millisecond)
	if err != nil || n != 1 {
		t.Fatalf("first increment: n=%d err=%v", n, err)
	}
	// Keep incrementing while the window is still open; the TTL should not move.
	time.Sleep(150 * time.Millisecond)
	if n, err = h.rdb.IncrWithTTL(ctx, key, 250*time.Millisecond); err != nil || n != 2 {
		t.Fatalf("second increment: n=%d err=%v", n, err)
	}
	time.Sleep(200 * time.Millisecond) // total > original 250ms TTL
	n, err = h.rdb.IncrWithTTL(ctx, key, 250*time.Millisecond)
	if err != nil {
		t.Fatalf("third increment: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected window to have rolled over, got counter=%d", n)
	}
}
