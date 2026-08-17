package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFiles(t *testing.T, yamlBody, keyBody string) string {
	t.Helper()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key")
	if err := os.WriteFile(keyPath, []byte(keyBody), 0o644); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(yamlBody), 0o644); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	return cfgPath
}

const validBody = `
listen: "127.0.0.1:8080"
key_file: "./key"
db_path: "./data/psdash.db"
refresh: "30m"
timezone: "Pacific/Auckland"
savings_accounts:
  - id: 12345
    label: "Emergency fund"
    goal: 15000
budgets:
  hide_categories: []
  hide_zero_forecast: true
  hide_transfers: true
retention:
  budget_cache_days: 90
`

func TestLoadValid(t *testing.T) {
	path := writeFiles(t, validBody, "secret-key")
	cfg, err := Load(path, false)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RefreshInterval != 30*time.Minute {
		t.Errorf("RefreshInterval = %v, want 30m", cfg.RefreshInterval)
	}
	if !filepath.IsAbs(cfg.DBPath) {
		t.Errorf("DBPath = %q, want absolute", cfg.DBPath)
	}
	dir := filepath.Dir(path)
	if !strings.HasPrefix(cfg.DBPath, dir) {
		t.Errorf("DBPath = %q, want under %q", cfg.DBPath, dir)
	}
	if cfg.Key != "secret-key" {
		t.Errorf("Key = %q, want %q", cfg.Key, "secret-key")
	}
}

func TestLoadListenAllInterfaces(t *testing.T) {
	body := strings.Replace(validBody, `listen: "127.0.0.1:8080"`, `listen: "0.0.0.0:8080"`, 1)
	path := writeFiles(t, body, "secret-key")

	if _, err := Load(path, false); err == nil {
		t.Fatal("Load() with 0.0.0.0 listen and allowAnyInterface=false, want error")
	}
	if _, err := Load(path, true); err != nil {
		t.Fatalf("Load() with 0.0.0.0 listen and allowAnyInterface=true, error = %v", err)
	}
}

func TestLoadInvalidTimezone(t *testing.T) {
	body := strings.Replace(validBody, `timezone: "Pacific/Auckland"`, `timezone: "Not/AZone"`, 1)
	path := writeFiles(t, body, "secret-key")

	if _, err := Load(path, false); err == nil {
		t.Fatal("Load() with invalid timezone, want error")
	}
}

func TestLoadInvalidRefresh(t *testing.T) {
	body := strings.Replace(validBody, `refresh: "30m"`, `refresh: "banana"`, 1)
	path := writeFiles(t, body, "secret-key")

	if _, err := Load(path, false); err == nil {
		t.Fatal("Load() with invalid refresh, want error")
	}
}

func TestLoadEmptySavingsAccounts(t *testing.T) {
	body := `
listen: "127.0.0.1:8080"
key_file: "./key"
db_path: "./data/psdash.db"
refresh: "30m"
timezone: "Pacific/Auckland"
savings_accounts: []
budgets:
  hide_categories: []
  hide_zero_forecast: true
  hide_transfers: true
retention:
  budget_cache_days: 90
`
	path := writeFiles(t, body, "secret-key")

	if _, err := Load(path, false); err == nil {
		t.Fatal("Load() with empty savings_accounts, want error")
	}
}

func TestLoadUnknownKey(t *testing.T) {
	body := validBody + "unknown_field: true\n"
	path := writeFiles(t, body, "secret-key")

	if _, err := Load(path, false); err == nil {
		t.Fatal("Load() with unknown top-level key, want error")
	}
}

func TestLoadKeyNeverLeaks(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		allowAny bool
	}{
		{"bad timezone", strings.Replace(validBody, `timezone: "Pacific/Auckland"`, `timezone: "Not/AZone"`, 1), false},
		{"bad refresh", strings.Replace(validBody, `refresh: "30m"`, `refresh: "banana"`, 1), false},
		{"unknown field", validBody + "unknown_field: true\n", false},
		{"all interfaces", strings.Replace(validBody, `listen: "127.0.0.1:8080"`, `listen: "0.0.0.0:8080"`, 1), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeFiles(t, c.body, "SUPERSECRET")
			_, err := Load(path, c.allowAny)
			if err == nil {
				t.Fatal("Load() want error")
			}
			if strings.Contains(err.Error(), "SUPERSECRET") {
				t.Errorf("error message leaks key: %v", err)
			}
		})
	}
}
