package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type configFile struct {
	Root string `json:"root"`
}

func storageRoot(rootOverride, configPath string) (string, error) {
	if rootOverride != "" {
		return filepath.Abs(rootOverride)
	}
	if configPath != "" {
		return rootFromConfig(configPath)
	}
	if path, ok := discoverConfig(); ok {
		return rootFromConfig(path)
	}
	return filepath.Abs("contextq")
}

func rootFromConfig(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var cfg configFile
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", err
	}
	if cfg.Root == "" {
		return "", fmt.Errorf("config root is required")
	}
	if filepath.IsAbs(cfg.Root) {
		return cfg.Root, nil
	}
	return filepath.Abs(filepath.Join(filepath.Dir(path), cfg.Root))
}

func discoverConfig() (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for {
		candidate := filepath.Join(dir, "contextq.config")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
