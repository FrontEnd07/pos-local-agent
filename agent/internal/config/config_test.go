package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMissingConfigStartsSetup(t *testing.T) {
	cfg, configured, err := LoadForStartup(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if configured {
		t.Fatal("missing configuration must require setup")
	}
	if cfg.ListenAddress != "127.0.0.1:17861" || cfg.POSStartPath != "/setup" {
		t.Fatalf("unexpected defaults: %#v", cfg)
	}
}

func TestConfigureAndSave(t *testing.T) {
	cfg, err := Configure(Defaults(), 2, 3, "http://192.168.10.5:8069/")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentID != "store-002-pos-003" || cfg.POSStartPath != "/pos/ui/3/login" {
		t.Fatalf("unexpected device identity: %#v", cfg)
	}
	if len(cfg.SharedSecret) < 32 {
		t.Fatal("device secret was not generated")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, configured, err := LoadForStartup(path)
	if err != nil {
		t.Fatal(err)
	}
	if !configured || loaded.StoreNumber != 2 || loaded.RegisterNumber != 3 {
		t.Fatalf("saved configuration was not restored: %#v", loaded)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("unexpected mode: %o", info.Mode().Perm())
	}
}

func TestConfigureEnrolledUsesServerIdentity(t *testing.T) {
	cfg, err := ConfigureEnrolled(
		Defaults(), 7, 19, "http://odoo.local:8069/",
		"store-007-pos-019", "server-generated-secret-abcdefghijklmnopqrstuvwxyz",
		"/pos/ui/19/login",
	)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentID != "store-007-pos-019" || cfg.SharedSecret != "server-generated-secret-abcdefghijklmnopqrstuvwxyz" {
		t.Fatalf("server enrollment identity was changed: %#v", cfg)
	}
	if cfg.POSStartPath != "/pos/ui/19/login" || cfg.CentralURL != "http://odoo.local:8069" {
		t.Fatalf("unexpected enrolled routes: %#v", cfg)
	}
}

func TestLegacyConfigIsMigratedInMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	legacy := `{
  "listen_address":"127.0.0.1:17861",
  "database_path":"/tmp/outbox.sqlite",
  "central_url":"http://192.168.1.2:8069",
  "agent_id":"store-012-pos-034",
  "shared_secret":"abcdefghijklmnopqrstuvwxyzABCDEFGH",
  "pos_start_path":"/pos/ui/34/login"
}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, configured, err := LoadForStartup(path)
	if err != nil {
		t.Fatal(err)
	}
	if !configured || cfg.StoreNumber != 12 || cfg.RegisterNumber != 34 {
		t.Fatalf("legacy values were not derived: %#v", cfg)
	}
}
