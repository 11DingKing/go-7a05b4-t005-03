package report

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"gold-tradein/internal/models"
)

// Format selects how a report is rendered.
type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// ParseFormat parses a format string. An empty string defaults to text.
func ParseFormat(s string) (Format, error) {
	switch s {
	case "text", "":
		return FormatText, nil
	case "json":
		return FormatJSON, nil
	}
	return "", fmt.Errorf("unknown format %q (want text|json)", s)
}

// Render writes the report in the given format.
func Render(w io.Writer, r *models.BatchReport, f Format) error {
	switch f {
	case FormatJSON:
		return JSON(w, r)
	case FormatText:
		return Text(w, r)
	}
	return fmt.Errorf("unknown format %q", f)
}

// JSON writes the report as indented JSON. Output is deterministic for a given
// report because struct fields and slice order are stable and float64 values
// marshal to their shortest round-tripping representation.
func JSON(w io.Writer, r *models.BatchReport) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

// Text writes a human-readable report with one section per store.
func Text(w io.Writer, r *models.BatchReport) error {
	for _, s := range r.Stores {
		fmt.Fprintf(w, "门店 %s  挂牌日 %s  批次 %s\n", s.StoreID, s.PriceDate, r.BatchID)
		fmt.Fprintf(w, "  汇总: 总计 %d  已报价 %d  拦截 %d  异常 %d  应补合计 %.2f  旧金折价合计 %.2f\n",
			s.Summary.Total, s.Summary.Accepted, s.Summary.Rejected, s.Summary.Skipped,
			s.Summary.TotalPayable, s.Summary.TotalOldDiscount)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  单据号\t状态\t旧金折价\t新金金价\t工费\t应补差价\t原因")
		for _, it := range s.Items {
			fmt.Fprintf(tw, "  %s\t%s\t%.2f\t%.2f\t%.2f\t%.2f\t%s\n",
				it.TxnID, label(it.Status), it.Quote.OldDiscount, it.Quote.NewGoldPrice,
				it.Quote.LaborFee, it.Quote.Payable, it.Reason)
		}
		if err := tw.Flush(); err != nil {
			return fmt.Errorf("flush text: %w", err)
		}
		fmt.Fprintln(w)
	}
	return nil
}

func label(s models.Status) string {
	switch s {
	case models.StatusAccepted:
		return "已报价"
	case models.StatusRejected:
		return "拦截"
	case models.StatusSkipped:
		return "异常"
	}
	return string(s)
}
