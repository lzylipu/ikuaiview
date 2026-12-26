package collector

import (
	"testing"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func TestPruneRunsOncePerDayAtThreeAM(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 12, day, hour, minute, 0, 0, loc)
	}
	cases := []struct {
		name string
		now  time.Time
		last time.Time
		want bool
	}{
		{"首次启动立刻补跑", at(4, 23, 0), time.Time{}, true},
		{"凌晨 2 点还没到 3 点，昨天的已经跑过", at(5, 2, 0), at(4, 3, 0), false},
		{"凌晨 2 点，昨天那轮没跑", at(5, 2, 0), at(3, 3, 0), true},
		{"刚过 3 点后应执行", at(5, 3, 1), at(4, 3, 0), true},
		{"3 点这一轮已执行过，不再重复", at(5, 3, 30), at(5, 3, 0), false},
		{"白天不应重复执行", at(5, 15, 0), at(5, 3, 0), false},
		{"第二天 3 点后再执行一次", at(6, 3, 5), at(5, 3, 0), true},
	}
	for _, c := range cases {
		if got := pruneDue(c.now, c.last); got != c.want {
			t.Fatalf("%s: pruneDue(%s, %s) = %v, want %v", c.name, c.now, c.last, got, c.want)
		}
	}
}

func TestSnapshotReturnsIndependentSlices(t *testing.T) {
	c := New(nil, nil)
	c.snapshot = domain.Snapshot{
		Interfaces: []domain.InterfaceSnapshot{{ID: "wan1", DNS: []string{"1.1.1.1"}, RxBps: 1}},
		Devices:    []domain.DeviceSnapshot{{IP: "192.168.1.2"}},
		Probes:     []domain.LatencyProbe{{Target: "dns"}},
	}

	got := c.Snapshot()
	got.Interfaces[0].RxBps = 999
	got.Interfaces[0].DNS[0] = "8.8.8.8"
	got.Devices[0].IP = "192.168.1.99"
	got.Probes[0].Target = "changed"

	if c.snapshot.Interfaces[0].RxBps != 1 || c.snapshot.Interfaces[0].DNS[0] != "1.1.1.1" {
		t.Fatalf("Snapshot 暴露了内部接口切片: %+v", c.snapshot.Interfaces[0])
	}
	if c.snapshot.Devices[0].IP != "192.168.1.2" || c.snapshot.Probes[0].Target != "dns" {
		t.Fatal("Snapshot 暴露了内部设备或探针切片")
	}
}

// 实时快照只覆盖速率，其余字段必须保留完整采集时的值。
func TestApplyLiveRatesKeepsOtherFields(t *testing.T) {
	current := []domain.InterfaceSnapshot{
		{ID: "wan1", Name: "wan1", IsWAN: true, IP: "203.0.113.15", ISP: "CUCC", DialTime: "2026-12-05 02:00", RxBps: 1, TxBps: 2},
		{ID: "lan1", Name: "lan1", IP: "192.168.1.1", RxBps: 3, TxBps: 4},
	}
	live := []domain.InterfaceSnapshot{
		{ID: "wan1", Name: "wan1", RxBps: 800_000, TxBps: 1_600_000},
		{ID: "lan1", Name: "lan1", RxBps: 5, TxBps: 6},
	}
	applyLiveRates(current, live)

	if current[0].RxBps != 800_000 || current[0].TxBps != 1_600_000 {
		t.Fatalf("wan1 rates = %d/%d", current[0].RxBps, current[0].TxBps)
	}
	if current[0].IP != "203.0.113.15" || current[0].ISP != "CUCC" || current[0].DialTime != "2026-12-05 02:00" {
		t.Fatalf("wan1 的静态字段被覆盖: %+v", current[0])
	}
	if !current[0].IsWAN {
		t.Fatal("IsWAN 被清掉")
	}
	if current[1].RxBps != 5 || current[1].TxBps != 6 {
		t.Fatalf("lan1 rates = %d/%d", current[1].RxBps, current[1].TxBps)
	}
}
