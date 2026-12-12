package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ktrubilo9/edge-proxy/internal/proxy/runtime"
)

func TestRateLimitCannotBeBypassedWithHostVariants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{
		"backends": [{"id": "b", "url": "http://backend", "weight": 1, "enabled": true}],
		"security": {"policies": [{"id": "strict", "rate_limiting": {"enabled": true, "rate_per_ip": 1, "burst": 1, "window_sec": 60}}]},
		"virtual_hosts": [{"domain": "app.local", "backend_ids": ["b"], "security_policy_id": "strict"}]
	}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	rt, err := runtime.NewRuntime(path)
	if err != nil {
		t.Fatalf("create runtime: %v", err)
	}
	handler := NewRateLimitMiddleware(rt, nil).Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	var allowed int
	for _, host := range []string{"app.local", "APP.local", "App.Local:8080"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			allowed++
		}
	}
	if allowed != 1 {
		t.Fatalf("allowed requests = %d, want 1 shared across host variants", allowed)
	}
}
