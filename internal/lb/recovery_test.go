package lb

import (
	"testing"
)

// A score only changes when a backend gets requests. If a bad moment brings its
// probability down to practically zero, the balancer never finds out that the
// backend works again.
func TestAdaptiveLBReturnsToRecoveredBackend(t *testing.T) {
	tests := []struct {
		name      string
		failures  int
		latencyMs float64
	}{
		{name: "one failure", failures: 1, latencyMs: 5},
		{name: "long outage", failures: 200, latencyMs: 5},
		{name: "one timeout", failures: 1, latencyMs: 30_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, backends := newTestBackends(1, 1, 1)
			for _, b := range backends {
				for range 50 {
					m.RecordBackendResult(b.URL, 5, false, 200)
				}
			}
			recovered := backends[2]
			for range tt.failures {
				m.RecordBackendResult(recovered.URL, tt.latencyMs, true, 502)
			}

			balancer := NewAdaptiveLB(m)
			const requests, lastPart = 20_000, 5_000
			picked := 0
			for i := range requests {
				b, err := balancer.Next(backends)
				if err != nil {
					t.Fatalf("select backend: %v", err)
				}
				m.RecordBackendResult(b.URL, 5, false, 200)
				if b == recovered && i >= requests-lastPart {
					picked++
				}
			}
			if share := float64(picked) / lastPart; share < 0.2 {
				t.Errorf("recovered backend got %.1f%% of the last %d requests, want about a third", share*100, lastPart)
			}
		})
	}
}

// Trying a bad backend again must stay cheap: rarely, and not while an earlier
// request to it is still waiting.
func TestAdaptiveLBLimitsRequestsToFailingBackend(t *testing.T) {
	for _, tt := range []struct {
		name              string
		activeConnections uint64
		minShare          float64
		maxShare          float64
	}{
		{name: "idle", minShare: 0.01, maxShare: 0.03},
		{name: "still waiting", activeConnections: 1, maxShare: 0.001},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, backends := newTestBackends(1, 1, 1)
			setupBackendMetrics(m, backends[0].URL, 5, 0, 0, 2)
			setupBackendMetrics(m, backends[1].URL, 5, 0, 0, 2)
			setupBackendMetrics(m, backends[2].URL, 5, 1, 50, tt.activeConnections)

			const picks = 20_000
			share := float64(countPicks(t, NewAdaptiveLB(m), backends, picks)[backends[2].Id]) / picks
			if share < tt.minShare || share > tt.maxShare {
				t.Errorf("failing backend got %.2f%% of requests, want %.1f%% to %.1f%%", share*100, tt.minShare*100, tt.maxShare*100)
			}
		})
	}
}

func TestAdaptiveLBLimitsExplorationWithManyBackends(t *testing.T) {
	weights := make([]int32, 100)
	for i := range weights {
		weights[i] = 1
	}
	m, backends := newTestBackends(weights...)
	setupBackendMetrics(m, backends[0].URL, 5, 0, 0, 2)
	for _, b := range backends[1:] {
		setupBackendMetrics(m, b.URL, 5, 1, 50, 0)
	}

	const picks = 20_000
	share := float64(countPicks(t, NewAdaptiveLB(m), backends, picks)[backends[0].Id]) / picks
	if share < 0.85 {
		t.Errorf("only working backend got %.0f%% of requests, want at least 85%%", share*100)
	}
}
