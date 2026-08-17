package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_DefaultsWhenNoPath(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	d := Defaults()
	if cfg != d {
		t.Fatalf("expected defaults, got %+v", cfg)
	}
	if cfg.PurityMin != 0.375 || cfg.WeightCapRatio != 1.5 || cfg.DefaultLossRate != 0.05 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoad_ValidFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"purity_min":0.5,"weight_cap_ratio":1.2,"default_loss_rate":0.03}`), 0o644)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PurityMin != 0.5 || cfg.WeightCapRatio != 1.2 || cfg.DefaultLossRate != 0.03 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoad_PartialFileKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"purity_min":0.9}`), 0o644)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PurityMin != 0.9 {
		t.Fatalf("expected purity_min 0.9, got %v", cfg.PurityMin)
	}
	if cfg.WeightCapRatio != 1.5 {
		t.Fatalf("expected default weight_cap_ratio 1.5, got %v", cfg.WeightCapRatio)
	}
}

func TestLoad_InvalidValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"purity_min":2}`), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for purity_min > 1, got nil")
	}
}

func TestValidate_OutOfRange(t *testing.T) {
	cases := []Config{
		{PurityMin: -0.1, WeightCapRatio: 1, DefaultLossRate: 0.05},
		{PurityMin: 0.5, WeightCapRatio: 0, DefaultLossRate: 0.05},
		{PurityMin: 0.5, WeightCapRatio: 1, DefaultLossRate: 1.5},
	}
	for i, c := range cases {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: expected error, got nil for %+v", i, c)
		}
	}
}
