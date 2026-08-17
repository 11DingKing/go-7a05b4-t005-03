package report

import (
	"bytes"
	"testing"

	"gold-tradein/internal/models"
)

func sampleReport() *models.BatchReport {
	return &models.BatchReport{
		BatchID: "abc12345",
		Stores: []models.StoreReport{{
			StoreID:   "S001",
			PriceDate: "2026-08-17",
			Summary:   models.Summary{Total: 2, Accepted: 1, Rejected: 1, Skipped: 0, TotalPayable: 1200, TotalOldDiscount: 5000},
			Items: []models.Item{
				{TxnID: "T1", StoreID: "S001", Status: models.StatusAccepted, Quote: models.Quote{OldDiscount: 5000, NewGoldPrice: 6000, LaborFee: 200, Payable: 1200}},
				{TxnID: "T2", StoreID: "S001", Status: models.StatusRejected, Reason: "purity below threshold"},
			},
		}},
	}
}

func TestJSON_Deterministic(t *testing.T) {
	r := sampleReport()
	var b1, b2 bytes.Buffer
	if err := JSON(&b1, r); err != nil {
		t.Fatal(err)
	}
	if err := JSON(&b2, r); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1.Bytes(), b2.Bytes()) {
		t.Fatalf("JSON output not deterministic\n--- first ---\n%s\n--- second ---\n%s", b1.String(), b2.String())
	}
	// json.MarshalIndent uses ": " after keys.
	if !bytes.Contains(b1.Bytes(), []byte(`"batch_id": "abc12345"`)) {
		t.Fatalf("JSON missing batch_id\n%s", b1.String())
	}
	if !bytes.Contains(b1.Bytes(), []byte(`"total_payable": 1200`)) {
		t.Fatalf("JSON missing total_payable\n%s", b1.String())
	}
}

func TestText_NonEmptyAndContainsStore(t *testing.T) {
	r := sampleReport()
	var b bytes.Buffer
	if err := Text(&b, r); err != nil {
		t.Fatal(err)
	}
	if b.Len() == 0 {
		t.Fatal("empty text output")
	}
	if !bytes.Contains(b.Bytes(), []byte("S001")) {
		t.Fatal("text output missing store id")
	}
	if !bytes.Contains(b.Bytes(), []byte("已报价")) {
		t.Fatal("text output missing accepted label")
	}
}

func TestParseFormat(t *testing.T) {
	cases := []struct {
		in   string
		want Format
		err  bool
	}{
		{"text", FormatText, false},
		{"", FormatText, false},
		{"json", FormatJSON, false},
		{"xml", "", true},
	}
	for _, c := range cases {
		got, err := ParseFormat(c.in)
		if c.err {
			if err == nil {
				t.Fatalf("ParseFormat(%q): expected error", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseFormat(%q): unexpected error %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("ParseFormat(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestHasErrors(t *testing.T) {
	r := sampleReport()
	if r.HasErrors() {
		t.Fatal("expected no errors for a clean batch")
	}
	r.Stores[0].Summary.Skipped = 1
	if !r.HasErrors() {
		t.Fatal("expected errors after adding a skipped item")
	}
}
