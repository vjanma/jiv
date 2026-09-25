package ledger

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"jiv.dev/jiv/internal/errs"
)

// TestConcurrentWritersChainIntegrity — the SQLite half of the D-19 proof
// (contracts/wire/ledger.md, mechanism-sqlite): SQLite's database-level
// write lock serializes concurrent appends, so the in-transaction chain
// check is exact. Parallel writers over one file-backed ledger produce
// exactly one winner; every loser is rejected with the named
// E_CHAIN_BROKEN — never an unnamed driver error, which would surface at
// the wire boundary as E_INTERNAL and hide the arbitration; the surviving
// chain verifies clean. File-backed on purpose: :memory: pins
// MaxOpenConns(1), which serializes at the pool and cannot exercise the
// write lock at all.
func TestConcurrentWritersChainIntegrity(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	genesis := appendN(t, s, 1)
	const writers = 8
	results := make([]error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, b := stmt(t, genesis[0], 100+i)
			_, err := s.Append(context.Background(), Entry{ID: id, Kind: "intent", Prev: genesis[0], Envelope: []byte(`{"e":` + string(b) + `}`), Statement: b, Created: "2026-09-03T10:00:00Z"})
			results[i] = err
		}()
	}
	wg.Wait()
	won := 0
	for i, err := range results {
		if err == nil {
			won++
			continue
		}
		if !errs.Is(err, "E_CHAIN_BROKEN") {
			t.Fatalf("writer %d: want E_CHAIN_BROKEN, got %v", i, err)
		}
	}
	if won != 1 {
		t.Fatalf("exactly one writer must win the head, got %d", won)
	}
	head, err := s.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if head.Seq != 2 {
		t.Fatalf("head at %+v, want seq 2", head)
	}
	if err := s.Verify(context.Background()); err != nil {
		t.Fatal(err)
	}
}
