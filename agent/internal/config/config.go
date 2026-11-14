package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	ListenAddress   string   `json:"listen_address"`
	DatabasePath    string   `json:"database_path"`
	CentralURL      string   `json:"central_url"`
	AgentID         string   `json:"agent_id"`
	SharedSecret    string   `json:"shared_secret"`
	AllowedOrigins  []string `json:"allowed_origins"`
	CacheDirectory  string   `json:"cache_directory"`
	POSStartPath    string   `json:"pos_start_path"`
	ScannerMatchers []string `json:"scanner_matchers"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.ListenAddress == "" || cfg.DatabasePath == "" || cfg.CentralURL == "" || cfg.AgentID == "" || cfg.SharedSecret == "" {
		return Config{}, fmt.Errorf("listen_address, database_path, central_url, agent_id and shared_secret are required")
	}
	cfg.CentralURL = strings.TrimRight(cfg.CentralURL, "/")
	if cfg.CacheDirectory == "" {
		cfg.CacheDirectory = filepath.Join(filepath.Dir(cfg.DatabasePath), "pos-cache")
	}
	if cfg.POSStartPath == "" {
		cfg.POSStartPath = "/pos/ui/1/login"
	}
	if !strings.HasPrefix(cfg.POSStartPath, "/") {
		return Config{}, fmt.Errorf("pos_start_path must start with /")
	}
	return cfg, nil
}
