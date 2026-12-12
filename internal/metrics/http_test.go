package metrics

import (
	"fmt"
	"net/http"
	"testing"
)

func TestRecordMethodBoundsDistinctMethods(t *testing.T) {
	m := NewMetrics()
	m.HTTP.RecordMethod(http.MethodGet)
	for i := range 100 {
		m.HTTP.RecordMethod(fmt.Sprintf("MADE-UP-%d", i))
	}

	got := m.ToHTTPMetricsResponse().MethodsCount
	if len(got) != 2 || got[http.MethodGet] != 1 || got["OTHER"] != 100 {
		t.Fatalf("methods = %v, want GET: 1 and OTHER: 100", got)
	}
}
