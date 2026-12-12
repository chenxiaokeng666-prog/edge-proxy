package config

import (
	"strings"
	"testing"
)

func TestValidateConfigRejectsDomainsDifferingOnlyInCase(t *testing.T) {
	cfg, err := LoadConfig("../../configs/config.json")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	duplicate := cfg.VirtualHosts[0]
	duplicate.Domain = strings.ToUpper(duplicate.Domain)
	cfg.VirtualHosts = append(cfg.VirtualHosts, duplicate)

	if err := ValidateConfig(cfg); err == nil || !strings.Contains(err.Error(), "duplicate virtual host domain") {
		t.Fatalf("error = %v, want duplicate virtual host domain", err)
	}
}
