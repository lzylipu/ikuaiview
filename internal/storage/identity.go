package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// SaveDeviceIdentities replaces the cached IP ↔ 名称 ↔ MAC 对应表. The router
// serves this from its own DHCP lease table, so a run that returns nothing is
// treated as "no data" and leaves the previous cache untouched.
func (s *Store) SaveDeviceIdentities(ctx context.Context, identities []domain.DeviceIdentity) error {
	if len(identities) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	for _, item := range identities {
		if item.IP == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_identity
			(ip,mac,name,hostname,updated_at_ms) VALUES(?,?,?,?,?)
			ON CONFLICT(ip) DO UPDATE SET
				mac=excluded.mac, name=excluded.name,
				hostname=excluded.hostname, updated_at_ms=excluded.updated_at_ms`,
			item.IP, item.MAC, item.Name, item.Hostname, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeviceIdentities loads the cached identity table.
func (s *Store) DeviceIdentities(ctx context.Context) ([]domain.DeviceIdentity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT ip, mac, name, hostname FROM device_identity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DeviceIdentity
	for rows.Next() {
		var item domain.DeviceIdentity
		if err := rows.Scan(&item.IP, &item.MAC, &item.Name, &item.Hostname); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

var _ = sql.ErrNoRows
