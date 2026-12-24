package app

import (
	"testing"
	"time"
)

func TestResetLimit(t *testing.T) {
	var l resetLimit
	now := time.Now()
	allowed := func(user string, at time.Time, tries int) (n int) {
		for range tries {
			if l.allow(user, at) {
				n++
			}
		}
		return n
	}
	if n := allowed("ada", now, 5); n != maxResets {
		t.Errorf("one account got %d, want %d", n, maxResets)
	}
	if n := allowed("ada", now.Add(resetWindow), 1); n != 1 {
		t.Error("still limited after the window")
	}
	total := 0
	for i := range 2 * maxAllResets {
		total += allowed(string(rune('A'+i)), now.Add(resetWindow), 1)
	}
	if total != maxAllResets-1 {
		t.Errorf("everyone else got %d, want %d", total, maxAllResets-1)
	}
}
