package metrics

import (
	"sort"
	"sync"
	"time"
)

// durationBuckets are upper bounds in seconds.
var durationBuckets = [...]float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60}

// DurationHistogram counts how long client requests took from arrival to the
// last byte of the response. Unlike backend latency, which ends with the
// response headers, it includes the transfer to the client.
type DurationHistogram struct {
	mu     sync.Mutex
	counts [len(durationBuckets)]uint64
	total  uint64
	sum    float64
}

func (h *DurationHistogram) Observe(d time.Duration) {
	seconds := d.Seconds()
	bucket := sort.SearchFloat64s(durationBuckets[:], seconds)

	h.mu.Lock()
	defer h.mu.Unlock()
	h.total++
	h.sum += seconds
	if bucket < len(h.counts) {
		h.counts[bucket]++
	}
}

// Snapshot returns the number of observations, their sum in seconds and, for
// each upper bound, how many observations did not exceed it.
func (h *DurationHistogram) Snapshot() (total uint64, sum float64, cumulative map[float64]uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()

	cumulative = make(map[float64]uint64, len(h.counts))
	var below uint64
	for i, count := range h.counts {
		below += count
		cumulative[durationBuckets[i]] = below
	}
	return h.total, h.sum, cumulative
}
