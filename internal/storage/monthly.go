package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// UpsertDailyUsage 写入某接口某一天的爱快日统计。
//
// 同一天可能先写「今天还没归档的整点桶估算」，第二天爱快再给出完整日行，
// 所以冲突时取较大值：完整日行一定不小于当天中途的估算，估多了也不会被覆盖成小值。
func (s *Store) UpsertDailyUsage(ctx context.Context, row domain.DailyUsage) error {
	if row.Day == "" || row.Interface == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO wan_daily_bytes
		(day, interface_id, upload, download, updated_at_ms) VALUES(?,?,?,?,?)
		ON CONFLICT(day, interface_id) DO UPDATE SET
			upload = MAX(upload, excluded.upload),
			download = MAX(download, excluded.download),
			updated_at_ms = excluded.updated_at_ms`,
		row.Day, row.Interface, int64(row.Upload), int64(row.Download), time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("upsert daily usage: %w", err)
	}
	return nil
}

// SumDailyUsage 汇总 [fromDay, toDay]（含两端，格式 2006-01-02）的上传/下载，
// 并返回实际有数据的天数，供前端判断数据完整度。
//
// 月初自动归零靠的就是 fromDay 传当月 1 号：上个月的日行还留在库里（方便回溯），
// 但不会算进本月。
func (s *Store) SumDailyUsage(ctx context.Context, fromDay, toDay string) (download, upload uint64, days int, err error) {
	var down, up int64
	row := s.db.QueryRowContext(ctx, `SELECT IFNULL(SUM(download),0), IFNULL(SUM(upload),0),
		COUNT(DISTINCT day) FROM wan_daily_bytes WHERE day >= ? AND day <= ?`, fromDay, toDay)
	if err = row.Scan(&down, &up, &days); err != nil {
		return 0, 0, 0, fmt.Errorf("sum daily usage: %w", err)
	}
	return uint64(down), uint64(up), days, nil
}

// PruneDailyUsage 删除 beforeDay 之前（不含当天）的日流量行。
// 保留 40 天足够算本月，也不会让表无限长大。
func (s *Store) PruneDailyUsage(ctx context.Context, beforeDay string) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM wan_daily_bytes WHERE day < ?`, beforeDay)
	if err != nil {
		return 0, fmt.Errorf("prune daily usage: %w", err)
	}
	deleted, _ := result.RowsAffected()
	return deleted, nil
}
