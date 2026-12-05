package collector

import (
	"context"
	"math"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// monthlyKeepDays 是本地保留的按天流量天数：一个月最多 31 天，留 40 天足够，
// 也方便月初翻页时核对上个月最后几天。
const monthlyKeepDays = 40

// applyMonthlyUsage 把爱快给的本月按天流量落一份到 SQLite 并汇总。
//
// 为什么要落库：爱快自己的 iface_stat_data 只留一个月左右，而且一旦路由器
// 换固件 / 清统计就会丢；「本月累计下载 / 上传」要跨 PPPoE 重拨、跨重启都对，
// 所以在本地按自然日存一份，每个月从 1 号零点重新算。
func (c *Collector) applyMonthlyUsage(ctx context.Context, snapshot *domain.Snapshot) {
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	today := now.Format("2006-01-02")

	for _, row := range snapshot.Usage.Daily {
		if err := c.store.UpsertDailyUsage(ctx, row); err != nil {
			c.logger.Error("save daily usage", "day", row.Day, "interface", row.Interface, "error", err)
		}
	}
	// 只留最近 40 天，避免表无限长大。
	if _, err := c.store.PruneDailyUsage(ctx, now.AddDate(0, 0, -monthlyKeepDays).Format("2006-01-02")); err != nil {
		c.logger.Error("prune daily usage", "error", err)
	}

	// fromDay 固定是当月 1 号 → 每月 1 号自动从 0 重新累计。
	down, up, days, err := c.store.SumDailyUsage(ctx, monthStart.Format("2006-01-02"), today)
	if err != nil {
		c.logger.Error("sum monthly usage", "error", err)
	}

	snapshot.Usage.MonthDownload = down
	snapshot.Usage.MonthUpload = up
	snapshot.Usage.MonthDays = days
	snapshot.Usage.MonthCoveredSeconds = int64(now.Sub(monthStart).Seconds())

	// 首次启动、库里还没数据、爱快也没给日统计时，退回最近 24 小时总量，
	// 至少不让卡片显示 0。
	if down == 0 && up == 0 {
		snapshot.Usage.MonthDownload = snapshot.Usage.TotalDownload
		snapshot.Usage.MonthUpload = snapshot.Usage.TotalUpload
	}
	if snapshot.Usage.MonthTotal == 0 {
		snapshot.Usage.MonthTotal = snapshot.Usage.MonthDownload + snapshot.Usage.MonthUpload
	}

	// 爱快单值和「日统计累加」应当基本一致；差太多说明某天数据缺了，
	// 日志里留一条，方便以后排查而不用去猜。
	if down+up > 0 && days > 0 {
		computed := float64(down + up)
		official := float64(snapshot.Usage.MonthTotal)
		if official > 0 && math.Abs(computed-official)/official > 0.05 {
			c.logger.Warn("monthly usage mismatch",
				"computed", down+up, "ikuai_total", snapshot.Usage.MonthTotal, "days", days)
		}
	}
}
