package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gold-tradein/internal/models"
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseTrades_Valid(t *testing.T) {
	path := writeTemp(t, "trades.csv", strings.Join([]string{
		"store_id,txn_id,customer,old_weight,old_purity,loss_rate,new_weight,txn_time",
		"S001,T001,张三,12.5,0.999,0.05,15.0,2026-08-17 14:30",
		"S001,T002,李四,8.0,0.75,0.02,7.5,2026-08-17 10:00",
	}, "\n"))
	trades, err := ParseTrades(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(trades) != 2 {
		t.Fatalf("expected 2 trades, got %d", len(trades))
	}
	if trades[0].TxnID != "T001" || trades[0].OldWeight != 12.5 {
		t.Fatalf("unexpected trade[0]: %+v", trades[0])
	}
	if trades[0].LossRate != 0.05 {
		t.Fatalf("expected loss rate 0.05, got %v", trades[0].LossRate)
	}
	if trades[1].Customer != "李四" {
		t.Fatalf("expected customer 李四, got %q", trades[1].Customer)
	}
	if trades[1].TxnTime.Format("2006-01-02 15:04") != "2026-08-17 10:00" {
		t.Fatalf("unexpected txn time: %v", trades[1].TxnTime)
	}
}

func TestParseTrades_MissingLossRateSentinel(t *testing.T) {
	path := writeTemp(t, "trades.csv", strings.Join([]string{
		"store_id,txn_id,old_weight,old_purity,new_weight,txn_time",
		"S001,T001,10.0,0.999,12.0,2026-08-17 11:00",
	}, "\n"))
	trades, err := ParseTrades(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if trades[0].LossRate != -1 {
		t.Fatalf("expected sentinel -1 for missing loss_rate, got %v", trades[0].LossRate)
	}
	if trades[0].Customer != "" {
		t.Fatalf("expected empty customer, got %q", trades[0].Customer)
	}
}

func TestParseTrades_MalformedNumber(t *testing.T) {
	path := writeTemp(t, "trades.csv", strings.Join([]string{
		"store_id,txn_id,old_weight,old_purity,new_weight,txn_time",
		"S001,T001,abc,0.999,12.0,2026-08-17 11:00",
	}, "\n"))
	if _, err := ParseTrades(path); err == nil {
		t.Fatal("expected error for malformed number, got nil")
	}
}

func TestParseTrades_MissingRequiredColumn(t *testing.T) {
	path := writeTemp(t, "trades.csv", strings.Join([]string{
		"store_id,txn_id,old_weight,txn_time",
		"S001,T001,10.0,2026-08-17 11:00",
	}, "\n"))
	if _, err := ParseTrades(path); err == nil {
		t.Fatal("expected error for missing required column, got nil")
	}
}

func TestParseTrades_BadTime(t *testing.T) {
	path := writeTemp(t, "trades.csv", strings.Join([]string{
		"store_id,txn_id,old_weight,old_purity,new_weight,txn_time",
		"S001,T001,10.0,0.999,12.0,2026/08/17 11",
	}, "\n"))
	if _, err := ParseTrades(path); err == nil {
		t.Fatal("expected error for malformed txn_time, got nil")
	}
}

func TestParsePrices_Valid(t *testing.T) {
	path := writeTemp(t, "prices.json", `{"prices":[
		{"store_id":"S001","price_date":"2026-08-17","recycle_price_per_gram":550,"new_gold_price_per_gram":680,"labor_fee_per_gram":30,"lock_start":"09:00","lock_end":"15:00"},
		{"store_id":"S002","price_date":"2026-08-17","recycle_price_per_gram":560,"new_gold_price_per_gram":690,"labor_fee_per_gram":25,"lock_start":"09:00","lock_end":"15:00"}
	]}`)
	prices, err := ParsePrices(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prices) != 2 {
		t.Fatalf("expected 2 prices, got %d", len(prices))
	}
	p, ok := prices[models.PriceKey("S001", "2026-08-17")]
	if !ok {
		t.Fatal("expected price for S001/2026-08-17")
	}
	if p.RecyclePricePerGram != 550 || p.NewGoldPricePerGram != 680 {
		t.Fatalf("unexpected price: %+v", p)
	}
}

func TestParsePrices_InvalidLockTime(t *testing.T) {
	path := writeTemp(t, "prices.json", `{"prices":[
		{"store_id":"S001","price_date":"2026-08-17","recycle_price_per_gram":550,"new_gold_price_per_gram":680,"labor_fee_per_gram":30,"lock_start":"9am","lock_end":"15:00"}
	]}`)
	if _, err := ParsePrices(path); err == nil {
		t.Fatal("expected error for invalid lock time, got nil")
	}
}

func TestParsePrices_DuplicateEntry(t *testing.T) {
	path := writeTemp(t, "prices.json", `{"prices":[
		{"store_id":"S001","price_date":"2026-08-17","recycle_price_per_gram":550,"new_gold_price_per_gram":680,"labor_fee_per_gram":30,"lock_start":"09:00","lock_end":"15:00"},
		{"store_id":"S001","price_date":"2026-08-17","recycle_price_per_gram":555,"new_gold_price_per_gram":685,"labor_fee_per_gram":30,"lock_start":"09:00","lock_end":"15:00"}
	]}`)
	if _, err := ParsePrices(path); err == nil {
		t.Fatal("expected error for duplicate price entry, got nil")
	}
}
