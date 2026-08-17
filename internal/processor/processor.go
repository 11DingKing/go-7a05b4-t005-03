package processor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"gold-tradein/internal/config"
	"gold-tradein/internal/ledger"
	"gold-tradein/internal/models"
	"gold-tradein/internal/pricing"
	"gold-tradein/internal/validator"
)

// Processor ties together validation, pricing and idempotent ledger recording
// into a single batch pass that produces a deterministic report.
type Processor struct {
	cfg    config.Config
	prices map[string]models.Price
	ledger *ledger.Ledger
}

// New constructs a Processor. A nil ledger means quote-only mode: accepted
// trade-ins are quoted but not persisted.
func New(cfg config.Config, prices map[string]models.Price, led *ledger.Ledger) *Processor {
	return &Processor{cfg: cfg, prices: prices, ledger: led}
}

// Process evaluates a batch of trade-ins and returns a deterministic report.
// Accepted transactions are recorded to the ledger idempotently. The report
// content depends only on the input trades, so re-running the same batch yields
// byte-identical output while already-recorded transactions are not recounted.
// If ctx is cancelled, processing stops and ctx.Err() is returned.
func (p *Processor) Process(ctx context.Context, trades []models.TradeIn) (*models.BatchReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	batchID := computeBatchID(trades)
	v := validator.New(p.cfg, p.prices)

	byStore := make(map[string][]models.Item)
	storeDate := make(map[string]string)
	var storeOrder []string
	seen := make(map[string]bool)

	for _, t := range trades {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if t.StoreID != "" {
			if _, ok := storeDate[t.StoreID]; !ok {
				storeDate[t.StoreID] = t.TxnTime.Format("2006-01-02")
			}
		}
		item := p.processOne(v, t, batchID, seen)
		if _, ok := byStore[item.StoreID]; !ok {
			storeOrder = append(storeOrder, item.StoreID)
		}
		byStore[item.StoreID] = append(byStore[item.StoreID], item)
	}

	stores := make([]models.StoreReport, 0, len(storeOrder))
	for _, sid := range storeOrder {
		items := byStore[sid]
		stores = append(stores, models.StoreReport{
			StoreID:   sid,
			PriceDate: storeDate[sid],
			Summary:   summarize(items),
			Items:     items,
		})
	}
	return &models.BatchReport{BatchID: batchID, Stores: stores}, nil
}

func (p *Processor) processOne(v *validator.Validator, t models.TradeIn, batchID string, seen map[string]bool) models.Item {
	if t.TxnID != "" && seen[t.TxnID] {
		return models.Item{
			TxnID:   t.TxnID,
			StoreID: t.StoreID,
			Status:  models.StatusSkipped,
			Reason:  fmt.Sprintf("duplicate txn_id %s within batch", t.TxnID),
		}
	}
	seen[t.StoreID] = true

	res := v.Validate(t)
	item := models.Item{TxnID: t.TxnID, StoreID: t.StoreID, Status: res.Status, Reason: res.Reason}
	if res.Status != models.StatusAccepted {
		return item
	}

	item.Quote = pricing.Quote(res.Trade, res.Price)
	if p.ledger == nil {
		return item
	}
	if _, err := p.ledger.Record(ledger.FromItem(item, batchID)); err != nil {
		item.Status = models.StatusSkipped
		item.Reason = fmt.Sprintf("ledger record failed: %v", err)
		item.Quote = models.Quote{}
	}
	return item
}

func summarize(items []models.Item) models.Summary {
	var s models.Summary
	s.Total = len(items)
	for _, it := range items {
		switch it.Status {
		case models.StatusAccepted:
			s.Accepted++
			s.TotalPayable += it.Quote.Payable
			s.TotalOldDiscount += it.Quote.OldDiscount
		case models.StatusRejected:
			s.Rejected++
		case models.StatusSkipped:
			s.Skipped++
		}
	}
	s.TotalPayable = pricing.RoundCents(s.TotalPayable)
	s.TotalOldDiscount = pricing.RoundCents(s.TotalOldDiscount)
	return s
}

// computeBatchID returns a short deterministic hash of the batch contents, so
// the same input always maps to the same batch id across runs.
func computeBatchID(trades []models.TradeIn) string {
	h := sha256.New()
	for _, t := range trades {
		fmt.Fprintf(h, "%s|%s|%s|%v|%v|%v|%v|%s\n",
			t.StoreID, t.TxnID, t.Customer, t.OldWeight, t.OldPurity, t.LossRate, t.NewWeight,
			t.TxnTime.Format("2006-01-02 15:04"))
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:8])
}
