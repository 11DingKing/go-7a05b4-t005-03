package ledger

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"gold-tradein/internal/models"
)

// Entry is a recorded (accepted) trade-in persisted in the ledger.
type Entry struct {
	TxnID        string    `json:"txn_id"`
	StoreID      string    `json:"store_id"`
	BatchID      string    `json:"batch_id"`
	Payable      float64   `json:"payable"`
	OldDiscount  float64   `json:"old_discount"`
	NewGoldPrice float64   `json:"new_gold_price"`
	LaborFee     float64   `json:"labor_fee"`
	RecordedAt   time.Time `json:"recorded_at"`
}

// FromItem constructs an Entry from a processed item's quote.
func FromItem(item models.Item, batchID string) Entry {
	return Entry{
		TxnID:        item.TxnID,
		StoreID:      item.StoreID,
		BatchID:      batchID,
		Payable:      item.Quote.Payable,
		OldDiscount:  item.Quote.OldDiscount,
		NewGoldPrice: item.Quote.NewGoldPrice,
		LaborFee:     item.Quote.LaborFee,
	}
}

type fileFormat struct {
	Entries []Entry `json:"entries"`
}

// Ledger is an idempotent, append-style store of recorded trade-ins. Recording
// the same txn_id twice is a no-op, so re-running a batch never double-counts.
// Persistence is atomic (temp file + rename); a crash mid-write leaves the
// previous on-disk state intact.
type Ledger struct {
	path    string
	mu      sync.Mutex
	entries map[string]Entry
}

// Open loads an existing ledger or initializes a new one. If the file does not
// exist yet, a fresh empty ledger is returned and no file is created until the
// first successful Record.
func Open(path string) (*Ledger, error) {
	l := &Ledger{
		path:    path,
		entries: make(map[string]Entry),
	}
	if err := l.load(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Ledger) load() error {
	if l.path == "" {
		return nil
	}
	data, err := os.ReadFile(l.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read ledger %q: %w", l.path, err)
	}
	if len(data) == 0 {
		return nil
	}
	var ff fileFormat
	if err := json.Unmarshal(data, &ff); err != nil {
		return fmt.Errorf("parse ledger %q: %w", l.path, err)
	}
	for _, e := range ff.Entries {
		l.entries[e.TxnID] = e
	}
	return nil
}

// RecordResult reports the outcome of a Record call.
type RecordResult struct {
	Entry    Entry
	Recorded bool // true if newly recorded this call, false if already present
}

// Record adds an entry idempotently. If the txn_id already exists, the existing
// entry is returned with Recorded=false and the on-disk file is left untouched.
// Otherwise the entry is persisted atomically.
func (l *Ledger) Record(e Entry) (RecordResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if existing, ok := l.entries[e.TxnID]; ok {
		return RecordResult{Entry: existing, Recorded: false}, nil
	}
	if e.RecordedAt.IsZero() {
		e.RecordedAt = time.Now().UTC()
	}
	l.entries[e.TxnID] = e
	if err := l.save(); err != nil {
		delete(l.entries, e.TxnID) // rollback in-memory state
		return RecordResult{}, err
	}
	return RecordResult{Entry: e, Recorded: true}, nil
}

// Has reports whether a txn_id is already recorded.
func (l *Ledger) Has(txnID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.entries[txnID]
	return ok
}

// Count returns the number of recorded entries.
func (l *Ledger) Count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// List returns a copy of all entries sorted by txn_id for stable display.
func (l *Ledger) List() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.snapshot()
}

func (l *Ledger) snapshot() []Entry {
	keys := make([]string, 0, len(l.entries))
	for k := range l.entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Entry, 0, len(keys))
	for _, k := range keys {
		out = append(out, l.entries[k])
	}
	return out
}

// save writes the ledger atomically. Entries are sorted by txn_id so the file
// content is stable regardless of insertion order.
func (l *Ledger) save() error {
	if l.path == "" {
		return nil
	}
	ff := fileFormat{Entries: l.snapshot()}
	data, err := json.MarshalIndent(ff, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ledger: %w", err)
	}
	dir := filepath.Dir(l.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir ledger dir: %w", err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".ledger-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp ledger: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once renamed
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp ledger: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp ledger: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp ledger: %w", err)
	}
	if err := os.Rename(tmpName, l.path); err != nil {
		return fmt.Errorf("rename ledger: %w", err)
	}
	return nil
}
