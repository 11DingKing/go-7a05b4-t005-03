package parser

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"gold-tradein/internal/models"
)

// ParseTrades reads trade-in details from a CSV file path.
func ParseTrades(path string) ([]models.TradeIn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open trades %q: %w", path, err)
	}
	defer f.Close()
	return ParseTradesFrom(f)
}

// ParseTradesFrom reads trade-in details from a CSV reader.
// The first row is a header. Recognized columns:
//
//	store_id, txn_id, customer, old_weight, old_purity, loss_rate, new_weight, txn_time
//
// customer and loss_rate are optional; a missing loss_rate yields the sentinel
// -1 which the validator replaces with the configured default.
func ParseTradesFrom(r io.Reader) ([]models.TradeIn, error) {
	rd := csv.NewReader(r)
	rd.TrimLeadingSpace = true
	rd.FieldsPerRecord = -1
	rows, err := rd.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read csv: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty trades input")
	}
	idx, err := mapHeader(rows[0])
	if err != nil {
		return nil, err
	}
	trades := make([]models.TradeIn, 0, len(rows)-1)
	for i, row := range rows[1:] {
		t, err := parseRow(row, idx, i+2)
		if err != nil {
			return nil, err
		}
		trades = append(trades, t)
	}
	return trades, nil
}

func mapHeader(header []string) (map[string]int, error) {
	idx := make(map[string]int, len(header))
	for i, h := range header {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	required := []string{"store_id", "txn_id", "old_weight", "old_purity", "new_weight", "txn_time"}
	for _, k := range required {
		if _, ok := idx[k]; !ok {
			return nil, fmt.Errorf("missing required column %q", k)
		}
	}
	if _, ok := idx["customer"]; !ok {
		idx["customer"] = -1
	}
	if _, ok := idx["loss_rate"]; !ok {
		idx["loss_rate"] = -1
	}
	return idx, nil
}

func parseRow(row []string, idx map[string]int, lineNo int) (models.TradeIn, error) {
	get := func(key string) string {
		i, ok := idx[key]
		if !ok || i < 0 || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	var t models.TradeIn
	t.StoreID = get("store_id")
	t.TxnID = get("txn_id")
	t.Customer = get("customer")

	var err error
	if t.OldWeight, err = parseFloat(get("old_weight"), "old_weight"); err != nil {
		return t, fmt.Errorf("line %d: %w", lineNo, err)
	}
	if t.OldPurity, err = parseFloat(get("old_purity"), "old_purity"); err != nil {
		return t, fmt.Errorf("line %d: %w", lineNo, err)
	}
	lr := get("loss_rate")
	if lr == "" {
		t.LossRate = -1 // sentinel: validator applies the configured default
	} else if t.LossRate, err = parseFloat(lr, "loss_rate"); err != nil {
		return t, fmt.Errorf("line %d: %w", lineNo, err)
	}
	if t.NewWeight, err = parseFloat(get("new_weight"), "new_weight"); err != nil {
		return t, fmt.Errorf("line %d: %w", lineNo, err)
	}
	tm, err := models.ParseTime(get("txn_time"))
	if err != nil {
		return t, fmt.Errorf("line %d: %w", lineNo, err)
	}
	t.TxnTime = tm
	return t, nil
}

func parseFloat(s, name string) (float64, error) {
	if s == "" {
		return 0, fmt.Errorf("%s is empty", name)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", name, s, err)
	}
	return v, nil
}

type priceFile struct {
	Prices []models.Price `json:"prices"`
}

// ParsePrices reads posted prices from a JSON file path.
func ParsePrices(path string) (map[string]models.Price, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open prices %q: %w", path, err)
	}
	defer f.Close()
	return ParsePricesFrom(f)
}

// ParsePricesFrom reads posted prices from a JSON reader.
func ParsePricesFrom(r io.Reader) (map[string]models.Price, error) {
	var pf priceFile
	dec := json.NewDecoder(r)
	if err := dec.Decode(&pf); err != nil {
		return nil, fmt.Errorf("parse prices json: %w", err)
	}
	m := make(map[string]models.Price, len(pf.Prices))
	for _, p := range pf.Prices {
		if err := validatePrice(p); err != nil {
			return nil, err
		}
		key := models.PriceKey(p.StoreID, p.PriceDate)
		if _, exists := m[key]; exists {
			return nil, fmt.Errorf("duplicate price entry for %s", key)
		}
		m[key] = p
	}
	return m, nil
}

func validatePrice(p models.Price) error {
	if p.StoreID == "" || p.PriceDate == "" {
		return fmt.Errorf("price entry missing store_id or price_date")
	}
	if p.RecyclePricePerGram <= 0 || p.NewGoldPricePerGram <= 0 || p.LaborFeePerGram < 0 {
		return fmt.Errorf("price entry %s has invalid rates", models.PriceKey(p.StoreID, p.PriceDate))
	}
	if _, err := time.Parse("15:04", p.LockStart); err != nil {
		return fmt.Errorf("price entry %s invalid lock_start %q: %w", models.PriceKey(p.StoreID, p.PriceDate), p.LockStart, err)
	}
	if _, err := time.Parse("15:04", p.LockEnd); err != nil {
		return fmt.Errorf("price entry %s invalid lock_end %q: %w", models.PriceKey(p.StoreID, p.PriceDate), p.LockEnd, err)
	}
	return nil
}
