package config

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type SavingsAccount struct {
	ID    int64   `yaml:"id"`
	Label string  `yaml:"label"`
	Goal  float64 `yaml:"goal"`
}

type Budgets struct {
	HideCategories   []int64 `yaml:"hide_categories"`
	HideZeroForecast bool    `yaml:"hide_zero_forecast"`
	HideTransfers    bool    `yaml:"hide_transfers"`
}

type Retention struct {
	BudgetCacheDays int `yaml:"budget_cache_days"`
}

type Config struct {
	Listen          string           `yaml:"listen"`
	KeyFile         string           `yaml:"key_file"`
	DBPath          string           `yaml:"db_path"`
	Refresh         string           `yaml:"refresh"`
	Timezone        string           `yaml:"timezone"`
	SavingsAccounts []SavingsAccount `yaml:"savings_accounts"`
	Budgets         Budgets          `yaml:"budgets"`
	Retention       Retention        `yaml:"retention"`

	RefreshInterval time.Duration  `yaml:"-"`
	Location        *time.Location `yaml:"-"`
	Key             string         `yaml:"-"`
}

func Load(path string, allowAnyInterface bool) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve config path %s: %w", path, err)
	}
	configDir := filepath.Dir(absPath)

	if !filepath.IsAbs(cfg.KeyFile) {
		cfg.KeyFile = filepath.Join(configDir, cfg.KeyFile)
	}
	if !filepath.IsAbs(cfg.DBPath) {
		cfg.DBPath = filepath.Join(configDir, cfg.DBPath)
	}

	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}

	keyData, err := os.ReadFile(cfg.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("read key file %s: %w", cfg.KeyFile, err)
	}
	key := strings.TrimSpace(string(keyData))
	if key == "" {
		return nil, fmt.Errorf("key file %s is empty", cfg.KeyFile)
	}
	cfg.Key = key

	interval, err := time.ParseDuration(cfg.Refresh)
	if err != nil {
		return nil, fmt.Errorf("invalid refresh duration %q: %w", cfg.Refresh, err)
	}
	if interval <= 0 {
		return nil, fmt.Errorf("refresh duration must be positive, got %q", cfg.Refresh)
	}
	cfg.RefreshInterval = interval

	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", cfg.Timezone, err)
	}
	cfg.Location = loc

	if len(cfg.SavingsAccounts) == 0 {
		return nil, fmt.Errorf("savings_accounts must not be empty")
	}

	host, _, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %q: %w", cfg.Listen, err)
	}
	if (host == "0.0.0.0" || host == "") && !allowAnyInterface {
		return nil, fmt.Errorf("listen %q binds all interfaces; pass --allow-any-interface to override", cfg.Listen)
	}

	for _, sa := range cfg.SavingsAccounts {
		if sa.ID == 0 {
			return nil, fmt.Errorf("savings account %q has no id", sa.Label)
		}
	}

	return &cfg, nil
}

func (c *Config) Savings(id int64) (SavingsAccount, bool) {
	for _, sa := range c.SavingsAccounts {
		if sa.ID == id {
			return sa, true
		}
	}
	return SavingsAccount{}, false
}
