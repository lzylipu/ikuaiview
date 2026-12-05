package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Vacuum repacks the database file so that pages freed by pruning are released
// back to the filesystem.
func (s *Store) Vacuum(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "VACUUM")
	return err
}

// migrate keeps only what the dashboard actually reads:
//
//	interface_samples   上下行速率（曲线唯一的原始数据）
//	traffic_gaps        采集中断 / 计数器归零的空隙
//	counter_checkpoints 路由器重启检测
//	device_identity     DHCP 租约里的 IP ↔ 名称 ↔ MAC 对应表
//	device_overrides    用户在界面上改的名字 / 类型
//
// 老版本那张全量快照表（CPU、内存、每台终端速率、ISP 状态）没有任何界面在读，
// 已经废弃，这里把旧库里对应的表直接删掉。
func (s *Store) migrate() error {
	dropped := false
	for _, table := range []string{"system_samples", "device_samples", "isp_samples", "traffic_rollups"} {
		var name string
		if err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err == nil {
			dropped = true
		}
	}
	for _, statement := range []string{
		"DROP TABLE IF EXISTS system_samples",
		"DROP TABLE IF EXISTS device_samples",
		"DROP TABLE IF EXISTS isp_samples",
		"DROP TABLE IF EXISTS traffic_rollups",
	} {
		if _, err := s.db.Exec(statement); err != nil {
			return fmt.Errorf("migrate sqlite: %w", err)
		}
	}
	if dropped {
		// 老版本的整表删掉后要 VACUUM，否则库文件体积仍然是旧峰值。
		if _, err := s.db.Exec("VACUUM"); err != nil {
			return fmt.Errorf("vacuum after migrate: %w", err)
		}
	}

	statements := []string{
		`CREATE TABLE IF NOT EXISTS interface_samples (
			ts_ms INTEGER NOT NULL,
			interface_id TEXT NOT NULL,
			rx_bps INTEGER NOT NULL,
			tx_bps INTEGER NOT NULL,
			rx_bytes INTEGER NOT NULL,
			tx_bytes INTEGER NOT NULL,
			PRIMARY KEY (ts_ms, interface_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_interface_samples_scope_time ON interface_samples(interface_id, ts_ms)`,
		`CREATE TABLE IF NOT EXISTS traffic_gaps (
			interface_id TEXT NOT NULL,
			started_at_ms INTEGER NOT NULL,
			ended_at_ms INTEGER NOT NULL,
			reason TEXT NOT NULL,
			PRIMARY KEY (interface_id, started_at_ms)
		)`,
		`CREATE TABLE IF NOT EXISTS counter_checkpoints (
			interface_id TEXT PRIMARY KEY,
			rx_counter INTEGER NOT NULL,
			tx_counter INTEGER NOT NULL,
			observed_at_ms INTEGER NOT NULL,
			reboot_marker TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS device_overrides (
			mac TEXT PRIMARY KEY,
			custom_name TEXT,
			custom_type TEXT,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS device_identity (
			ip TEXT PRIMARY KEY,
			mac TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			hostname TEXT NOT NULL DEFAULT '',
			updated_at_ms INTEGER NOT NULL
		)`,
		// 本月累计用：爱快按天给出的每接口流量，按自然日落库。
		// 爱快自己的按天统计只留一个月左右，落一份在本地，既做汇总也做兜底。
		`CREATE TABLE IF NOT EXISTS wan_daily_bytes (
			day TEXT NOT NULL,
			interface_id TEXT NOT NULL,
			upload INTEGER NOT NULL,
			download INTEGER NOT NULL,
			updated_at_ms INTEGER NOT NULL,
			PRIMARY KEY (day, interface_id)
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil {
			return fmt.Errorf("migrate sqlite: %w", err)
		}
	}
	return nil
}
