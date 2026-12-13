package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigRejectsUnrecognizedContent(t *testing.T) {
	tests := map[string]struct{ data, wantError string }{
		"setting from v0.1.0-alpha": {
			data:      `{"health_check": {"path": "/health", "interval_seconds": 2}}`,
			wantError: `unknown field "path"`,
		},
		"misspelled setting": {data: `{"backend": []}`, wantError: `unknown field "backend"`},
		"second document":    {data: `{} {}`, wantError: "unexpected data"},
		"stray bracket":      {data: `{}}`, wantError: "unexpected data"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tt.data), 0600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			_, err := LoadConfig(path)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) || !strings.Contains(err.Error(), "config.json") {
				t.Errorf("error = %v, want it to name the file and contain %q", err, tt.wantError)
			}
		})
	}
}
