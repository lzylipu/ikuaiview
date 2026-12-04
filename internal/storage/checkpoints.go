package storage

import (
	"context"
	"database/sql"
	"time"
)

// CounterCheckpoint is the last observed absolute byte counter of an interface.
type CounterCheckpoint struct {
	InterfaceID string
	RxCounter   uint64
	TxCounter   uint64
	ObservedAt  time.Time
	RebootMark  string
}

// LoadCounterCheckpoint returns the stored checkpoint for an interface.
func (s *Store) LoadCounterCheckpoint(ctx context.Context, interfaceID string) (CounterCheckpoint, bool, error) {
	var checkpoint CounterCheckpoint
	var observedAt int64
	var rebootMarker sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT interface_id,rx_counter,tx_counter,observed_at_ms,reboot_marker
		FROM counter_checkpoints WHERE interface_id=?`, interfaceID).
		Scan(&checkpoint.InterfaceID, &checkpoint.RxCounter, &checkpoint.TxCounter, &observedAt, &rebootMarker)
	if err == sql.ErrNoRows {
		return checkpoint, false, nil
	}
	if err != nil {
		return checkpoint, false, err
	}
	checkpoint.ObservedAt = time.UnixMilli(observedAt)
	if rebootMarker.Valid {
		checkpoint.RebootMark = rebootMarker.String
	}
	return checkpoint, true, nil
}

// SaveCounterCheckpoint persists the latest absolute counters.
func (s *Store) SaveCounterCheckpoint(ctx context.Context, checkpoint CounterCheckpoint) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO counter_checkpoints
		(interface_id,rx_counter,tx_counter,observed_at_ms,reboot_marker) VALUES(?,?,?,?,?)`,
		checkpoint.InterfaceID, checkpoint.RxCounter, checkpoint.TxCounter,
		checkpoint.ObservedAt.UnixMilli(), checkpoint.RebootMark)
	return err
}

// DetectCounterReset compares the current counters against the checkpoint.
// A decreasing counter means the router rebooted or the interface was reset,
// so the interval must be treated as a gap instead of a zero-rate sample.
func DetectCounterReset(previous CounterCheckpoint, currentRx, currentTx uint64) bool {
	if previous.RxCounter == 0 && previous.TxCounter == 0 {
		return false
	}
	return currentRx < previous.RxCounter || currentTx < previous.TxCounter
}
