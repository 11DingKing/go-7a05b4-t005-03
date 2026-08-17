package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gold-tradein/internal/models"
)

// End-to-end checks of the documented handling of repeated 单据号 (txn_id)
// inside one batch. Only public behaviour is asserted: the CSV/JSON files handed
// to the CLI, the exit code, the printed report and the ledger file content.

const dupPrices = `{"prices":[
  {"store_id":"S001","price_date":"2026-08-17","recycle_price_per_gram":500,
   "new_gold_price_per_gram":600,"labor_fee_per_gram":20,
   "lock_start":"09:00","lock_end":"15:00"},
  {"store_id":"S002","price_date":"2026-08-17","recycle_price_per_gram":500,
   "new_gold_price_per_gram":600,"labor_fee_per_gram":20,
   "lock_start":"09:00","lock_end":"15:00"}
]}`

const tradesHeader = "store_id,txn_id,customer,old_weight,old_purity,loss_rate,new_weight,txn_time"

func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

type ledgerFile struct {
	Entries []struct {
		TxnID   string  `json:"txn_id"`
		StoreID string  `json:"store_id"`
		Payable float64 `json:"payable"`
	} `json:"entries"`
}

// runQuoteBatch runs "quote --format json" with a ledger file and returns the exit
// code, the decoded report and the decoded ledger content.
func runQuoteBatch(t *testing.T, csv string) (int, models.BatchReport, ledgerFile, string) {
	t.Helper()
	dir := t.TempDir()
	input := writeFixture(t, dir, "trades.csv", csv)
	price := writeFixture(t, dir, "prices.json", dupPrices)
	ledgerPath := filepath.Join(dir, "ledger.json")
	var stdout, stderr bytes.Buffer
	code := run([]string{"quote", "--input", input, "--price", price,
		"--ledger", ledgerPath, "--format", "json"},
		strings.NewReader(""), &stdout, &stderr)
	var rep models.BatchReport
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("decode report: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
		}
	}
	var led ledgerFile
	if data, err := os.ReadFile(ledgerPath); err == nil {
		if err := json.Unmarshal(data, &led); err != nil {
			t.Fatalf("decode ledger: %v\n%s", err, data)
		}
	}
	return code, rep, led, stderr.String()
}

func statuses(rep models.BatchReport) []string {
	var out []string
	for _, s := range rep.Stores {
		for _, it := range s.Items {
			out = append(out, it.TxnID+"="+string(it.Status))
		}
	}
	return out
}

func ledgerTxns(led ledgerFile) []string {
	var out []string
	for _, e := range led.Entries {
		out = append(out, e.TxnID)
	}
	return out
}

// A 单据号 repeated inside the same batch is a data error: the repeat is
// skipped with a reason, the batch exits with code 2, the store totals count
// the transaction only once, and the ledger holds one entry per 单据号.
func TestQuoteRepeatedTxnIDIsSkippedAndCountedOnce(t *testing.T) {
	csv := tradesHeader + "\n" + strings.Join([]string{
		"S001,T001,张三,10.0,0.999,0.05,12.0,2026-08-17 10:00",
		"S001,T002,李四,8.0,0.999,0.05,9.0,2026-08-17 11:00",
		"S001,T001,张三,10.0,0.999,0.05,12.0,2026-08-17 12:00",
	}, "\n") + "\n"
	code, rep, led, stderr := runQuoteBatch(t, csv)
	got := statuses(rep)
	want := []string{"T001=accepted", "T002=accepted", "T001=skipped"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stderr: %s)", code, stderr)
	}
	sum := rep.Stores[0].Summary
	if sum.Total != 3 || sum.Accepted != 2 || sum.Skipped != 1 || sum.Rejected != 0 {
		t.Fatalf("summary = %+v, want total 3 / accepted 2 / skipped 1 / rejected 0", sum)
	}
	// T001: old 4745.25, new 7200, labor 240 -> payable 2694.75
	// T002: old 3796.20, new 5400, labor 180 -> payable 1783.80
	if sum.TotalPayable != 4478.55 || sum.TotalOldDiscount != 8541.45 {
		t.Fatalf("totals = payable %v / old_discount %v, want 4478.55 / 8541.45 (the repeat must not be added twice)",
			sum.TotalPayable, sum.TotalOldDiscount)
	}
	if strings.Join(ledgerTxns(led), ",") != "T001,T002" {
		t.Fatalf("ledger entries = %v, want [T001 T002]", ledgerTxns(led))
	}
}

// The repeat must carry a per-transaction reason and must not be quoted.
func TestQuoteRepeatedTxnIDCarriesReasonAndNoQuote(t *testing.T) {
	csv := tradesHeader + "\n" + strings.Join([]string{
		"S001,T001,张三,10.0,0.999,0.05,12.0,2026-08-17 10:00",
		"S001,T001,张三,10.0,0.999,0.05,12.0,2026-08-17 12:00",
	}, "\n") + "\n"
	_, rep, _, _ := runQuoteBatch(t, csv)
	items := rep.Stores[0].Items
	if len(items) != 2 {
		t.Fatalf("expected 2 reported transactions, got %d (%+v)", len(items), items)
	}
	if items[1].Status != models.StatusSkipped {
		t.Fatalf("second occurrence of T001: status = %s, want skipped", items[1].Status)
	}
	if items[1].Reason == "" {
		t.Fatal("second occurrence of T001: expected a reason naming the repeated 单据号, got empty")
	}
	if items[1].Quote != (models.Quote{}) {
		t.Fatalf("second occurrence of T001 must not be quoted, got %+v", items[1].Quote)
	}
}

// A 单据号 is unique batch-wide, so a repeat is still a data error when the two
// rows belong to different stores.
func TestQuoteRepeatedTxnIDAcrossStoresIsSkipped(t *testing.T) {
	csv := tradesHeader + "\n" + strings.Join([]string{
		"S001,T001,张三,10.0,0.999,0.05,12.0,2026-08-17 10:00",
		"S002,T001,李四,10.0,0.999,0.05,12.0,2026-08-17 11:00",
	}, "\n") + "\n"
	code, rep, led, stderr := runQuoteBatch(t, csv)
	got := statuses(rep)
	want := []string{"T001=accepted", "T001=skipped"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stderr: %s)", code, stderr)
	}
	if strings.Join(ledgerTxns(led), ",") != "T001" {
		t.Fatalf("ledger entries = %v, want [T001]", ledgerTxns(led))
	}
}

// A batch with distinct 单据号 is unaffected: every row is quoted and recorded.
func TestQuoteDistinctTxnIDsAllAccepted(t *testing.T) {
	csv := tradesHeader + "\n" + strings.Join([]string{
		"S001,T001,张三,10.0,0.999,0.05,12.0,2026-08-17 10:00",
		"S001,T002,李四,8.0,0.999,0.05,9.0,2026-08-17 11:00",
		"S002,T003,王五,6.0,0.999,0.05,7.0,2026-08-17 12:00",
	}, "\n") + "\n"
	code, rep, led, stderr := runQuoteBatch(t, csv)
	got := statuses(rep)
	want := []string{"T001=accepted", "T002=accepted", "T003=accepted"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("statuses = %v, want %v", got, want)
	}
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr)
	}
	if strings.Join(ledgerTxns(led), ",") != "T001,T002,T003" {
		t.Fatalf("ledger entries = %v, want [T001 T002 T003]", ledgerTxns(led))
	}
}
