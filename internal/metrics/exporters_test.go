package metrics

import "testing"

func TestBackendMetricsResponseKeepsPercentScale(t *testing.T) {
	m := NewMetrics()
	m.Backends.Register("backend")
	bm := m.Backends.Get("backend")
	StoreFloat64Bits(&bm.CpuPercentBits, 42.5)
	StoreFloat64Bits(&bm.MemoryPercentBits, 61)

	got := m.ToBackendMetricsResponse("backend")
	if got.CpuPercent != 42.5 || got.MemoryPercent != 61 {
		t.Fatalf("cpu = %v, memory = %v; want 42.5 and 61", got.CpuPercent, got.MemoryPercent)
	}
}
