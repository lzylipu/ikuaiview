package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func TestSaveAndQueryTraffic(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "ikuaiview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	snapshot := domain.Snapshot{
		CollectedAt: now,
		Collection:  domain.CollectionState{Source: "ikuai_api"},
		System:      domain.SystemSnapshot{CPULoad: 0.25, TotalMemory: 1024, FreeMemory: 512},
		Interfaces:  []domain.InterfaceSnapshot{{ID: "wan1", Name: "wan1", RxBps: 1000, TxBps: 500}},
		Devices:     []domain.DeviceSnapshot{{IP: "192.168.1.2", MAC: "aa:bb:cc:dd:ee:ff"}},
	}
	if err := store.SaveSnapshot(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	points, err := store.Traffic(context.Background(), "wan1", now.Add(-time.Hour).UnixMilli(), now.Add(time.Hour).UnixMilli(), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].DownloadBps != 1000 || points[0].UploadBps != 500 {
		t.Fatalf("unexpected points: %#v", points)
	}
}

func TestTrafficUsesBucketPeak(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "ikuaiview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Now().Truncate(time.Hour)
	for index, rate := range []uint64{100, 900, 300} {
		snapshot := domain.Snapshot{
			CollectedAt: base.Add(time.Duration(index) * time.Second),
			Collection:  domain.CollectionState{Source: "ikuai_api"},
			Interfaces:  []domain.InterfaceSnapshot{{ID: "wan1", RxBps: rate, TxBps: rate / 2}},
		}
		if err := store.SaveSnapshot(context.Background(), snapshot); err != nil {
			t.Fatal(err)
		}
	}
	points, err := store.Traffic(context.Background(), "wan1", base.UnixMilli(), base.Add(time.Hour).UnixMilli(), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].DownloadBps != 900 || points[0].UploadBps != 450 {
		t.Fatalf("expected peak bucket, got %#v", points)
	}
}

func TestGapsAreRecordedAndPruned(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "ikuaiview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UnixMilli()
	if err := store.RecordGap(context.Background(), "wan1", now-30_000, now, "collection_failed"); err != nil {
		t.Fatal(err)
	}
	gaps, err := store.Gaps(context.Background(), "wan1", now-60_000, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 1 || gaps[0].Reason != "collection_failed" {
		t.Fatalf("unexpected gaps: %#v", gaps)
	}
}

// 查询起点落在桶中间时，首个部分桶里的样本不能被丢弃：
// 样本时间戳在 [startMS, endMS] 内，只是桶起点（向下取整）早于 startMS。
func TestTrafficKeepsFirstPartialBucket(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "ikuaiview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Now().Truncate(time.Hour)
	snapshot := domain.Snapshot{
		CollectedAt: base.Add(5 * time.Second),
		Interfaces:  []domain.InterfaceSnapshot{{ID: "wan1", RxBps: 900, TxBps: 450}},
	}
	if err := store.SaveSnapshot(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	points, err := store.Traffic(context.Background(), "wan1",
		base.Add(2*time.Second).UnixMilli(), base.Add(time.Hour).UnixMilli(), 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].DownloadBps != 900 || points[0].UploadBps != 450 {
		t.Fatalf("expected first partial bucket to be kept, got %#v", points)
	}
	if points[0].TimestampMS != base.UnixMilli() {
		t.Fatalf("expected epoch-aligned bucket start %d, got %d", base.UnixMilli(), points[0].TimestampMS)
	}
}
