package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Config struct {
	Configured      bool     `json:"configured"`
	StoreNumber     int      `json:"store_number"`
	RegisterNumber  int      `json:"register_number"`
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
	cfg, configured, err := LoadForStartup(path)
	if err != nil {
		return Config{}, err
	}
	if !configured {
		return Config{}, fmt.Errorf("initial setup is required")
	}
	return cfg, nil
}

func LoadForStartup(path string) (Config, bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Defaults(), false, nil
	}
	if err != nil {
		return Config{}, false, err
	}
	cfg := Defaults()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false, err
	}
	// Configurations created by versions before the setup wizard did not
	// contain the configured/store/register fields. Keep those installations
	// working and derive the numbers from their conventional agent ID.
	if !cfg.Configured && cfg.CentralURL != "" && cfg.AgentID != "" && cfg.SharedSecret != "" {
		cfg.Configured = true
		matches := regexp.MustCompile(`^store-(\d+)-pos-(\d+)$`).FindStringSubmatch(cfg.AgentID)
		if len(matches) == 3 {
			cfg.StoreNumber, _ = strconv.Atoi(matches[1])
			cfg.RegisterNumber, _ = strconv.Atoi(matches[2])
		}
		if cfg.StoreNumber < 1 {
			cfg.StoreNumber = 1
		}
		if cfg.RegisterNumber < 1 {
			cfg.RegisterNumber = 1
		}
	}
	applyDefaults(&cfg)
	if !cfg.Configured {
		return cfg, false, nil
	}
	if err := Validate(cfg); err != nil {
		return Config{}, false, err
	}
	return cfg, true, nil
}

func Validate(cfg Config) error {
	if cfg.ListenAddress == "" || cfg.DatabasePath == "" || cfg.CentralURL == "" || cfg.AgentID == "" || cfg.SharedSecret == "" {
		return fmt.Errorf("listen_address, database_path, central_url, agent_id and shared_secret are required")
	}
	if cfg.StoreNumber < 1 || cfg.RegisterNumber < 1 {
		return fmt.Errorf("store_number and register_number must be positive")
	}
	parsed, err := url.Parse(cfg.CentralURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("central_url must be a valid http or https URL")
	}
	if !strings.HasPrefix(cfg.POSStartPath, "/") {
		return fmt.Errorf("pos_start_path must start with /")
	}
	return nil
}

func Configure(cfg Config, storeNumber, registerNumber int, centralURL string) (Config, error) {
	if cfg.SharedSecret == "" {
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return Config{}, fmt.Errorf("generate device secret: %w", err)
		}
		cfg.SharedSecret = base64.RawURLEncoding.EncodeToString(secret)
	}
	return ConfigureEnrolled(
		cfg, storeNumber, registerNumber, centralURL,
		fmt.Sprintf("store-%03d-pos-%03d", storeNumber, registerNumber),
		cfg.SharedSecret, "/pos/ui/"+strconv.Itoa(registerNumber)+"/login",
	)
}

func ConfigureEnrolled(
	cfg Config,
	storeNumber, registerNumber int,
	centralURL, agentID, sharedSecret, posStartPath string,
) (Config, error) {
	cfg.Configured = true
	cfg.StoreNumber = storeNumber
	cfg.RegisterNumber = registerNumber
	cfg.CentralURL = strings.TrimRight(strings.TrimSpace(centralURL), "/")
	cfg.AgentID = strings.TrimSpace(agentID)
	cfg.SharedSecret = strings.TrimSpace(sharedSecret)
	cfg.POSStartPath = strings.TrimSpace(posStartPath)
	cfg.AllowedOrigins = []string{"http://127.0.0.1:17861", cfg.CentralURL}
	applyDefaults(&cfg)
	if err := Validate(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func Save(path string, cfg Config) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0640); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func Defaults() Config {
	cfg := Config{
		ListenAddress:  "127.0.0.1:17861",
		DatabasePath:   "/var/lib/odoo-pos-agent/outbox.sqlite",
		CacheDirectory: "/var/lib/odoo-pos-agent/pos-cache",
		POSStartPath:   "/setup",
	}
	return cfg
}

func applyDefaults(cfg *Config) {
	if cfg.ListenAddress == "" {
		cfg.ListenAddress = "127.0.0.1:17861"
	}
	if cfg.DatabasePath == "" {
		cfg.DatabasePath = "/var/lib/odoo-pos-agent/outbox.sqlite"
	}
	if cfg.CacheDirectory == "" {
		cfg.CacheDirectory = filepath.Join(filepath.Dir(cfg.DatabasePath), "pos-cache")
	}
	if cfg.POSStartPath == "" {
		cfg.POSStartPath = "/setup"
	}
	if cfg.ScannerMatchers == nil {
		cfg.ScannerMatchers = []string{}
	}
}
