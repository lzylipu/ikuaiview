package storage

import (
	"context"
	"database/sql"
	"os"
	"sort"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// RateWindow 是速率曲线的原始数据保留窗口。看板只画 1 小时和 24 小时两条曲线，
// 留 48 小时足够，不需要聚合表。
const RateWindow = 48 * time.Hour

// PruneHour 是每天执行保留策略的时点（本地时区，容器里固定 Asia/Shanghai）。
const PruneHour = 3

// RetentionCutoff 返回某次清理应当保留的起点：按自然日对齐，
// 保留「今天零点往前 2 天」之后的数据。
//
// 例：4 号 03:00 清理 → 起点是 2 号 00:00，保留 2 号、3 号全天加今天 3 小时，
// 实际约 51 小时；5 号 03:00 再清理则起点推到 3 号 00:00。
func RetentionCutoff(now time.Time) time.Time {
	local := now.In(now.Location())
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	return midnight.AddDate(0, 0, -2)
}

// NextPruneAt 返回下一次定时清理的时间点（今天的 03:00，已过则明天）。
func NextPruneAt(now time.Time) time.Time {
	local := now.In(now.Location())
	next := time.Date(local.Year(), local.Month(), local.Day(), PruneHour, 0, 0, 0, local.Location())
	if !next.After(local) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// SaveSnapshot 只落速率曲线需要的原始数据：每个接口一行。
// CPU/内存/终端/IP 状态这些都是每次采样直接问爱快拿到就上屏，不写库。
func (s *Store) SaveSnapshot(ctx context.Context, snapshot domain.Snapshot) error {
	if snapshot.CollectedAt.IsZero() {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := snapshot.CollectedAt.UnixMilli()
	for _, item := range snapshot.Interfaces {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO interface_samples
			(ts_ms,interface_id,rx_bps,tx_bps,rx_bytes,tx_bytes) VALUES(?,?,?,?,?,?)`,
			ts, item.ID, item.RxBps, item.TxBps, item.RxBytes, item.TxBytes); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Traffic returns one point per bucket for [startMS, endMS].
func (s *Store) Traffic(ctx context.Context, interfaceID string, startMS, endMS int64, bucketMS int64) ([]domain.TrafficPoint, error) {
	if bucketMS <= 0 {
		bucketMS = 10_000
	}
	merged := make(map[int64]struct {
		down uint64
		up   uint64
	})

	rows, err := s.db.QueryContext(ctx, `SELECT (ts_ms / ?) * ? AS bucket, MAX(rx_bps), MAX(tx_bps)
		FROM interface_samples WHERE interface_id=? AND ts_ms>=? AND ts_ms<=?
		GROUP BY bucket ORDER BY bucket`, bucketMS, bucketMS, interfaceID, startMS, endMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ts int64
		var down, up float64
		if err := rows.Scan(&ts, &down, &up); err != nil {
			return nil, err
		}
		merged[ts] = struct {
			down uint64
			up   uint64
		}{down: uint64(down), up: uint64(up)}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	keys := make([]int64, 0, len(merged))
	for key := range merged {
		// 桶起点向下取整，首个部分桶的起点可能早于 startMS，但桶内样本
		// 已由 SQL 的 ts_ms>=startMS 过滤，不能再按桶起点把整桶丢弃。
		if key > endMS {
			continue
		}
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	points := make([]domain.TrafficPoint, 0, len(keys))
	for _, key := range keys {
		item := merged[key]
		points = append(points, domain.TrafficPoint{
			TimestampMS: key, DownloadBps: item.down, UploadBps: item.up, WanName: interfaceID,
		})
	}
	return points, nil
}

// SampleCount returns how many raw interface samples exist for the range.
func (s *Store) SampleCount(ctx context.Context, interfaceID string, startMS, endMS int64) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM interface_samples
		WHERE interface_id=? AND ts_ms>=? AND ts_ms<=?`, interfaceID, startMS, endMS).Scan(&count)
	return count, err
}

// PruneResult reports what the retention job removed.
type PruneResult struct {
	RawDeleted  int64 `json:"raw_deleted"`
	GapsDeleted int64 `json:"gaps_deleted"`
	CutoffMS    int64 `json:"cutoff_ms"`
}

// Prune deletes rate samples older than the day-aligned 48-hour window
// (keeps the last two full calendar days plus today).
func (s *Store) Prune(ctx context.Context) (PruneResult, error) {
	cutoff := RetentionCutoff(time.Now()).UnixMilli()
	result := PruneResult{CutoffMS: cutoff}
	res, err := s.db.ExecContext(ctx, `DELETE FROM interface_samples WHERE ts_ms < ?`, cutoff)
	if err != nil {
		return result, err
	}
	result.RawDeleted, _ = res.RowsAffected()
	gaps, err := s.db.ExecContext(ctx, `DELETE FROM traffic_gaps WHERE ended_at_ms < ?`, cutoff)
	if err != nil {
		return result, err
	}
	result.GapsDeleted, _ = gaps.RowsAffected()
	if result.RawDeleted > 0 {
		// 删完立刻把空出来的页还给文件系统，不然库文件体积会一直停在峰值。
		if _, err := s.db.ExecContext(ctx, "VACUUM"); err != nil {
			return result, err
		}
	}
	return result, nil
}

// DatabaseSize reports the on-disk size of the SQLite database (main + WAL).
func (s *Store) DatabaseSize(path string) int64 {
	var total int64
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		if info, err := os.Stat(candidate); err == nil {
			total += info.Size()
		}
	}
	return total
}

// Counts returns row counts for the tables that are actually kept.
func (s *Store) Counts(ctx context.Context) (map[string]int64, error) {
	counts := make(map[string]int64)
	for _, table := range []string{"interface_samples", "traffic_gaps", "device_identity"} {
		var count int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil {
			return nil, err
		}
		counts[table] = count
	}
	return counts, nil
}

var _ *sql.DB
