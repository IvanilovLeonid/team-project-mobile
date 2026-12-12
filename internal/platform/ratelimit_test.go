package platform

import (
	"sync"
	"testing"
	"time"
)

func TestRateLimiterBlocksAfterMax(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiterWithClock(5, 15*time.Minute, func() time.Time { return now })

	for i := 0; i < 5; i++ {
		allowed, _ := limiter.Allow("203.0.113.5|guest@example.org")
		if !allowed {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
	}
	allowed, retry := limiter.Allow("203.0.113.5|guest@example.org")
	if allowed {
		t.Fatal("sixth attempt should be blocked")
	}
	if retry <= 0 || retry > 15*time.Minute {
		t.Fatalf("retry after = %v, want within (0, 15m]", retry)
	}

	now = now.Add(15 * time.Minute)
	allowed, _ = limiter.Allow("203.0.113.5|guest@example.org")
	if !allowed {
		t.Fatal("attempt after the window should be allowed")
	}
}

func TestRateLimiterResetAndCleanup(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiterWithClock(1, time.Minute, func() time.Time { return now })

	limiter.Allow("a")
	if allowed, _ := limiter.Allow("a"); allowed {
		t.Fatal("second attempt should be blocked")
	}
	limiter.Reset("a")
	if allowed, _ := limiter.Allow("a"); !allowed {
		t.Fatal("attempt after Reset should be allowed")
	}

	limiter.Allow("b")
	if limiter.Len() != 2 {
		t.Fatalf("Len = %d, want 2", limiter.Len())
	}
	now = now.Add(2 * time.Minute)
	limiter.Cleanup()
	if limiter.Len() != 0 {
		t.Fatalf("Len after cleanup = %d, want 0", limiter.Len())
	}
}

func TestRateLimiterIsConcurrencySafe(t *testing.T) {
	limiter := NewRateLimiter(100, time.Minute)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limiter.Allow("shared")
		}()
	}
	wg.Wait()
	if limiter.Len() != 1 {
		t.Fatalf("Len = %d, want 1", limiter.Len())
	}
}
