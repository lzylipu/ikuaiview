package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCounterCheckpointRoundTrip(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "ikuaiview.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	observed := time.UnixMilli(1_700_000_000_000)
	if err := store.SaveCounterCheckpoint(ctx, CounterCheckpoint{
		InterfaceID: "wan1", RxCounter: 100, TxCounter: 200, ObservedAt: observed,
	}); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}

	loaded, found, err := store.LoadCounterCheckpoint(ctx, "wan1")
	if err != nil {
		t.Fatalf("load checkpoint: %v", err)
	}
	if !found {
		t.Fatal("checkpoint not found")
	}
	if loaded.RxCounter != 100 || loaded.TxCounter != 200 {
		t.Fatalf("unexpected counters: %+v", loaded)
	}
	if loaded.ObservedAt.UnixMilli() != observed.UnixMilli() {
		t.Fatalf("unexpected observed_at: %v", loaded.ObservedAt)
	}

	if _, found, err := store.LoadCounterCheckpoint(ctx, "missing"); err != nil || found {
		t.Fatalf("expected missing checkpoint, got found=%v err=%v", found, err)
	}
}

func TestDetectCounterReset(t *testing.T) {
	previous := CounterCheckpoint{RxCounter: 1000, TxCounter: 2000}
	if DetectCounterReset(previous, 1500, 2500) {
		t.Fatal("increasing counters must not be a reset")
	}
	if !DetectCounterReset(previous, 500, 2500) {
		t.Fatal("decreasing rx counter must be a reset")
	}
	if !DetectCounterReset(previous, 1500, 100) {
		t.Fatal("decreasing tx counter must be a reset")
	}
	if DetectCounterReset(CounterCheckpoint{}, 0, 0) {
		t.Fatal("no checkpoint must not be a reset")
	}
}
