package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

func LoadConfig(path string) (*FullConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// Ignoring an unknown setting would silently replace it with a default. For
	// a renamed one, such as the health check settings of v0.1.0-alpha, that
	// meant running without health checks.
	var fullConfig FullConfig
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fullConfig); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse %s: unexpected data after the configuration", path)
	}

	ApplyDefaults(&fullConfig)
	return &fullConfig, nil
}

func SaveConfig(path string, cfg *FullConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	// Write then rename so a crash cannot leave a partially encoded JSON file at
	// the configured path. The temporary file must share its directory because
	// rename atomicity is only expected on the same filesystem.
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return err
	}

	return os.Rename(tmpPath, path)
}
