package metrics

import (
	"net/http"
	"sync"
)

type HTTPMetrics struct {
	RequestSizeTotal  uint64
	ResponseSizeTotal uint64

	StatusCodes struct {
		mu    sync.RWMutex
		items map[int]uint64
	}
	MethodsCount struct {
		mu    sync.RWMutex
		items map[string]uint64
	}
}

func (h *HTTPMetrics) RecordStatusCode(status int) {
	h.StatusCodes.mu.Lock()
	defer h.StatusCodes.mu.Unlock()
	h.StatusCodes.items[status]++
}

// RecordMethod counts a request method. Clients can send any token as a method
// and every distinct one would become a permanent time series, so unknown methods
// share a single label.
func (h *HTTPMetrics) RecordMethod(method string) {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
	default:
		method = "OTHER"
	}

	h.MethodsCount.mu.Lock()
	defer h.MethodsCount.mu.Unlock()
	h.MethodsCount.items[method]++
}
