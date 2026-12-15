package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStalledIgnoresBusyDevice(t *testing.T) {
	g := &deviceGate{sem: make(chan struct{}, 1)}
	m := &muxer{gate: g, since: time.Now().Add(-time.Minute), lastVideo: time.Now().Add(-10 * time.Second)}

	if err := m.stalled(); !errors.Is(err, errStalled) {
		t.Fatalf("no picture for 10 s: got %v, want stalled", err)
	}

	if err := g.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.stalled(); err != nil {
		t.Fatalf("device busy with another setup: got %v, want nil", err)
	}
	g.release()
	if err := m.stalled(); err != nil {
		t.Fatalf("device just became free: got %v, want nil", err)
	}

	g.lastBusy = time.Now().Add(-10 * time.Second)
	if err := m.stalled(); !errors.Is(err, errStalled) {
		t.Fatalf("free for 10 s, no picture: got %v, want stalled", err)
	}
}

func TestNextBackoff(t *testing.T) {
	d, got := time.Second, []time.Duration{}
	for range 10 {
		got = append(got, d)
		d = nextBackoff(d)
	}
	want := []time.Duration{1, 2, 3, 4, 5, 10, 20, 40, 80, 120}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("backoff steps %v, want %v s", got, want)
		}
	}
}

func TestGateIsExclusive(t *testing.T) {
	g := gateFor("gate-test")
	if gateFor("gate-test") != g {
		t.Fatal("same host, different gate")
	}
	if err := g.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := g.acquire(ctx); err == nil {
		t.Fatal("second setup got in while the first was running")
	}
	g.release()
	if err := g.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.release()
}
