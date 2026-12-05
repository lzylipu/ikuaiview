package ikuai

import (
	"testing"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// 本月「下载 / 上传」只能取 WAN 接口的按天统计，LAN 口和网卡要排除；
// 同一天重复行取较大的那份，避免爱快返回多行时翻倍。
func TestApplyIfaceStatDataKeepsWANDailies(t *testing.T) {
	today := time.Now().Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -1)
	tsToday := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 23, 59, 59, 0, time.Local).Unix()
	tsYesterday := time.Date(yesterday.AddDate(0, 0, -1).Year(), yesterday.AddDate(0, 0, -1).Month(), yesterday.AddDate(0, 0, -1).Day(), 23, 59, 59, 0, time.Local).Unix()

	raw := map[string]any{
		"results": map[string]any{
			"iface_stat_data": []any{
				map[string]any{"timestamp": tsYesterday, "interface": "wan1", "total_upload": "100", "total_download": "900"},
				map[string]any{"timestamp": tsToday, "interface": "wan1", "total_upload": "50", "total_download": "500"},
				// 同一接口同一天的小值（爱快会给出重复行），应被大值覆盖
				map[string]any{"timestamp": tsToday, "interface": "wan1", "total_upload": "10", "total_download": "20"},
				// LAN 口不参与本月累计
				map[string]any{"timestamp": tsToday, "interface": "lan1", "total_upload": "9999", "total_download": "9999"},
			},
		},
	}
	snapshot := domain.Snapshot{
		Interfaces: []domain.InterfaceSnapshot{
			{ID: "wan1", Name: "wan1", IsWAN: true},
			{ID: "lan1", Name: "lan1"},
		},
	}
	applyIfaceStatData(&snapshot, raw)

	if len(snapshot.Usage.Daily) != 2 {
		t.Fatalf("daily rows = %d, want 2: %+v", len(snapshot.Usage.Daily), snapshot.Usage.Daily)
	}
	var todayRow domain.DailyUsage
	for _, row := range snapshot.Usage.Daily {
		if row.Day == yesterday.Format("2006-01-02") {
			todayRow = row
		}
	}
	if todayRow.Interface != "wan1" || todayRow.Download != 500 || todayRow.Upload != 50 {
		t.Fatalf("today row = %+v, want wan1 500/50", todayRow)
	}
	_ = today
}

// 只保留最近的 40 天：更老的日行直接丢弃，避免越存越多。
func TestApplyIfaceStatDataKeepsNewest40Days(t *testing.T) {
	base := time.Date(2026, 12, 1, 23, 59, 59, 0, time.Local)
	rows := make([]any, 0, 60)
	for i := 0; i < 60; i++ {
		ts := base.AddDate(0, 0, -i).Unix()
		rows = append(rows, map[string]any{
			"timestamp": ts, "interface": "wan1", "total_upload": "1", "total_download": "2",
		})
	}
	snapshot := domain.Snapshot{
		Interfaces: []domain.InterfaceSnapshot{{ID: "wan1", Name: "wan1", IsWAN: true}},
	}
	applyIfaceStatData(&snapshot, map[string]any{
		"results": map[string]any{"iface_stat_data": rows},
	})

	if len(snapshot.Usage.Daily) != dailyUsageKeepDays {
		t.Fatalf("daily rows = %d, want %d", len(snapshot.Usage.Daily), dailyUsageKeepDays)
	}
	// 保留的必须是最近的那批：最新一天是 base，最旧一天是 base-39。
	if snapshot.Usage.Daily[0].Day != base.AddDate(0, 0, -(dailyUsageKeepDays-1)).Format("2006-01-02") {
		t.Fatalf("oldest kept day = %s", snapshot.Usage.Daily[0].Day)
	}
	if last := snapshot.Usage.Daily[len(snapshot.Usage.Daily)-1].Day; last != base.Format("2006-01-02") {
		t.Fatalf("newest kept day = %s", last)
	}
}

// 多 WAN 时也只取第一个 WAN 口，避免把多条线路的同一天叠加。
func TestApplyIfaceStatDataUsesOnlyPrimaryWAN(t *testing.T) {
	ts := time.Date(2026, 12, 1, 23, 59, 59, 0, time.Local).Unix()
	snapshot := domain.Snapshot{
		Interfaces: []domain.InterfaceSnapshot{
			{ID: "wan1", Name: "wan1", IsWAN: true},
			{ID: "wan2", Name: "wan2", IsWAN: true},
			{ID: "lan1", Name: "lan1"},
		},
	}
	applyIfaceStatData(&snapshot, map[string]any{
		"results": map[string]any{"iface_stat_data": []any{
			map[string]any{"timestamp": ts, "interface": "wan1", "total_upload": "10", "total_download": "100"},
			map[string]any{"timestamp": ts, "interface": "wan2", "total_upload": "20", "total_download": "200"},
			map[string]any{"timestamp": ts, "interface": "lan1", "total_upload": "30", "total_download": "300"},
		}},
	})

	if len(snapshot.Usage.Daily) != 1 {
		t.Fatalf("daily rows = %d, want 1: %+v", len(snapshot.Usage.Daily), snapshot.Usage.Daily)
	}
	if row := snapshot.Usage.Daily[0]; row.Interface != "wan1" || row.Download != 100 || row.Upload != 10 {
		t.Fatalf("row = %+v, want wan1 100/10", row)
	}
}

// 「本月用量」直接用爱快 wan_stat.total；今天的小时桶只累计今天 0 点之后的，
// 昨天的桶不能混进来（否则本月累计会多算将近一天）。
func TestApplyHomepageMonthlyTotalAndTodayBuckets(t *testing.T) {
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).Unix()
	raw := map[string]any{
		"results": map[string]any{
			"wan_stat": map[string]any{
				"interface": "wan1", "isp": "CUCC", "total": 730052171208,
			},
			"wan_traffic_history": map[string]any{
				"points": []any{
					map[string]any{"start_time": todayStart - 3600, "download": 111, "upload": 11},
					map[string]any{"start_time": todayStart, "download": 1000, "upload": 100},
					map[string]any{"start_time": todayStart + 3600, "download": 2000, "upload": 200},
				},
			},
		},
	}
	snapshot := domain.Snapshot{
		Interfaces: []domain.InterfaceSnapshot{{ID: "wan1", Name: "wan1", IsWAN: true}},
	}
	applyHomepage(&snapshot, raw)

	if snapshot.Usage.MonthTotal != 730052171208 {
		t.Fatalf("month total = %d", snapshot.Usage.MonthTotal)
	}
	var today domain.DailyUsage
	found := false
	for _, row := range snapshot.Usage.Daily {
		if row.Day == now.Format("2006-01-02") {
			today = row
			found = true
		}
	}
	if !found {
		t.Fatalf("today row missing: %+v", snapshot.Usage.Daily)
	}
	if today.Download != 3000 || today.Upload != 300 {
		t.Fatalf("today = %+v, want 3000/300", today)
	}
	if snapshot.Usage.MonthDownload != 0 {
		t.Fatalf("MonthDownload should only be filled from the day table, got %d", snapshot.Usage.MonthDownload)
	}
}
