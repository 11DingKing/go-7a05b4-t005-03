package validator

import (
	"testing"

	"gold-tradein/internal/config"
	"gold-tradein/internal/models"
)

func testPrice() models.Price {
	return models.Price{
		StoreID: "S001", PriceDate: "2026-08-17",
		RecyclePricePerGram: 500, NewGoldPricePerGram: 600, LaborFeePerGram: 20,
		LockStart: "09:00", LockEnd: "15:00",
	}
}

func newValidator(t *testing.T) *Validator {
	t.Helper()
	cfg := config.Config{PurityMin: 0.375, WeightCapRatio: 1.5, DefaultLossRate: 0.05}
	p := testPrice()
	prices := map[string]models.Price{models.PriceKey("S001", "2026-08-17"): p}
	return New(cfg, prices)
}

func mustTime(t *testing.T, s string) models.Time {
	t.Helper()
	tm, err := models.ParseTime(s)
	if err != nil {
		t.Fatalf("parse time %q: %v", s, err)
	}
	return tm
}

func TestValidate_Accepted(t *testing.T) {
	v := newValidator(t)
	tr := models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}
	r := v.Validate(tr)
	if r.Status != models.StatusAccepted {
		t.Fatalf("expected accepted, got %s: %s", r.Status, r.Reason)
	}
	if r.Price.RecyclePricePerGram != 500 {
		t.Fatalf("expected price attached, got %+v", r.Price)
	}
	if r.Trade.LossRate != 0.05 {
		t.Fatalf("loss rate not carried, got %v", r.Trade.LossRate)
	}
}

func TestValidate_DefaultLossRate(t *testing.T) {
	v := newValidator(t)
	tr := models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: -1, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}
	r := v.Validate(tr)
	if r.Status != models.StatusAccepted {
		t.Fatalf("expected accepted, got %s: %s", r.Status, r.Reason)
	}
	if r.Trade.LossRate != 0.05 {
		t.Fatalf("expected default loss rate 0.05, got %v", r.Trade.LossRate)
	}
}

func TestValidate_PurityBelowThreshold(t *testing.T) {
	v := newValidator(t)
	tr := models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.30, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}
	r := v.Validate(tr)
	if r.Status != models.StatusRejected {
		t.Fatalf("expected rejected, got %s: %s", r.Status, r.Reason)
	}
}

func TestValidate_WeightExceedsCap(t *testing.T) {
	v := newValidator(t)
	// old 10, cap ratio 1.5 -> cap 15; new 16 exceeds.
	tr := models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 16, TxnTime: mustTime(t, "2026-08-17 12:00")}
	r := v.Validate(tr)
	if r.Status != models.StatusRejected {
		t.Fatalf("expected rejected, got %s: %s", r.Status, r.Reason)
	}
}

func TestValidate_PriceMissing(t *testing.T) {
	v := newValidator(t)
	tr := models.TradeIn{StoreID: "S002", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}
	r := v.Validate(tr)
	if r.Status != models.StatusSkipped {
		t.Fatalf("expected skipped, got %s: %s", r.Status, r.Reason)
	}
}

func TestValidate_LockExpired(t *testing.T) {
	v := newValidator(t)
	tr := models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 16:00")}
	r := v.Validate(tr)
	if r.Status != models.StatusSkipped {
		t.Fatalf("expected skipped, got %s: %s", r.Status, r.Reason)
	}
}

func TestValidate_LockBoundaryInclusive(t *testing.T) {
	v := newValidator(t)
	for _, tm := range []string{"2026-08-17 09:00", "2026-08-17 15:00"} {
		tr := models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, tm)}
		if r := v.Validate(tr); r.Status != models.StatusAccepted {
			t.Fatalf("expected accepted at boundary %s, got %s: %s", tm, r.Status, r.Reason)
		}
	}
}

func TestValidate_MissingFields(t *testing.T) {
	v := newValidator(t)
	cases := []struct {
		name string
		tr   models.TradeIn
	}{
		{"empty txn_id", models.TradeIn{StoreID: "S001", TxnID: "", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}},
		{"zero old_weight", models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 0, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}},
		{"negative new_weight", models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: -1, TxnTime: mustTime(t, "2026-08-17 12:00")}},
		{"purity out of range", models.TradeIn{StoreID: "S001", TxnID: "T1", OldWeight: 10, OldPurity: 1.5, LossRate: 0.05, NewWeight: 12, TxnTime: mustTime(t, "2026-08-17 12:00")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := v.Validate(c.tr)
			if r.Status != models.StatusSkipped {
				t.Fatalf("expected skipped, got %s: %s", r.Status, r.Reason)
			}
		})
	}
}
