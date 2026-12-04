package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// DeviceOverride is a user supplied custom name/type for a MAC address.
type DeviceOverride struct {
	MAC        string  `json:"mac"`
	CustomName *string `json:"custom_name"`
	CustomType *string `json:"custom_type"`
	UpdatedAt  int64   `json:"updated_at"`
}

func normalizeMAC(mac string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(mac, "-", ":")))
}

func (s *Store) DeviceOverrides(ctx context.Context) ([]DeviceOverride, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT mac,custom_name,custom_type,updated_at
		FROM device_overrides ORDER BY mac`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	overrides := make([]DeviceOverride, 0)
	for rows.Next() {
		var item DeviceOverride
		var name, kind sql.NullString
		if err := rows.Scan(&item.MAC, &name, &kind, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if name.Valid {
			item.CustomName = &name.String
		}
		if kind.Valid {
			item.CustomType = &kind.String
		}
		overrides = append(overrides, item)
	}
	return overrides, rows.Err()
}

func (s *Store) OverrideMap(ctx context.Context) (map[string]DeviceOverride, error) {
	items, err := s.DeviceOverrides(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]DeviceOverride, len(items))
	for _, item := range items {
		result[item.MAC] = item
	}
	return result, nil
}

// SetDeviceOverride upserts the override for a MAC. A nil field clears it;
// when both fields end up empty the row is removed.
func (s *Store) SetDeviceOverride(ctx context.Context, mac string, name, kind *string) error {
	mac = normalizeMAC(mac)
	if mac == "" {
		return sql.ErrNoRows
	}
	cleanName := trimPtr(name)
	cleanKind := trimPtr(kind)
	if cleanName == nil && cleanKind == nil {
		_, err := s.db.ExecContext(ctx, `DELETE FROM device_overrides WHERE mac=?`, mac)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO device_overrides (mac,custom_name,custom_type,updated_at)
		VALUES(?,?,?,?)
		ON CONFLICT(mac) DO UPDATE SET custom_name=excluded.custom_name,
			custom_type=excluded.custom_type, updated_at=excluded.updated_at`,
		mac, cleanName, cleanKind, time.Now().Unix())
	return err
}

func trimPtr(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
