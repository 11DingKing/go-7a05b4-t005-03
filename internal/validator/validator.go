package validator

import (
	"fmt"
	"time"

	"gold-tradein/internal/config"
	"gold-tradein/internal/models"
)

// Result is the outcome of validating one trade-in.
type Result struct {
	Status models.Status
	Reason string
	Price  models.Price   // populated when accepted
	Trade  models.TradeIn // normalized (default loss rate applied)
}

// Validator applies business rules to trade-ins against a price table.
type Validator struct {
	cfg    config.Config
	prices map[string]models.Price
}

// New constructs a Validator.
func New(cfg config.Config, prices map[string]models.Price) *Validator {
	return &Validator{cfg: cfg, prices: prices}
}

// Validate evaluates a single trade-in. Data/price problems yield StatusSkipped
// (recoverable, non-zero exit). Policy problems yield StatusRejected
// (intercepted, not recorded, not an error). Otherwise StatusAccepted.
//
// Evaluation order:
//  1. field sanity         -> skipped (data incomplete)
//  2. price lookup         -> skipped (posted price missing)
//  3. lock-price window    -> skipped (price locked / expired)
//  4. purity threshold     -> rejected (policy)
//  5. weight compensation  -> rejected (policy)
//  6. accepted
func (v *Validator) Validate(t models.TradeIn) Result {
	// Normalize the loss rate using the configured default.
	if t.LossRate < 0 {
		t.LossRate = v.cfg.DefaultLossRate
	}

	// 1. Field sanity.
	if t.TxnID == "" {
		return skip("", "txn_id is empty")
	}
	pfx := prefix(t)
	if t.StoreID == "" {
		return skip(pfx, "store_id is empty")
	}
	if t.OldWeight <= 0 {
		return skip(pfx, fmt.Sprintf("old_weight must be > 0, got %v", t.OldWeight))
	}
	if t.NewWeight <= 0 {
		return skip(pfx, fmt.Sprintf("new_weight must be > 0, got %v", t.NewWeight))
	}
	if t.OldPurity < 0 || t.OldPurity > 1 {
		return skip(pfx, fmt.Sprintf("old_purity must be in [0,1], got %v", t.OldPurity))
	}
	if t.LossRate < 0 || t.LossRate > 1 {
		return skip(pfx, fmt.Sprintf("loss_rate must be in [0,1], got %v", t.LossRate))
	}
	if t.TxnTime.IsZero() {
		return skip(pfx, "txn_time is missing")
	}

	// 2. Posted price lookup.
	date := t.TxnTime.Format("2006-01-02")
	price, ok := v.prices[models.PriceKey(t.StoreID, date)]
	if !ok {
		return skip(pfx, fmt.Sprintf("posted price missing for store %s on %s", t.StoreID, date))
	}

	// 3. Lock-price window.
	if !inLockWindow(t.TxnTime, price.LockStart, price.LockEnd) {
		return skip(pfx, fmt.Sprintf("txn at %s outside lock window %s-%s",
			t.TxnTime.Format("15:04"), price.LockStart, price.LockEnd))
	}

	// 4. Purity threshold (policy rejection).
	if t.OldPurity < v.cfg.PurityMin {
		return reject(pfx, fmt.Sprintf("purity %.4f below threshold %.4f", t.OldPurity, v.cfg.PurityMin))
	}

	// 5. Weight compensation cap (policy rejection).
	cap := t.OldWeight * v.cfg.WeightCapRatio
	if t.NewWeight > cap {
		return reject(pfx, fmt.Sprintf("new_weight %.4f exceeds cap %.4f (old %.4f × ratio %.2f)",
			t.NewWeight, cap, t.OldWeight, v.cfg.WeightCapRatio))
	}

	return Result{Status: models.StatusAccepted, Price: price, Trade: t}
}

func skip(pfx, reason string) Result {
	return Result{Status: models.StatusSkipped, Reason: pfx + reason}
}

func reject(pfx, reason string) Result {
	return Result{Status: models.StatusRejected, Reason: pfx + reason}
}

func prefix(t models.TradeIn) string {
	if t.TxnID == "" {
		return ""
	}
	return fmt.Sprintf("[txn %s] ", t.TxnID)
}

// inLockWindow reports whether the transaction wall-clock falls within the
// daily lock-price window (inclusive, same-day, no cross-midnight support).
func inLockWindow(t models.Time, start, end string) bool {
	tMin := t.Hour()*60 + t.Minute()
	s, err := time.Parse("15:04", start)
	if err != nil {
		return false
	}
	e, err := time.Parse("15:04", end)
	if err != nil {
		return false
	}
	sMin := s.Hour()*60 + s.Minute()
	eMin := e.Hour()*60 + e.Minute()
	return tMin >= sMin && tMin <= eMin
}
