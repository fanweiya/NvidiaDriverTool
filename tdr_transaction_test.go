package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestWithTDRLockSerializesTransactions proves two concurrent TDR transactions
// cannot overlap their critical sections. It uses a shared counter and a short
// in-section dwell so an unprotected implementation would reliably interleave.
func TestWithTDRLockSerializesTransactions(t *testing.T) {
	var inSection atomic.Int32
	var overlaps atomic.Int32

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := withTDRLock(func() error {
				if inSection.Add(1) != 1 {
					overlaps.Add(1)
				}
				time.Sleep(20 * time.Millisecond) // widen the overlap window
				inSection.Add(-1)
				return nil
			})
			if err != nil {
				t.Errorf("withTDRLock failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := overlaps.Load(); got != 0 {
		t.Fatalf("transactions overlapped %d times; lock did not serialize", got)
	}
}

// TestSaveTDRBackupLockedRunsInsideTransaction ensures the lock-free backup body
// can be invoked while the transaction lock is already held (no self-deadlock),
// and that a nested withTDRLock is never used by the product code path.
func TestSaveTDRBackupLockedRunsInsideTransaction(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	var backup *TDRBackup
	err := withTDRLock(func() error {
		var e error
		backup, _, e = saveTDRBackupLocked()
		return e
	})
	if err != nil {
		t.Fatalf("saveTDRBackupLocked under withTDRLock failed: %v", err)
	}
	if backup == nil {
		t.Fatal("expected non-nil backup")
	}
}

// TestTransactionLockMutualExclusionBaseline simulates the reported interleaving:
// instance A saves then (inside the same transaction) would write the registry;
// instance B restores. Both critical sections go through withTDRLock, so B can
// never observe a half-applied state or delete a baseline mid-modification.
func TestTransactionLockMutualExclusionBaseline(t *testing.T) {
	tdrBackupDir = t.TempDir()
	defer func() { tdrBackupDir = "" }()

	// Seed a baseline first.
	if _, _, err := SaveTDRBackup(); err != nil {
		t.Fatalf("seed SaveTDRBackup failed: %v", err)
	}

	var active atomic.Int32
	var overlap atomic.Int32
	var wg sync.WaitGroup
	for _, fn := range []func() error{
		func() error {
			if active.Add(1) != 1 {
				overlap.Add(1)
			}
			time.Sleep(15 * time.Millisecond)
			_, _, e := saveTDRBackupLocked() // modify-side backup read
			active.Add(-1)
			return e
		},
		func() error {
			if active.Add(1) != 1 {
				overlap.Add(1)
			}
			time.Sleep(15 * time.Millisecond)
			_, e := loadTDRBackupWithRetry(5, 20*time.Millisecond) // restore-side read
			active.Add(-1)
			return e
		},
	} {
		wg.Add(1)
		go func(g func() error) {
			defer wg.Done()
			if err := withTDRLock(g); err != nil {
				t.Errorf("transaction failed: %v", err)
			}
		}(fn)
	}
	wg.Wait()
	if got := overlap.Load(); got != 0 {
		t.Fatalf("modify/restore critical sections overlapped %d times", got)
	}
}
