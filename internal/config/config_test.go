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

func TestLoadBudgetsHide(t *testing.T) {
	cfg, err := Load(writeFiles(t, validBody, "secret-key"), false)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Budgets.Hide {
		t.Error("Budgets.Hide = true with the key omitted, want false")
	}

	body := strings.Replace(validBody, "budgets:\n", "budgets:\n  hide: true\n", 1)
	cfg, err = Load(writeFiles(t, body, "secret-key"), false)
	if err != nil {
		t.Fatalf("Load() with budgets.hide error = %v", err)
	}
	if !cfg.Budgets.Hide {
		t.Error("Budgets.Hide = false, want true")
	}
}

func TestLoadCards(t *testing.T) {
	load := func(cards string) (*Config, error) {
		return Load(writeFiles(t, validBody+"cards:\n"+cards, "secret-key"), false)
	}

	cfg, err := load("  - {name: Card A, closing_day: 3, due_day: 1}\n")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if want := (Card{Name: "Card A", ClosingDay: 3, DueDay: 1}); len(cfg.Cards) != 1 || cfg.Cards[0] != want {
		t.Errorf("Cards = %+v, want [%+v]", cfg.Cards, want)
	}

	for name, cards := range map[string]string{
		"no name":                 "  - {closing_day: 3, due_day: 1}\n",
		"no closing day":          "  - {name: Card A, due_day: 1}\n",
		"due day too big":         "  - {name: Card A, closing_day: 3, due_day: 32}\n",
		"manual with closing day": "  - {name: Card A, closing_day: 3, due_day: 1, manual: true}\n",
		"listed twice":            "  - {name: Card A, closing_day: 3, due_day: 1}\n  - {name: Card A, closing_day: 4, due_day: 1}\n",
	} {
		if _, err := load(cards); err == nil {
			t.Errorf("%s: Load() succeeded, want error", name)
		}
	}
}

func TestLoadExpenses(t *testing.T) {
	load := func(expenses string) (*Config, error) {
		return Load(writeFiles(t, validBody+expenses, "secret-key"), false)
	}

	cfg, err := load("cards:\n  - {name: Card B, due_day: 31, manual: true, from_expenses: true}\nexpenses:\n  account: Expenses\n  bills:\n    - {name: Daycare, amount: 2000.50, day: 27}\n")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Cards[0].Manual || !cfg.Cards[0].FromExpenses {
		t.Errorf("Cards[0] = %+v, want manual and from expenses", cfg.Cards[0])
	}
	if want := (Bill{Name: "Daycare", Amount: 2000.50, Day: 27}); cfg.Expenses.Account != "Expenses" || cfg.Expenses.Bills[0] != want {
		t.Errorf("Expenses = %+v, want account Expenses with %+v", cfg.Expenses, want)
	}

	for name, body := range map[string]string{
		"no account": "expenses:\n  bills:\n    - {name: Daycare, amount: 10, day: 27}\n",
		"no name":    "expenses:\n  account: Expenses\n  bills:\n    - {amount: 10, day: 27}\n",
		"no amount":  "expenses:\n  account: Expenses\n  bills:\n    - {name: Daycare, day: 27}\n",
		"bad day":    "expenses:\n  account: Expenses\n  bills:\n    - {name: Daycare, amount: 10, day: 32}\n",
	} {
		if _, err := load(body); err == nil {
			t.Errorf("%s: Load() succeeded, want error", name)
		}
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
