package main

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newLimiter(5, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		if !l.allow("a") {
			t.Fatalf("request %d refused", i)
		}
	}
	if l.allow("a") {
		t.Fatal("6th request allowed")
	}
	if !l.allow("b") {
		t.Fatal("other address refused")
	}
	now = now.Add(400 * time.Millisecond)
	if !l.allow("a") || !l.allow("a") || l.allow("a") {
		t.Fatal("refill: want exactly 2 tokens after 0.4 s")
	}
}

func TestUntilNext(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 1, 1, 2, 0, 0, 0, loc)
	if d := untilNext("03:15", now); d != 75*time.Minute {
		t.Fatal(d)
	}
	now = time.Date(2026, 1, 1, 4, 0, 0, 0, loc)
	if d := untilNext("03:15", now); d != 23*time.Hour+15*time.Minute {
		t.Fatal(d)
	}
}
