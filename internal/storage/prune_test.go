package storage

import (
	"context"
	"testing"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func insertInterfaceSample(t *testing.T, store *Store, ts time.Time, rx, tx uint64) {
	t.Helper()
	_, err := store.db.Exec(`INSERT OR REPLACE INTO interface_samples
		(ts_ms,interface_id,rx_bps,tx_bps,rx_bytes,tx_bytes) VALUES(?,?,?,?,?,?)`,
		ts.UnixMilli(), "wan1", rx, tx, rx*10, tx*10)
	if err != nil {
		t.Fatalf("insert sample: %v", err)
	}
}

func TestPruneKeepsSamplesInsideWindow(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	now := time.Now()
	for i := 0; i < 5; i++ {
		insertInterfaceSample(t, store, now.Add(-72*time.Hour).Add(time.Duration(i)*time.Minute), 100, 50)
	}
	recent := now.Add(-time.Hour)
	insertInterfaceSample(t, store, recent, 200, 60)

	result, err := store.Prune(ctx)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if result.RawDeleted != 5 {
		t.Fatalf("raw_deleted = %d, want 5", result.RawDeleted)
	}

	points, err := store.Traffic(ctx, "wan1", now.Add(-48*time.Hour).UnixMilli(), now.UnixMilli(), 60_000)
	if err != nil {
		t.Fatalf("traffic: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("points = %d, want 1", len(points))
	}
	if points[0].DownloadBps != 200 || points[0].UploadBps != 60 {
		t.Fatalf("unexpected point: %+v", points[0])
	}
}

func TestRetentionCutoffAlignsToCalendarDays(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	// 4 号 03:00 清理 → 起点 2 号 00:00，保留 2 号、3 号和今天 3 小时（≈51 小时）
	now := time.Date(2026, 12, 4, 3, 0, 0, 0, loc)
	cutoff := RetentionCutoff(now).In(loc)
	want := time.Date(2026, 12, 2, 0, 0, 0, 0, loc)
	if !cutoff.Equal(want) {
		t.Fatalf("cutoff = %s, want %s", cutoff, want)
	}
	if hours := now.Sub(cutoff).Hours(); hours < 50 || hours > 52 {
		t.Fatalf("retained window = %.1fh, want ~51h", hours)
	}
	// 5 号 03:00 再清一次，起点推到 3 号 00:00
	next := RetentionCutoff(now.AddDate(0, 0, 1)).In(loc)
	if !next.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, loc)) {
		t.Fatalf("next cutoff = %s", next)
	}
}

func TestNextPruneAtIsNextThreeAM(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	cases := []struct {
		now  time.Time
		want time.Time
	}{
		{time.Date(2026, 12, 4, 1, 0, 0, 0, loc), time.Date(2026, 12, 4, 3, 0, 0, 0, loc)},
		{time.Date(2026, 12, 4, 4, 0, 0, 0, loc), time.Date(2026, 12, 5, 3, 0, 0, 0, loc)},
		{time.Date(2026, 12, 4, 23, 59, 0, 0, loc), time.Date(2026, 12, 5, 3, 0, 0, 0, loc)},
	}
	for _, c := range cases {
		if got := NextPruneAt(c.now).In(loc); !got.Equal(c.want) {
			t.Fatalf("NextPruneAt(%s) = %s, want %s", c.now, got, c.want)
		}
	}
}

func TestSaveSnapshotWritesOnlyInterfaceRows(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	snapshot := domain.Snapshot{
		CollectedAt: time.Now(),
		Interfaces:  []domain.InterfaceSnapshot{{ID: "wan1", RxBps: 1000, TxBps: 500}},
		Devices:     []domain.DeviceSnapshot{{IP: "192.168.1.9", Name: "NAS"}},
	}
	if err := store.SaveSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("save: %v", err)
	}
	counts, err := store.Counts(ctx)
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if counts["interface_samples"] != 1 {
		t.Fatalf("interface_samples = %d, want 1", counts["interface_samples"])
	}
	for _, table := range []string{"system_samples", "device_samples", "isp_samples", "traffic_rollups"} {
		var name string
		if err := store.db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err == nil {
			t.Fatalf("obsolete table %s still exists", table)
		}
	}
}

func TestDeviceIdentityCache(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	rows := []domain.DeviceIdentity{
		{IP: "192.168.1.2", MAC: "00:e0:4c:69:b8:9e", Name: "群晖", Hostname: "LZY"},
		{IP: "192.168.1.9", MAC: "bc:24:11:aa:bb:cc", Name: "NAS"},
	}
	if err := store.SaveDeviceIdentities(ctx, rows); err != nil {
		t.Fatalf("save: %v", err)
	}
	// 重写同一 IP 时应该覆盖而不是新增一行
	if err := store.SaveDeviceIdentities(ctx, []domain.DeviceIdentity{{IP: "192.168.1.2", MAC: "aa:bb:cc:dd:ee:ff", Name: "群晖新"}}); err != nil {
		t.Fatalf("resave: %v", err)
	}
	// 空结果不能把缓存清空
	if err := store.SaveDeviceIdentities(ctx, nil); err != nil {
		t.Fatalf("empty save: %v", err)
	}
	loaded, err := store.DeviceIdentities(ctx)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("identities = %d, want 2", len(loaded))
	}
	for _, item := range loaded {
		if item.IP == "192.168.1.2" && (item.Name != "群晖新" || item.MAC != "aa:bb:cc:dd:ee:ff") {
			t.Fatalf("identity not updated: %+v", item)
		}
	}
}

func TestDeviceOverrideLifecycle(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	name := "客厅电视"
	kind := "电视"
	if err := store.SetDeviceOverride(ctx, "AA:BB:CC:DD:EE:FF", &name, &kind); err != nil {
		t.Fatalf("set: %v", err)
	}
	overrides, err := store.OverrideMap(ctx)
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	item, ok := overrides["aa:bb:cc:dd:ee:ff"]
	if !ok || item.CustomName == nil || *item.CustomName != "客厅电视" {
		t.Fatalf("override not stored: %+v", overrides)
	}
	if err := store.SetDeviceOverride(ctx, "aa:bb:cc:dd:ee:ff", nil, nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	overrides, _ = store.OverrideMap(ctx)
	if len(overrides) != 0 {
		t.Fatalf("override not removed: %+v", overrides)
	}
}
