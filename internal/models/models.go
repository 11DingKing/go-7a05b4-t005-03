package models

import (
	"fmt"
	"time"
)

// Status is the processing outcome of a single trade-in.
type Status string

const (
	// StatusAccepted means the trade-in was quoted and recorded to the ledger.
	StatusAccepted Status = "accepted"
	// StatusRejected means the trade-in failed a business-policy rule
	// (purity below threshold or new-gold weight over the compensation cap).
	// It is intercepted and never enters the ledger, but is not a data error.
	StatusRejected Status = "rejected"
	// StatusSkipped means the trade-in had incomplete data, a missing posted
	// price, or was processed outside the daily lock-price window. These are
	// recoverable errors: the clerk fixes the source data and re-runs.
	StatusSkipped Status = "skipped"
)

// IsTerminal reports whether the status is a final outcome.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusAccepted, StatusRejected, StatusSkipped:
		return true
	}
	return false
}

// Records reports whether transactions with this status are written to the ledger.
func (s Status) Records() bool {
	return s == StatusAccepted
}

// PriceKey returns the deterministic map key for a store/day price entry.
func PriceKey(storeID, date string) string {
	return storeID + "|" + date
}

// TradeIn is a raw trade-in record exported by a store for the day.
type TradeIn struct {
	StoreID   string  `json:"store_id"`
	TxnID     string  `json:"txn_id"`
	Customer  string  `json:"customer"`
	OldWeight float64 `json:"old_weight"` // grams of old gold
	OldPurity float64 `json:"old_purity"` // fineness, 0..1
	LossRate  float64 `json:"loss_rate"`  // loss/wastage rate, 0..1 (sentinel -1 = use config default)
	NewWeight float64 `json:"new_weight"` // grams of new gold
	TxnTime   Time    `json:"txn_time"`
}

// Price is the daily posted price for a single store.
type Price struct {
	StoreID             string  `json:"store_id"`
	PriceDate           string  `json:"price_date"` // YYYY-MM-DD
	RecyclePricePerGram float64 `json:"recycle_price_per_gram"`
	NewGoldPricePerGram float64 `json:"new_gold_price_per_gram"`
	LaborFeePerGram     float64 `json:"labor_fee_per_gram"`
	LockStart           string  `json:"lock_start"` // HH:MM
	LockEnd             string  `json:"lock_end"`   // HH:MM
}

// Quote is the computed monetary quote for an accepted trade-in.
type Quote struct {
	OldDiscount  float64 `json:"old_discount"`   // 旧金折价
	NewGoldPrice float64 `json:"new_gold_price"` // 新金金价 (total)
	LaborFee     float64 `json:"labor_fee"`      // 工费
	Payable      float64 `json:"payable"`        // 应补差价 (>0 customer pays, <0 refund)
}

// Item is the per-transaction result included in a store report.
type Item struct {
	TxnID   string `json:"txn_id"`
	StoreID string `json:"store_id"`
	Status  Status `json:"status"`
	Quote   Quote  `json:"quote"`
	Reason  string `json:"reason"`
}

// Summary aggregates the results for one store.
type Summary struct {
	Total            int     `json:"total"`
	Accepted         int     `json:"accepted"`
	Rejected         int     `json:"rejected"`
	Skipped          int     `json:"skipped"`
	TotalPayable     float64 `json:"total_payable"`
	TotalOldDiscount float64 `json:"total_old_discount"`
}

// StoreReport is the report for a single store.
type StoreReport struct {
	StoreID   string  `json:"store_id"`
	PriceDate string  `json:"price_date"`
	Summary   Summary `json:"summary"`
	Items     []Item  `json:"items"`
}

// BatchReport is the full report for a processed batch.
type BatchReport struct {
	BatchID string        `json:"batch_id"`
	Stores  []StoreReport `json:"stores"`
}

// HasErrors reports whether any transaction was skipped due to a recoverable
// data/price error, which requires a non-zero exit code.
func (b *BatchReport) HasErrors() bool {
	for _, s := range b.Stores {
		if s.Summary.Skipped > 0 {
			return true
		}
	}
	return false
}

// SkippedCount returns the total number of skipped transactions across stores.
func (b *BatchReport) SkippedCount() int {
	n := 0
	for _, s := range b.Stores {
		n += s.Summary.Skipped
	}
	return n
}

// Time wraps time.Time so the JSON encoding of a trade-in is stable regardless
// of the host timezone. It serializes as the wall-clock "2006-01-02 15:04".
type Time struct {
	t time.Time
}

// MarshalJSON implements json.Marshaler.
func (tm Time) MarshalJSON() ([]byte, error) {
	return []byte(`"` + tm.t.Format("2006-01-02 15:04") + `"`), nil
}

// String returns the wall-clock representation.
func (tm Time) String() string {
	return tm.t.Format("2006-01-02 15:04")
}

// Format forwards to the wrapped time.
func (tm Time) Format(layout string) string {
	return tm.t.Format(layout)
}

// Hour returns the hour of day.
func (tm Time) Hour() int { return tm.t.Hour() }

// Minute returns the minute of hour.
func (tm Time) Minute() int { return tm.t.Minute() }

// IsZero reports whether the time is the zero value.
func (tm Time) IsZero() bool { return tm.t.IsZero() }

// FromTime constructs a Time from a time.Time.
func FromTime(t time.Time) Time { return Time{t: t} }

// ParseTime parses a wall-clock string in the local location.
func ParseTime(value string) (Time, error) {
	t, err := time.ParseInLocation("2006-01-02 15:04", value, time.Local)
	if err != nil {
		return Time{}, fmt.Errorf("parse time %q: %w", value, err)
	}
	return Time{t: t}, nil
}
