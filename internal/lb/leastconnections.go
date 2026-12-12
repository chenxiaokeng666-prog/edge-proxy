package lb

import (
	"math/rand/v2"
	"sync/atomic"

	"github.com/ktrubilo9/edge-proxy/internal/config"
	"github.com/ktrubilo9/edge-proxy/internal/metrics"
)

// LeastConnections picks the backend with the fewest active connections relative
// to its weight. Ties are broken at random in proportion to weight: they are the
// normal case under light load, where a fixed order would send everything to one
// backend.
type LeastConnections struct {
	metrics *metrics.Metrics
}

func NewLeastConnections(metrics *metrics.Metrics) *LeastConnections {
	return &LeastConnections{metrics: metrics}
}

func (lc *LeastConnections) Next(backends []*config.BackendConfig) (*config.BackendConfig, error) {
	if len(backends) == 0 {
		return nil, ErrNoAvailableBackend
	}

	var best *config.BackendConfig
	var lowestLoad float64
	var tiedWeight int64
	for _, b := range backends {
		if !b.Enabled {
			continue
		}
		bm := lc.metrics.Backends.Get(b.URL)
		if bm == nil {
			continue
		}

		weight := max(int64(b.Weight), 1)
		load := float64(atomic.LoadUint64(&bm.ActiveConnections)) / float64(weight)
		switch {
		case best == nil || load < lowestLoad:
			best, lowestLoad, tiedWeight = b, load, weight
		case load == lowestLoad:
			// Replacing the pick with probability weight/total gives every tied
			// backend its weighted share without collecting them first.
			tiedWeight += weight
			if rand.Int64N(tiedWeight) < weight {
				best = b
			}
		}
	}

	if best == nil {
		return nil, ErrNoAvailableBackend
	}
	return best, nil
}
