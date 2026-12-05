package storage

import (
	"context"
	"testing"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// 同一天写两次要取较大值：先写的是当天中途的估算，后写的是爱快归档的完整日行。
func TestUpsertDailyUsageKeepsLargerValue(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	first := domain.DailyUsage{Day: "2026-12-05", Interface: "wan1", Download: 100, Upload: 10}
	if err := store.UpsertDailyUsage(ctx, first); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// 中途估算比最终值小 → 应被更大的覆盖
	bigger := domain.DailyUsage{Day: "2026-12-05", Interface: "wan1", Download: 500, Upload: 50}
	if err := store.UpsertDailyUsage(ctx, bigger); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// 再次写回较小值不应把已有数据改小
	if err := store.UpsertDailyUsage(ctx, first); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	down, up, days, err := store.SumDailyUsage(ctx, "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatalf("sum: %v", err)
	}
	if down != 500 || up != 50 || days != 1 {
		t.Fatalf("sum = %d/%d days=%d, want 500/50 days=1", down, up, days)
	}
}

// 跨月自动归零：8 月的日行留着，但查询 9 月只算 9 月的。
func TestSumDailyUsageResetsAcrossMonths(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	for _, row := range []domain.DailyUsage{
		{Day: "2026-08-30", Interface: "wan1", Download: 5000, Upload: 500},
		{Day: "2026-08-31", Interface: "wan1", Download: 6000, Upload: 600},
		{Day: "2026-09-01", Interface: "wan1", Download: 70, Upload: 7},
	} {
		if err := store.UpsertDailyUsage(ctx, row); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}

	down, up, days, err := store.SumDailyUsage(ctx, "2026-09-01", "2026-09-01")
	if err != nil {
		t.Fatalf("sum: %v", err)
	}
	if down != 70 || up != 7 || days != 1 {
		t.Fatalf("sum = %d/%d days=%d, want 70/7 days=1", down, up, days)
	}

	// 40 天前的行会被清理，本月的不受影响
	deleted, err := store.PruneDailyUsage(ctx, "2026-08-31")
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("pruned = %d, want 1", deleted)
	}
	down, up, days, err = store.SumDailyUsage(ctx, "2026-09-01", "2026-09-30")
	if err != nil {
		t.Fatalf("sum after prune: %v", err)
	}
	if down != 70 || up != 7 || days != 1 {
		t.Fatalf("after prune = %d/%d days=%d", down, up, days)
	}
}

// 汇总必须按自然日窗口过滤：上月的数据不能算进本月。
func TestSumDailyUsageFiltersMonth(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	rows := []domain.DailyUsage{
		{Day: "2026-11-30", Interface: "wan1", Download: 999, Upload: 99},
		{Day: "2026-12-01", Interface: "wan1", Download: 100, Upload: 10},
		{Day: "2026-12-02", Interface: "wan1", Download: 200, Upload: 20},
		{Day: "2026-12-03", Interface: "wan2", Download: 300, Upload: 30},
	}
	for _, row := range rows {
		if err := store.UpsertDailyUsage(ctx, row); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}

	down, up, days, err := store.SumDailyUsage(ctx, "2026-12-01", "2026-12-02")
	if err != nil {
		t.Fatalf("sum: %v", err)
	}
	if down != 300 || up != 30 || days != 2 {
		t.Fatalf("sum = %d/%d days=%d, want 300/30 days=2", down, up, days)
	}
}
