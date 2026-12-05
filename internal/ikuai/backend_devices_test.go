package ikuai

import (
	"testing"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func TestDedupeDevicesMergesSameIP(t *testing.T) {
	devices := []domain.DeviceSnapshot{
		{IP: "192.168.1.9", MAC: "aa", Name: "", RxBytes: 10, TxBytes: 5},
		{IP: "192.168.1.9", MAC: "", Name: "NAS", RxBytes: 200, TxBytes: 50},
		{IP: "192.168.1.8", MAC: "bb", Name: "测试机", RxBytes: 1, TxBytes: 1},
	}
	merged := dedupeDevices(devices)
	if len(merged) != 2 {
		t.Fatalf("expected 2 devices, got %d: %+v", len(merged), merged)
	}
	if merged[0].Name != "NAS" {
		t.Fatalf("expected name from the larger row, got %q", merged[0].Name)
	}
	if merged[0].MAC != "aa" {
		t.Fatalf("expected MAC carried over, got %q", merged[0].MAC)
	}
	if merged[1].IP != "192.168.1.8" {
		t.Fatalf("unexpected second device: %+v", merged[1])
	}
}

// PVE/LXC 上的多台终端会共用同一个网桥 MAC，终端信息必须按 IP 落到对应行。
func TestApplyTerminalsMatchesByIPFirst(t *testing.T) {
	snapshot := domain.Snapshot{
		Devices: []domain.DeviceSnapshot{
			{IP: "192.168.1.6", MAC: "bc:24:11:00:00:01", Name: "openwrt-lan"},
			{IP: "192.168.1.9", MAC: "bc:24:11:00:00:01", Name: "openwrt-lan"},
		},
	}
	terminals := []any{
		map[string]any{
			"ip_addr": "192.168.1.9", "mac": "bc:24:11:00:00:01",
			"comment": "NAS", "devtype": "linux", "online_time": float64(3600),
		},
	}
	applyTerminals(&snapshot, terminals)
	if snapshot.Devices[0].Name != "openwrt-lan" {
		t.Fatalf("192.168.1.6 must keep its own name, got %q", snapshot.Devices[0].Name)
	}
	if snapshot.Devices[1].Name != "NAS" {
		t.Fatalf("192.168.1.9 should be renamed by its own terminal row, got %q", snapshot.Devices[1].Name)
	}
	if snapshot.Devices[1].ConnectedSeconds != 3600 {
		t.Fatalf("expected online_time applied, got %d", snapshot.Devices[1].ConnectedSeconds)
	}
}
