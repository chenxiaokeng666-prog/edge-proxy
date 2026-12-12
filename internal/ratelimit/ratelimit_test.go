package ratelimit

import (
	"testing"
	"testing/synctest"
	"time"
)

func countAllowed(limiter *RateLimiter, ip string, attempts int) int {
	allowed := 0
	for range attempts {
		if limiter.Allow(ip) {
			allowed++
		}
	}
	return allowed
}

func TestRateLimiterCountsRequestsPerWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewRateLimiter(60, 10, time.Minute)
		defer limiter.Stop()

		if got := countAllowed(limiter, "client", 100); got != 10 {
			t.Errorf("initial burst allowed %d requests, want 10", got)
		}
		time.Sleep(5 * time.Second)
		if got := countAllowed(limiter, "client", 100); got != 5 {
			t.Errorf("allowed %d requests after 5s at 60 per minute, want 5", got)
		}
		if got := countAllowed(limiter, "other client", 100); got != 10 {
			t.Errorf("other client was allowed %d requests, want its own burst of 10", got)
		}
	})
}

func TestRateLimiterCleanupDoesNotRefillBuckets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// One request every six minutes: after 15 minutes only two are earned.
		limiter := NewRateLimiter(10, 10, time.Hour)
		defer limiter.Stop()

		countAllowed(limiter, "client", 100)
		time.Sleep(15 * time.Minute)
		if got := countAllowed(limiter, "client", 100); got != 2 {
			t.Errorf("allowed %d requests after 15 minutes, want 2", got)
		}

		time.Sleep(2 * time.Hour)
		synctest.Wait()
		limiter.mu.Lock()
		defer limiter.mu.Unlock()
		if len(limiter.limits) != 0 {
			t.Errorf("%d refilled buckets were kept, want 0", len(limiter.limits))
		}
	})
}
