package ikuai

import (
	"testing"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func TestParseDeviceIdentities(t *testing.T) {
	raw := map[string]any{
		"code": 0,
		"results": map[string]any{
			"total": 3,
			"data": []any{
				map[string]any{"ip_addr": "192.168.1.2", "mac": "00:E0:4C:69:B8:9E", "termname": "群晖", "hostname": "LZY"},
				// 没有 termname 时用 hostname
				map[string]any{"ip_addr": "192.168.1.30", "mac": "88:56:a6:7d:c2:ec", "termname": "", "hostname": "esp32c3-7DC2EC"},
				// 既没名字也没 IP 的行要丢掉
				map[string]any{"ip_addr": "", "mac": "aa:bb:cc:dd:ee:ff", "termname": "幽灵"},
				map[string]any{"ip_addr": "192.168.1.99", "mac": "aa:bb:cc:dd:ee:ff"},
			},
		},
	}
	got := parseIdentityRows(raw)
	if len(got) != 3 {
		t.Fatalf("identities = %d, want 3: %+v", len(got), got)
	}
	if got[0].IP != "192.168.1.2" || got[0].Name != "群晖" || got[0].MAC != "00:e0:4c:69:b8:9e" {
		t.Fatalf("first identity = %+v", got[0])
	}
	if got[1].Name != "esp32c3-7DC2EC" {
		t.Fatalf("hostname fallback failed: %+v", got[1])
	}
	// 只有 MAC、没有名字的行也要保留：MAC 仍然能纠正网桥 MAC 串号的问题
	if got[2].IP != "192.168.1.99" || got[2].MAC != "aa:bb:cc:dd:ee:ff" || got[2].Name != "" {
		t.Fatalf("mac-only row lost: %+v", got[2])
	}
}

func TestApplyDeviceIdentitiesOverridesBridgeMAC(t *testing.T) {
	snapshot := &domain.Snapshot{Devices: []domain.DeviceSnapshot{
		// 旁路由网桥 MAC 被三台终端共用，名字也都被写成 openwrt-lan
		{IP: "192.168.1.2", MAC: "bc:24:11:00:00:01", Name: "openwrt-lan", RxBytes: 100},
		{IP: "192.168.1.9", MAC: "bc:24:11:00:00:01", Name: "openwrt-lan", RxBytes: 200},
		{IP: "192.168.1.77", MAC: "bc:24:11:00:00:01", Name: "openwrt-lan", RxBytes: 50},
	}}
	identities := []domain.DeviceIdentity{
		{IP: "192.168.1.2", MAC: "00:e0:4c:69:b8:9e", Name: "群晖"},
		{IP: "192.168.1.9", MAC: "bc:24:11:aa:bb:cc", Name: "NAS"},
	}
	ApplyDeviceIdentities(snapshot, identities)

	if snapshot.Devices[0].Name != "群晖" || snapshot.Devices[0].MAC != "00:e0:4c:69:b8:9e" {
		t.Fatalf("device 0 = %+v", snapshot.Devices[0])
	}
	if snapshot.Devices[1].Name != "NAS" || snapshot.Devices[1].MAC != "bc:24:11:aa:bb:cc" {
		t.Fatalf("device 1 = %+v", snapshot.Devices[1])
	}
	// 租约表里没有的 IP 保持原样，由实时数据兜底
	if snapshot.Devices[2].Name != "openwrt-lan" || snapshot.Devices[2].MAC != "bc:24:11:00:00:01" {
		t.Fatalf("device 2 should be untouched: %+v", snapshot.Devices[2])
	}
	// 流量数据不能被身份覆盖影响
	if snapshot.Devices[0].RxBytes != 100 {
		t.Fatalf("rx bytes lost: %+v", snapshot.Devices[0])
	}
}
