package pricing

import (
	"math"

	"gold-tradein/internal/models"
)

// RoundCents rounds a monetary value to two decimal places, rounding half
// away from zero. All displayed and summed monetary values pass through it so
// the batch output is stable across repeated runs.
func RoundCents(v float64) float64 {
	return math.Round(v*100) / 100
}

// Quote computes the monetary quote for an accepted trade-in against the daily
// posted price:
//
//	旧金折价 = old_weight × old_purity × (1 - loss_rate) × recycle_price_per_gram
//	新金金价 = new_weight × new_gold_price_per_gram
//	工费     = new_weight × labor_fee_per_gram
//	应补差价 = 新金金价 + 工费 - 旧金折价
//
// Each component is rounded to cents first, so the displayed figures add up to
// the payable amount after its own rounding. A negative payable means the old
// gold exceeds the new purchase and the store refunds the difference.
func Quote(t models.TradeIn, p models.Price) models.Quote {
	oldDiscount := RoundCents(t.OldWeight * t.OldPurity * (1 - t.LossRate) * p.RecyclePricePerGram)
	newGold := RoundCents(t.NewWeight * p.NewGoldPricePerGram)
	labor := RoundCents(t.NewWeight * p.LaborFeePerGram)
	payable := RoundCents(newGold + labor - oldDiscount)
	return models.Quote{
		OldDiscount:  oldDiscount,
		NewGoldPrice: newGold,
		LaborFee:     labor,
		Payable:      payable,
	}
}
