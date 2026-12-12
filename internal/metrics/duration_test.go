package metrics

import (
	"testing"
	"time"
)

func TestDurationHistogramCountsCumulatively(t *testing.T) {
	var h DurationHistogram
	for _, d := range []time.Duration{time.Millisecond, 5 * time.Millisecond, 300 * time.Millisecond, 2 * time.Minute} {
		h.Observe(d)
	}

	total, sum, buckets := h.Snapshot()
	if total != 4 || sum < 120.305 || sum > 120.307 {
		t.Errorf("total = %d, sum = %v; want 4 and 120.306", total, sum)
	}
	for bound, want := range map[float64]uint64{0.005: 2, 0.25: 2, 0.5: 3, 60: 3} {
		if buckets[bound] != want {
			t.Errorf("observations up to %vs = %d, want %d", bound, buckets[bound], want)
		}
	}
}
