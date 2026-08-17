package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// Config holds the business thresholds applied to every trade-in.
type Config struct {
	// PurityMin is the minimum acceptable fineness. Trade-ins below it are
	// rejected by policy (intercepted, not recorded).
	PurityMin float64 `json:"purity_min"`
	// WeightCapRatio is the maximum allowed new-gold weight as a multiple of
	// the old-gold weight. new_weight > old_weight * ratio is rejected.
	WeightCapRatio float64 `json:"weight_cap_ratio"`
	// DefaultLossRate is applied when a trade-in omits its own loss rate.
	DefaultLossRate float64 `json:"default_loss_rate"`
}

// Defaults returns a Config with sane production defaults.
func Defaults() Config {
	return Config{
		PurityMin:       0.375,
		WeightCapRatio:  1.5,
		DefaultLossRate: 0.05,
	}
}

// Load reads a JSON config file, applying defaults for any missing fields.
// If path is empty, Defaults is returned without reading any file.
func Load(path string) (Config, error) {
	cfg := Defaults()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read config %q: %w", path, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate checks that config values are within sane bounds.
func (c Config) Validate() error {
	if c.PurityMin < 0 || c.PurityMin > 1 {
		return fmt.Errorf("purity_min must be in [0,1], got %v", c.PurityMin)
	}
	if c.WeightCapRatio <= 0 {
		return fmt.Errorf("weight_cap_ratio must be > 0, got %v", c.WeightCapRatio)
	}
	if c.DefaultLossRate < 0 || c.DefaultLossRate > 1 {
		return fmt.Errorf("default_loss_rate must be in [0,1], got %v", c.DefaultLossRate)
	}
	return nil
}
