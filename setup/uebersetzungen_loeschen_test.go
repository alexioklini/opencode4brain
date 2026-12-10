package main

import (
	"errors"
	"os"
	"testing"
	"time"
)

// A history file Windows still holds for a moment is deleted on a later try (acceptance beta 94
// and 96: the first cleanup failed on a sharing violation, the second worked); one that stays held
// gives the error after five tries; one already gone is fine.
func TestUebersetzungenDeleteRetries(t *testing.T) {
	remove, pause := uRemove, uPause
	t.Cleanup(func() { uRemove, uPause = remove, pause })
	var waited time.Duration
	uPause = func(d time.Duration) { waited += d }
	held := errors.New("The process cannot access the file because it is being used by another process.")

	calls := 0
	uRemove = func(string) error {
		calls++
		if calls < 3 {
			return held
		}
		return nil
	}
	if err := uRemoveRetrying("x.json"); err != nil || calls != 3 || waited != 2*time.Second {
		t.Fatalf("err %v, calls %d, waited %v", err, calls, waited)
	}

	calls, waited = 0, 0
	uRemove = func(string) error { calls++; return held }
	if err := uRemoveRetrying("x.json"); err != held || calls != 5 || waited != 4*time.Second {
		t.Fatalf("err %v, calls %d, waited %v", err, calls, waited)
	}

	calls = 0
	uRemove = func(string) error { calls++; return os.ErrNotExist }
	if err := uRemoveRetrying("x.json"); err != nil || calls != 1 {
		t.Fatalf("err %v, calls %d", err, calls)
	}
}
