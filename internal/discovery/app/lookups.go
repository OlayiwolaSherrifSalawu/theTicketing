package app

import (
	"slices"
	"sync"
	"time"
)

const (
	lookupWindow = time.Hour
	maxLookups   = 20 // pages one member can have read per window
)

// lookupLimit counts the pages read for each member. The zero value is ready
// to use.
type lookupLimit struct {
	mu   sync.Mutex
	made map[string][]time.Time
}

// allow counts a lookup against a member's limit.
func (l *lookupLimit) allow(member string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for m, times := range l.made {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return now.Sub(t) >= lookupWindow })
		if len(times) == 0 {
			delete(l.made, m)
		} else {
			l.made[m] = times
		}
	}
	if len(l.made[member]) >= maxLookups {
		return false
	}
	if l.made == nil {
		l.made = map[string][]time.Time{}
	}
	l.made[member] = append(l.made[member], now)
	return true
}
