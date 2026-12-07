package utils

import (
	"sync"
	"sync/atomic"
	"testing"
)

// The free end of an array can be claimed once. Whoever comes second, or
// comes with an older and shorter slice, has to copy.
func Test_Tail_Claim(t *testing.T) {
	var none *Tail
	if none.Claim(0, 1) {
		t.Error("without a Tail nothing is known about the array: Claim must fail")
	}

	tail := NewTail(3)
	if !tail.Claim(3, 5) {
		t.Fatal("the end from 3 is free: Claim must succeed")
	}
	if tail.Claim(3, 4) {
		t.Error("the end from 3 is taken: Claim must fail")
	}
	if tail.Claim(4, 5) {
		t.Error("a slice of length 4 ends inside the part in use: Claim must fail")
	}
	if !tail.Claim(5, 6) {
		t.Error("the end from 5 is free: Claim must succeed")
	}
}

// Of several goroutines that claim the same end, one succeeds.
func Test_Tail_ClaimFromGoroutines(t *testing.T) {
	for round := 0; round < 200; round++ {
		tail := NewTail(3)
		var wg sync.WaitGroup
		var won atomic.Int32
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if tail.Claim(3, 4) {
					won.Add(1)
				}
			}()
		}
		wg.Wait()
		if won.Load() != 1 {
			t.Fatalf("expected 1 goroutine to succeed, got %d", won.Load())
		}
	}
}
