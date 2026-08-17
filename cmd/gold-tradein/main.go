package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"gold-tradein/internal/config"
	"gold-tradein/internal/ledger"
	"gold-tradein/internal/models"
	"gold-tradein/internal/parser"
	"gold-tradein/internal/processor"
	"gold-tradein/internal/report"
)

const version = "1.0.0"

const (
	exitOK     = 0 // batch processed; no recoverable data/price errors
	exitErrors = 2 // some transactions skipped (data incomplete / price expired)
	exitUsage  = 1 // usage or fatal error
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "quote":
		return runQuote(args[1:], stdin, stdout, stderr)
	case "ledger":
		return runLedger(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "gold-tradein", version)
		return exitOK
	case "-h", "--help", "help":
		usage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		usage(stderr)
		return exitUsage
	}
}

func runQuote(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("quote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "trade-in CSV file (use - for stdin)")
	pricePath := fs.String("price", "", "posted-price JSON file")
	configPath := fs.String("config", "", "config JSON file (optional)")
	ledgerPath := fs.String("ledger", "", "ledger state file (optional; omit for quote-only)")
	store := fs.String("store", "", "filter to a single store id (optional)")
	format := fs.String("format", "text", "output format: text|json")
	output := fs.String("output", "-", "output file (- for stdout)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if *input == "" || *pricePath == "" {
		fmt.Fprintln(stderr, "quote: --input and --price are required")
		fs.Usage()
		return exitUsage
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "config: %v\n", err)
		return exitUsage
	}
	prices, err := parser.ParsePrices(*pricePath)
	if err != nil {
		fmt.Fprintf(stderr, "prices: %v\n", err)
		return exitUsage
	}

	var trades []models.TradeIn
	if *input == "-" {
		trades, err = parser.ParseTradesFrom(stdin)
	} else {
		trades, err = parser.ParseTrades(*input)
	}
	if err != nil {
		fmt.Fprintf(stderr, "trades: %v\n", err)
		return exitUsage
	}
	if *store != "" {
		trades = filterStore(trades, *store)
	}

	var led *ledger.Ledger
	if *ledgerPath != "" {
		led, err = ledger.Open(*ledgerPath)
		if err != nil {
			fmt.Fprintf(stderr, "ledger: %v\n", err)
			return exitUsage
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	proc := processor.New(cfg, prices, led)
	rep, err := proc.Process(ctx, trades)
	if err != nil {
		fmt.Fprintf(stderr, "process: %v\n", err)
		return exitUsage
	}

	out := stdout
	if *output != "-" {
		f, err := os.Create(*output)
		if err != nil {
			fmt.Fprintf(stderr, "output: %v\n", err)
			return exitUsage
		}
		defer f.Close()
		out = f
	}

	f, err := report.ParseFormat(*format)
	if err != nil {
		fmt.Fprintf(stderr, "output: %v\n", err)
		return exitUsage
	}
	if err := report.Render(out, rep, f); err != nil {
		fmt.Fprintf(stderr, "output: %v\n", err)
		return exitUsage
	}

	if rep.HasErrors() {
		fmt.Fprintf(stderr, "completed with %d skipped transaction(s); fix and re-run\n", rep.SkippedCount())
		return exitErrors
	}
	return exitOK
}

func runLedger(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: gold-tradein ledger <list|show> --ledger PATH")
		return exitUsage
	}
	fs := flag.NewFlagSet("ledger", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ledgerPath := fs.String("ledger", "", "ledger state file")
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if *ledgerPath == "" {
		fmt.Fprintln(stderr, "ledger: --ledger is required")
		return exitUsage
	}
	led, err := ledger.Open(*ledgerPath)
	if err != nil {
		fmt.Fprintf(stderr, "ledger: %v\n", err)
		return exitUsage
	}
	switch args[0] {
	case "list":
		return ledgerList(stdout, led)
	case "show":
		return ledgerShow(stdout, led)
	default:
		fmt.Fprintf(stderr, "unknown ledger subcommand %q (want list|show)\n", args[0])
		return exitUsage
	}
}

func ledgerList(stdout io.Writer, led *ledger.Ledger) int {
	entries := led.List()
	fmt.Fprintf(stdout, "%-16s %-8s %-10s %12s %14s\n", "TXN", "STORE", "BATCH", "PAYABLE", "OLD_DISCOUNT")
	for _, e := range entries {
		fmt.Fprintf(stdout, "%-16s %-8s %-10s %12.2f %14.2f\n", e.TxnID, e.StoreID, e.BatchID, e.Payable, e.OldDiscount)
	}
	fmt.Fprintf(stdout, "total: %d entries\n", len(entries))
	return exitOK
}

func ledgerShow(stdout io.Writer, led *ledger.Ledger) int {
	entries := led.List()
	fmt.Fprintf(stdout, "{\n  \"entries\": [\n")
	for i, e := range entries {
		sep := ","
		if i == len(entries)-1 {
			sep = ""
		}
		fmt.Fprintf(stdout, "    {\"txn_id\":%q,\"store_id\":%q,\"batch_id\":%q,\"payable\":%.2f,\"old_discount\":%.2f,\"new_gold_price\":%.2f,\"labor_fee\":%.2f,\"recorded_at\":%q}%s\n",
			e.TxnID, e.StoreID, e.BatchID, e.Payable, e.OldDiscount, e.NewGoldPrice, e.LaborFee, e.RecordedAt.Format("2006-01-02T15:04:05Z"), sep)
	}
	fmt.Fprintf(stdout, "  ]\n}\n")
	return exitOK
}

func filterStore(trades []models.TradeIn, store string) []models.TradeIn {
	out := make([]models.TradeIn, 0, len(trades))
	for _, t := range trades {
		if t.StoreID == store {
			out = append(out, t)
		}
	}
	return out
}

func usage(w io.Writer) {
	fmt.Fprintln(w, `gold-tradein - 金店以旧换新报价与台账工具

用法:
  gold-tradein quote --input <csv|-> --price <json> [--config <json>]
                     [--ledger <path>] [--store <id>] [--format text|json]
                     [--output -|<file>]
  gold-tradein ledger <list|show> --ledger <path>
  gold-tradein version

子命令:
  quote    读取换购明细，按挂牌价报价并幂等同步台账
  ledger   查看台账状态（list 表格 / show JSON）
  version  打印版本

报价规则:
  旧金折价 = 克重 × 成色 × (1 - 损耗率) × 当日回收价
  应补差价 = 新金金价 + 工费 - 旧金折价

拦截规则（不计入台账）:
  - 成色低于准入门槛            -> 业务拦截
  - 新金克重超出旧金克重补偿上限 -> 业务拦截
  - 挂牌价缺失或已过当日锁价时段 -> 异常跳过（非零退出码）

退出码:
  0  全部正常（含业务拦截，无异常单据）
  2  存在数据不全或价格超时的异常单据，修正后重跑
  1  用法或致命错误`)
}
