package storage

import "context"

type TrafficGap struct {
	InterfaceID string `json:"interface_id"`
	StartedAtMS int64  `json:"started_at_ms"`
	EndedAtMS   int64  `json:"ended_at_ms"`
	Reason      string `json:"reason"`
}

func (s *Store) RecordGap(ctx context.Context, interfaceID string, startedAtMS, endedAtMS int64, reason string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO traffic_gaps
		(interface_id,started_at_ms,ended_at_ms,reason) VALUES(?,?,?,?)`,
		interfaceID, startedAtMS, endedAtMS, reason)
	return err
}

func (s *Store) Gaps(ctx context.Context, interfaceID string, startMS, endMS int64) ([]TrafficGap, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT interface_id,started_at_ms,ended_at_ms,reason
		FROM traffic_gaps WHERE interface_id=? AND started_at_ms<=? AND ended_at_ms>=?
		ORDER BY started_at_ms`, interfaceID, endMS, startMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	gaps := make([]TrafficGap, 0)
	for rows.Next() {
		var gap TrafficGap
		if err := rows.Scan(&gap.InterfaceID, &gap.StartedAtMS, &gap.EndedAtMS, &gap.Reason); err != nil {
			return nil, err
		}
		gaps = append(gaps, gap)
	}
	return gaps, rows.Err()
}
