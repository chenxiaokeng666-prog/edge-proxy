package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateConfigRejectsEquivalentDomains(t *testing.T) {
	variants := map[string]func(string) string{
		"case":         strings.ToUpper,
		"trailing dot": func(domain string) string { return domain + "." },
	}
	for name, variant := range variants {
		t.Run(name, func(t *testing.T) {
			cfg, err := LoadConfig("../../configs/config.json")
			if err != nil {
				t.Fatalf("load config: %v", err)
			}
			duplicate := cfg.VirtualHosts[0]
			duplicate.Domain = variant(duplicate.Domain)
			cfg.VirtualHosts = append(cfg.VirtualHosts, duplicate)

			if err := ValidateConfig(cfg); err == nil || !strings.Contains(err.Error(), "duplicate virtual host domain") {
				t.Fatalf("error = %v, want duplicate virtual host domain", err)
			}
		})
	}
}

func TestNormalizeHost(t *testing.T) {
	tests := map[string]string{
		"app.example.local":       "app.example.local",
		"APP.EXAMPLE.LOCAL":       "app.example.local",
		"app.example.local:8080":  "app.example.local",
		"app.example.local.":      "app.example.local",
		"App.Example.Local.:8080": "app.example.local",
		"127.0.0.1:8080":          "127.0.0.1",
		"[2001:DB8::1]:8080":      "2001:db8::1",
		"[2001:db8::1]":           "2001:db8::1",
		"2001:db8::1":             "2001:db8::1",
		"":                        "",
	}
	for host, want := range tests {
		if got := NormalizeHost(host); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestVirtualHostChangesAcceptEquivalentDomainsAndKeepTheOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{
		"backends": [{"id": "b", "url": "http://backend", "weight": 1, "enabled": true}],
		"virtual_hosts": [{"domain": "App.Local.", "backend_ids": ["b"]}]
	}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	service, err := NewService(path)
	if err != nil {
		t.Fatalf("create service: %v", err)
	}

	vhost := VirtualHost{Domain: "app.local", BackendIDs: []string{"b"}}
	if err := service.AddVirtualHost(vhost); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("add equivalent domain: error = %v, want already exists", err)
	}
	if err := service.UpdateVirtualHost("app.local", vhost); err != nil {
		t.Fatalf("update: %v", err)
	}
	saved, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load saved config: %v", err)
	}
	if got := saved.VirtualHosts[0].Domain; got != "App.Local." {
		t.Errorf("saved domain = %q, want the original spelling", got)
	}
	if err := service.RemoveVirtualHost("APP.local"); err != nil {
		t.Errorf("remove: %v", err)
	}
}

func TestNormalizeHostIdempotentEdgeCases(t *testing.T) {
	inputs := []string{
		"a.example..",
		"a.example...",
		"[[::1]]",
		"[a.example.]:8080",
		"[a.example..]:8080",
		"[a:b]:80",
		"...",
	}
	for _, host := range inputs {
		once := NormalizeHost(host)
		twice := NormalizeHost(once)
		if once != twice {
			t.Errorf("NormalizeHost(%q) not idempotent: once=%q twice=%q", host, once, twice)
		}
	}
	if got := NormalizeHost("a.example.."); got != "a.example" {
		t.Errorf("NormalizeHost(%q) = %q, want %q", "a.example..", got, "a.example")
	}
}
