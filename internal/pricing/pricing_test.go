package pricing

import (
	"testing"

	"gold-tradein/internal/models"
)

func TestRoundCents(t *testing.T) {
	cases := []struct {
		in, want float64
	}{
		{3.14159, 3.14},
		{3.149, 3.15},
		{-3.146, -3.15},
		{0, 0},
		{12.3456, 12.35},
		{100, 100},
	}
	for _, c := range cases {
		if got := RoundCents(c.in); got != c.want {
			t.Errorf("RoundCents(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestQuote_Accepted(t *testing.T) {
	tr := models.TradeIn{OldWeight: 10, OldPurity: 1.0, LossRate: 0.0, NewWeight: 10}
	p := models.Price{RecyclePricePerGram: 500, NewGoldPricePerGram: 600, LaborFeePerGram: 20}
	q := Quote(tr, p)
	// 旧金折价 = 10*1*1*500 = 5000
	// 新金金价 = 10*600 = 6000
	// 工费     = 10*20 = 200
	// 应补差价 = 6000 + 200 - 5000 = 1200
	want := models.Quote{OldDiscount: 5000, NewGoldPrice: 6000, LaborFee: 200, Payable: 1200}
	if q != want {
		t.Fatalf("quote mismatch:\n got  %+v\n want %+v", q, want)
	}
}

func TestQuote_Refund(t *testing.T) {
	// Large old gold, tiny new purchase -> payable is negative (store refunds).
	tr := models.TradeIn{OldWeight: 20, OldPurity: 1.0, LossRate: 0.0, NewWeight: 1}
	p := models.Price{RecyclePricePerGram: 500, NewGoldPricePerGram: 600, LaborFeePerGram: 20}
	q := Quote(tr, p)
	// 旧金折价 = 10000, 新金 = 600, 工费 = 20 -> payable = 620 - 10000 = -9380
	if q.Payable >= 0 {
		t.Fatalf("expected negative payable, got %v", q.Payable)
	}
	if q.OldDiscount != 10000 || q.NewGoldPrice != 600 || q.LaborFee != 20 {
		t.Fatalf("components mismatch: %+v", q)
	}
	if q.Payable != -9380 {
		t.Fatalf("expected payable -9380, got %v", q.Payable)
	}
}

func TestQuote_RoundingWiredThrough(t *testing.T) {
	tr := models.TradeIn{OldWeight: 10, OldPurity: 0.999, LossRate: 0.05, NewWeight: 12}
	p := models.Price{RecyclePricePerGram: 550, NewGoldPricePerGram: 680, LaborFeePerGram: 30}
	q := Quote(tr, p)
	wantOld := RoundCents(10 * 0.999 * 0.95 * 550)
	if q.OldDiscount != wantOld {
		t.Fatalf("old discount: got %v want %v", q.OldDiscount, wantOld)
	}
	wantNew := RoundCents(12 * 680)
	if q.NewGoldPrice != wantNew {
		t.Fatalf("new gold: got %v want %v", q.NewGoldPrice, wantNew)
	}
	// payable must equal round(round(new)+round(labor)-round(old)) for display consistency.
	wantPayable := RoundCents(wantNew + RoundCents(12*30) - wantOld)
	if q.Payable != wantPayable {
		t.Fatalf("payable: got %v want %v", q.Payable, wantPayable)
	}
}
