package connector

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWindowLimiter(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	limiter := newWindowLimiter(2, 3, time.Hour)
	limiter.nowFunc = func() time.Time { return now }

	for i := range 2 {
		if ok, _, _ := limiter.allow("a"); !ok {
			t.Fatalf("event %d refused inside the limit", i+1)
		}
	}
	if ok, wait, limit := limiter.allow("a"); ok || wait != time.Hour || limit != limitPerKey {
		t.Fatalf("third event of one caller = %v, wait %s, limit %q; want refused for an hour by %q", ok, wait, limit, limitPerKey)
	}
	if ok, _, _ := limiter.allow("b"); !ok {
		t.Fatal("one caller reaching its limit must not refuse another")
	}
	if ok, _, limit := limiter.allow("c"); ok || limit != limitTotal {
		t.Fatalf("event past the total = %v, limit %q; want refused by %q", ok, limit, limitTotal)
	}
	now = now.Add(time.Hour)
	if ok, _, _ := limiter.allow("a"); !ok {
		t.Fatal("a new window must allow again")
	}
}

func TestCallerKey(t *testing.T) {
	cases := []struct {
		name      string
		hops      int
		forwarded []string
		remote    string
		want      string
	}{
		{"no proxy uses the connection", 0, nil, "203.0.113.7:51234", "203.0.113.7"},
		{"no trusted proxy ignores a sent header", 0, []string{"198.51.100.1"}, "203.0.113.7:51234", "203.0.113.7"},
		{"one proxy appends the caller last", 1, []string{"198.51.100.1, 203.0.113.9"}, "10.0.0.1:443", "203.0.113.9"},
		{"spoofed entries before it are ignored", 1, []string{"1.2.3.4", "203.0.113.9"}, "10.0.0.1:443", "203.0.113.9"},
		{"two proxies take the second from the right", 2, []string{"1.2.3.4, 203.0.113.9, 10.1.1.1"}, "10.0.0.1:443", "203.0.113.9"},
		{"too short a header falls back to the connection", 2, []string{"203.0.113.9"}, "10.0.0.1:443", "10.0.0.1"},
		{"a long entry is cut", 1, []string{strings.Repeat("a", 100)}, "10.0.0.1:443", strings.Repeat("a", maxCallerKeyLen)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/oauth/register", nil)
			r.RemoteAddr = tc.remote
			for _, v := range tc.forwarded {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := callerKey(r, tc.hops); got != tc.want {
				t.Fatalf("callerKey = %q, want %q", got, tc.want)
			}
		})
	}
}
