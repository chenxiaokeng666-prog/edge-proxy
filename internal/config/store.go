package config

import (
	"encoding/json"
	"os"
)

func LoadConfig(path string) (*FullConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var fullConfig FullConfig
	if err := json.Unmarshal(data, &fullConfig); err != nil {
		return nil, err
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
