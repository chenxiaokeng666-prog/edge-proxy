package view

import "github.com/ktrubilo9/edge-proxy/internal/config"

type SecurityConfigResponse struct {
	RateLimiting config.RateLimitingConfig `json:"rate_limiting"`
}
