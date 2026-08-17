package processor

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"gold-tradein/internal/config"
	"gold-tradein/internal/ledger"
	"gold-tradein/internal/models"
	"gold-tradein/internal/report"
)

func testSetup() (config.Config, map[string]models.Price) {
	cfg := config.Config{PurityMin: 0.375, WeightCapRatio: 1.5, DefaultLossRate: 0.05}
	p := models.Price{
		StoreID: "S001", PriceDate: "2026-08-17",
		RecyclePricePerGram: 500, NewGoldPricePerGram: 600, LaborFeePerGram: 20,
		LockStart: "09:00", LockEnd: "15:00",
	}
	prices := map[string]models.Price{models.PriceKey("S001", "2026-08-17"): p}
	return cfg, prices
}

func mustTime(t *testing.T, s string) models.Time {
	t.Helper()
	tm, err := models.ParseTime(s)
	if err != nil {
		t.Fatalf("parse time %q: %v", s, err)
	}
	return tm
}

func TestProcess_NormalPath(t *testing.T) {
	cfg, prices := testSetup()
	proc := New(cfg, prices, nil)
	trades := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")},
		{StoreID: "S001", TxnID: "T2", OldWeight: 8, OldPurity: 0.30, LossRate: 0.0, NewWeight: 8, TxnTime: mustTime(t, "2026-08-17 12:00")},
	}
	rep, err := proc.Process(context.Background(), trades)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.HasErrors() {
		t.Fatalf("expected no recoverable errors, got %+v", rep.Stores[0].Summary)
	}
	s := rep.Stores[0].Summary
	if s.Accepted != 1 || s.Rejected != 1 || s.Skipped != 0 {
		t.Fatalf("expected 1 accepted/1 rejected/0 skipped, got %+v", s)
	}
	// accepted quote: old=5000, new=7200, labor=240 -> payable=2440
	if got := rep.Stores[0].Items[0].Quote.Payable; got != 2440 {
		t.Fatalf("expected payable 2440, got %v", got)
	}
}

func TestProcess_ErrorPath_SkippedPrice(t *testing.T) {
	cfg, prices := testSetup()
	proc := New(cfg, prices, nil)
	trades := []models.TradeIn{
		{StoreID: "S002", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")},
	}
	rep, err := proc.Process(context.Background(), trades)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !rep.HasErrors() {
		t.Fatal("expected recoverable errors (price missing)")
	}
	if rep.Stores[0].Summary.Skipped != 1 {
		t.Fatalf("expected 1 skipped, got %+v", rep.Stores[0].Summary)
	}
	if rep.Stores[0].Items[0].Status != models.StatusSkipped {
		t.Fatalf("expected skipped status, got %s", rep.Stores[0].Items[0].Status)
	}
}

func TestProcess_LedgerIdempotentAcrossRuns(t *testing.T) {
	cfg, prices := testSetup()
	path := filepath.Join(t.TempDir(), "ledger.json")
	trades := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 12:00")},
	}

	l1, _ := ledger.Open(path)
	p1 := New(cfg, prices, l1)
	r1, err := p1.Process(context.Background(), trades)
	if err != nil {
		t.Fatal(err)
	}
	if l1.Count() != 1 {
		t.Fatalf("expected 1 ledger entry after first run, got %d", l1.Count())
	}

	// Re-run the same batch against the same ledger file.
	l2, _ := ledger.Open(path)
	p2 := New(cfg, prices, l2)
	r2, err := p2.Process(context.Background(), trades)
	if err != nil {
		t.Fatal(err)
	}
	if l2.Count() != 1 {
		t.Fatalf("expected ledger to stay at 1 (no double-count), got %d", l2.Count())
	}
	// Report content must be identical across runs.
	if r1.BatchID != r2.BatchID {
		t.Fatalf("batch id differs: %s vs %s", r1.BatchID, r2.BatchID)
	}
	var b1, b2 bytes.Buffer
	if err := report.JSON(&b1, r1); err != nil {
		t.Fatal(err)
	}
	if err := report.JSON(&b2, r2); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1.Bytes(), b2.Bytes()) {
		t.Fatalf("report not identical across runs\n--- first ---\n%s\n--- second ---\n%s", b1.String(), b2.String())
	}
}

func TestProcess_DeterministicOutput(t *testing.T) {
	cfg, prices := testSetup()
	trades := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 12:00")},
		{StoreID: "S001", TxnID: "T2", OldWeight: 8, OldPurity: 0.999, LossRate: 0.05, NewWeight: 9, TxnTime: mustTime(t, "2026-08-17 11:00")},
	}
	p1 := New(cfg, prices, nil)
	p2 := New(cfg, prices, nil)
	r1, err := p1.Process(context.Background(), trades)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := p2.Process(context.Background(), trades)
	if err != nil {
		t.Fatal(err)
	}
	if r1.BatchID != r2.BatchID {
		t.Fatalf("batch id differs: %s vs %s", r1.BatchID, r2.BatchID)
	}
	var b1, b2 bytes.Buffer
	if err := report.JSON(&b1, r1); err != nil {
		t.Fatal(err)
	}
	if err := report.JSON(&b2, r2); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1.Bytes(), b2.Bytes()) {
		t.Fatalf("non-deterministic report\n--- first ---\n%s\n--- second ---\n%s", b1.String(), b2.String())
	}
}

func TestProcess_CancellationRespected(t *testing.T) {
	cfg, prices := testSetup()
	proc := New(cfg, prices, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before processing
	trades := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 12:00")},
	}
	if _, err := proc.Process(ctx, trades); err == nil {
		t.Fatal("expected cancellation error, got nil")
	}
}

func TestProcess_DuplicateTxnIDSkipped(t *testing.T) {
	cfg, prices := testSetup()
	proc := New(cfg, prices, nil)
	trades := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 12:00")},
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 12:00")},
	}
	rep, err := proc.Process(context.Background(), trades)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.HasErrors() {
		t.Fatal("expected recoverable error for duplicate txn_id")
	}
	if rep.Stores[0].Summary.Skipped != 1 {
		t.Fatalf("expected 1 skipped duplicate, got %+v", rep.Stores[0].Summary)
	}
}

func TestProcess_FailureRecovery_Rerun(t *testing.T) {
	cfg, prices := testSetup()
	path := filepath.Join(t.TempDir(), "ledger.json")
	l, _ := ledger.Open(path)

	// First run: txn outside the lock window -> skipped, nothing recorded.
	proc := New(cfg, prices, l)
	bad := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 16:30")},
	}
	r1, err := proc.Process(context.Background(), bad)
	if err != nil {
		t.Fatal(err)
	}
	if !r1.HasErrors() {
		t.Fatal("expected recoverable error on first run (lock expired)")
	}
	if l.Count() != 0 {
		t.Fatalf("expected nothing recorded after skipped run, got %d", l.Count())
	}

	// Clerk fixes the timestamp; re-running the same txn is accepted and recorded.
	good := []models.TradeIn{
		{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 12:00")},
	}
	r2, err := proc.Process(context.Background(), good)
	if err != nil {
		t.Fatal(err)
	}
	if r2.HasErrors() {
		t.Fatalf("expected clean run after fix, got %+v", r2.Stores[0].Summary)
	}
	if r2.Stores[0].Summary.Accepted != 1 {
		t.Fatalf("expected 1 accepted after fix, got %+v", r2.Stores[0].Summary)
	}
	if l.Count() != 1 {
		t.Fatalf("expected 1 recorded entry after recovery, got %d", l.Count())
	}
}

func TestProcess_MultiStoreGrouping(t *testing.T) {
	cfg, prices := testSetup()
	prices[models.PriceKey("S002", "2026-08-17")] = models.Price{
		StoreID: "S002", PriceDate: "2026-08-17",
		RecyclePricePerGram: 510, NewGoldPricePerGram: 610, LaborFeePerGram: 25,
		LockStart: "09:00", LockEnd: "15:00",
	}
	proc := New(cfg, prices, nil)
	trades := []models.TradeIn{
		{StoreID: "S002", TxnID: "T1", OldWeight: 5, OldPurity: 1.0, LossRate: 0.0, NewWeight: 5, TxnTime: mustTime(t, "2026-08-17 10:00")},
		{StoreID: "S001", TxnID: "T2", OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10, TxnTime: mustTime(t, "2026-08-17 10:00")},
	}
	rep, err := proc.Process(context.Background(), trades)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Stores) != 2 {
		t.Fatalf("expected 2 store sections, got %d", len(rep.Stores))
	}
	// Stores appear in first-seen order.
	if rep.Stores[0].StoreID != "S002" || rep.Stores[1].StoreID != "S001" {
		t.Fatalf("unexpected store order: %+v", rep.Stores)
	}
}
