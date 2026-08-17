package ledger

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestOpen_MissingFileIsFresh(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if l.Count() != 0 {
		t.Fatalf("expected fresh empty ledger, got %d", l.Count())
	}
}

func TestRecord_Idempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e := Entry{TxnID: "T1", StoreID: "S001", BatchID: "b1", Payable: 100}
	r1, err := l.Record(e)
	if err != nil {
		t.Fatalf("first record: %v", err)
	}
	if !r1.Recorded {
		t.Fatal("expected first record to be newly recorded")
	}
	// A second record with the same id must not double-count.
	r2, err := l.Record(e)
	if err != nil {
		t.Fatalf("second record: %v", err)
	}
	if r2.Recorded {
		t.Fatal("expected second record to be idempotent (not new)")
	}
	if r2.Entry.Payable != 100 {
		t.Fatalf("expected existing entry returned, got %+v", r2.Entry)
	}
	if l.Count() != 1 {
		t.Fatalf("expected 1 entry, got %d", l.Count())
	}
}

func TestRecord_PersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Record(Entry{TxnID: "T1", StoreID: "S001", Payable: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Record(Entry{TxnID: "T2", StoreID: "S001", Payable: 200}); err != nil {
		t.Fatal(err)
	}

	l2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if l2.Count() != 2 {
		t.Fatalf("expected 2 entries after reopen, got %d", l2.Count())
	}
	if !l2.Has("T1") || !l2.Has("T2") {
		t.Fatal("expected both entries present after reopen")
	}
}

func TestRecord_ConcurrentNoDoubleCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	l, _ := Open(path)
	var wg sync.WaitGroup
	// 20 distinct transactions.
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			l.Record(Entry{TxnID: fmt.Sprintf("T%d", i), StoreID: "S001", Payable: float64(i)})
		}(i)
	}
	// 20 goroutines racing to record the same id; only one should win.
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.Record(Entry{TxnID: "SHARED", StoreID: "S001", Payable: 1})
		}()
	}
	wg.Wait()
	if l.Count() != 21 {
		t.Fatalf("expected 21 entries (20 distinct + 1 shared), got %d", l.Count())
	}
	// Reopen to confirm the file is valid JSON and complete.
	l2, _ := Open(path)
	if l2.Count() != 21 {
		t.Fatalf("expected 21 entries after reopen, got %d", l2.Count())
	}
}

func TestRecord_RollbackOnSaveError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("rollback test requires a non-root user to enforce read-only dir")
	}
	dir := t.TempDir()
	ro := filepath.Join(dir, "ro")
	if err := os.MkdirAll(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o500); err != nil { // r-x, no write
		t.Fatal(err)
	}
	defer os.Chmod(ro, 0o755) // restore so TempDir cleanup can remove it
	path := filepath.Join(ro, "ledger.json")
	l, err := Open(path)
	if err != nil {
		t.Fatalf("open should succeed on a fresh path: %v", err)
	}
	if _, err := l.Record(Entry{TxnID: "T1", StoreID: "S001", Payable: 100}); err == nil {
		t.Fatal("expected save error because directory is read-only")
	}
	// The failed entry must be rolled back out of in-memory state.
	if l.Has("T1") {
		t.Fatal("expected rollback to remove the unrecorded entry")
	}
	if l.Count() != 0 {
		t.Fatalf("expected 0 entries after rollback, got %d", l.Count())
	}
}

func TestList_SortedStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	l, _ := Open(path)
	l.Record(Entry{TxnID: "T3", StoreID: "S001"})
	l.Record(Entry{TxnID: "T1", StoreID: "S001"})
	l.Record(Entry{TxnID: "T2", StoreID: "S001"})
	got := l.List()
	want := []string{"T1", "T2", "T3"}
	for i, w := range want {
		if got[i].TxnID != w {
			t.Fatalf("index %d: got %s want %s", i, got[i].TxnID, w)
		}
	}
}
