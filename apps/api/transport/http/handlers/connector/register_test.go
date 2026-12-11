package connector

import (
	"testing"
	"time"
)

func TestWindowLimiter(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	limiter := newWindowLimiter(2, time.Hour)
	limiter.nowFunc = func() time.Time { return now }

	for i := range 2 {
		if ok, _ := limiter.allow(); !ok {
			t.Fatalf("event %d refused inside the limit", i+1)
		}
	}
	if ok, wait := limiter.allow(); ok || wait != time.Hour {
		t.Fatalf("third event = %v, wait %s; want refused for an hour", ok, wait)
	}
	now = now.Add(time.Hour)
	if ok, _ := limiter.allow(); !ok {
		t.Fatal("a new window must allow again")
	}
}
