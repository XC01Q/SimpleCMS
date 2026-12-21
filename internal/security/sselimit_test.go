package security

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestSSELimiter_LimitsAndIdempotentRelease(t *testing.T) {
	lim := NewSSELimiter(2, 3)

	relA1, ok := lim.Acquire("ip-a")
	if !ok {
		t.Fatal("expected first Acquire for ip-a to succeed")
	}
	relA2, ok := lim.Acquire("ip-a")
	if !ok {
		t.Fatal("expected second Acquire for ip-a to succeed")
	}
	if _, ok := lim.Acquire("ip-a"); ok {
		t.Fatal("expected third Acquire for ip-a to be rejected by per-IP limit")
	}

	// Global limit is 3: ip-b gets the 3rd slot, ip-c is rejected.
	relB1, ok := lim.Acquire("ip-b")
	if !ok {
		t.Fatal("expected first Acquire for ip-b to succeed")
	}
	if _, ok := lim.Acquire("ip-c"); ok {
		t.Fatal("expected Acquire for ip-c to be rejected by global limit")
	}

	// Calling release twice must be idempotent and not underflow counts.
	relA1()
	relA1()
	if relA3, ok := lim.Acquire("ip-a"); !ok {
		t.Fatal("expected Acquire for ip-a after release to succeed")
	} else {
		relA3()
	}
	relA2()
	relB1()
}

func TestSSELimiter_Concurrent(t *testing.T) {
	lim := NewSSELimiter(3, 10)
	var active atomic.Int32
	var maxSeen atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := "k" + string(rune('0'+(idx%5)))
			rel, ok := lim.Acquire(key)
			if !ok {
				return
			}
			cur := active.Add(1)
			for {
				prev := maxSeen.Load()
				if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
					break
				}
			}
			rel()
			active.Add(-1)
		}(i)
	}
	wg.Wait()

	if maxSeen.Load() > 10 {
		t.Fatalf("exceeded global SSE limit: maxSeen=%d", maxSeen.Load())
	}
	if active.Load() != 0 {
		t.Fatalf("expected active count 0 after all releases, got %d", active.Load())
	}
}
