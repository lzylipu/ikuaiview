package ikuai

import (
	"testing"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// The fixtures below are trimmed copies of the real responses returned by
// iKuai firmware 4.0.318 on the test device.

func TestRealSysstatCPUAndMemory(t *testing.T) {
	raw := map[string]any{
		"results": map[string]any{
			"verinfo": map[string]any{
				"version": "4.0.318", "verstring": "4.0.318 x64 Build202611301430", "arch": "x86",
			},
			"cpu": []any{"3.48%", "2.02%", "4.90%"},
			"memory": map[string]any{
				"total": 1902812, "available": 1028824, "free": 1020368,
				"cached": 397068, "buffers": 35100, "used": "45%",
			},
			"stream": map[string]any{
				"connect_num": 113, "tcp_connect_num": 63, "udp_connect_num": 49, "icmp_connect_num": 1,
				"upload": 71218, "download": 31076,
			},
			"uptime": 55589,
		},
	}
	snapshot := domain.Snapshot{}
	applySystemStat(&snapshot, raw)

	if snapshot.System.Version != "4.0.318" {
		t.Fatalf("version = %q", snapshot.System.Version)
	}
	if snapshot.System.CPULoad <= 0 {
		t.Fatalf("cpu load = %v", snapshot.System.CPULoad)
	}
	// 3.48 + 2.02 + 4.90 = 10.40 / 3 = 3.4667% (stored as a ratio)
	if snapshot.System.CPULoad < 0.034 || snapshot.System.CPULoad > 0.035 {
		t.Fatalf("unexpected cpu load: %v", snapshot.System.CPULoad)
	}
	// KiB counters are converted to bytes.
	if snapshot.System.TotalMemory != 1902812*1024 {
		t.Fatalf("total memory = %d", snapshot.System.TotalMemory)
	}
	if snapshot.System.FreeMemory != 1028824*1024 {
		t.Fatalf("free memory = %d", snapshot.System.FreeMemory)
	}
	if snapshot.System.UptimeSeconds != 55589 {
		t.Fatalf("uptime = %d", snapshot.System.UptimeSeconds)
	}
	if snapshot.Connections.TCP != 63 || snapshot.Connections.UDP != 49 || snapshot.Connections.ICMP != 1 {
		t.Fatalf("connections = %+v", snapshot.Connections)
	}
}

func TestRealMonitorIfaceRates(t *testing.T) {
	raw := map[string]any{
		"results": map[string]any{
			"iface_stream": []any{
				map[string]any{
					"interface": "wan1", "ip_addr": "203.0.113.15",
					"upload": 88463, "download": 33997,
					"total_up": 4031562513, "total_down": 56503715614,
				},
				map[string]any{
					"interface": "lan1", "ip_addr": "192.168.1.1",
					"upload": 117658, "download": 75991,
				},
			},
		},
	}
	snapshot := domain.Snapshot{}
	applyInterfaces(&snapshot, raw)
	if len(snapshot.Interfaces) != 2 {
		t.Fatalf("interfaces = %d", len(snapshot.Interfaces))
	}
	wan := snapshot.Interfaces[0]
	if !wan.IsWAN || wan.Type != "pppoe-out" {
		t.Fatalf("wan flags = %+v", wan)
	}
	// bytes/s -> bits/s
	if wan.RxBps != 33997*8 || wan.TxBps != 88463*8 {
		t.Fatalf("wan rates = %+v", wan)
	}
	if snapshot.Interfaces[1].Type != "ether" || snapshot.Interfaces[1].IsWAN {
		t.Fatalf("lan flags = %+v", snapshot.Interfaces[1])
	}
}

func TestRealMonitorLanipDevices(t *testing.T) {
	raw := map[string]any{
		"results": map[string]any{
			"data": []any{
				map[string]any{
					"ip_addr": "192.168.1.7", "mac": "bc:24:11:00:00:01", "termname": "openwrt-lan",
					"client_type": "Unknown", "download": 5215, "upload": 759,
					"total_down": 47688556245, "total_up": 202587842, "connect_num": 7,
				},
			},
		},
	}
	snapshot := domain.Snapshot{}
	applyDevices(&snapshot, raw)
	if len(snapshot.Devices) != 1 {
		t.Fatalf("devices = %d", len(snapshot.Devices))
	}
	device := snapshot.Devices[0]
	if device.Name != "openwrt-lan" || device.Connections != 7 {
		t.Fatalf("device = %+v", device)
	}
	if device.RxBps != 5215*8 || device.TxBps != 759*8 {
		t.Fatalf("device rates = %+v", device)
	}
}

func TestRealHomepageWANMetadata(t *testing.T) {
	raw := map[string]any{
		"results": map[string]any{
			"wan_stat": map[string]any{
				"interface": "wan1", "parent_interface": "wan1",
				"ip_addr": "203.0.113.15", "gateway": "203.0.113.1",
				"internet": "PPPOE", "isp": "CUCC", "result": "success",
				"errmsg": "线路检测成功", "online_time": "30844",
				"total": 527897461602, "dns1": "202.102.224.68", "dns2": "202.102.227.68",
			},
			"wan_traffic_total": map[string]any{
				"upload": 15356506256, "download": 95601161161, "total": 110957667417,
			},
		},
	}
	snapshot := domain.Snapshot{
		Interfaces: []domain.InterfaceSnapshot{{ID: "wan1", Name: "wan1", IsWAN: true, WANName: "wan1"}},
	}
	applyHomepage(&snapshot, raw)

	wan := snapshot.Interfaces[0]
	if wan.Gateway != "203.0.113.1" || wan.ISP != "CUCC" || wan.Internet != "PPPOE" {
		t.Fatalf("wan metadata = %+v", wan)
	}
	if wan.LineStatus != "success" || wan.DialSeconds != 30844 {
		t.Fatalf("wan line = %+v", wan)
	}
	if len(wan.DNS) != 2 || wan.DNS[0] != "202.102.224.68" {
		t.Fatalf("wan dns = %v", wan.DNS)
	}
	if snapshot.Usage.TotalDownload != 95601161161 || snapshot.Usage.TotalUpload != 15356506256 {
		t.Fatalf("usage = %+v", snapshot.Usage)
	}
	if snapshot.Usage.ISP != "CUCC" {
		t.Fatalf("usage isp = %q", snapshot.Usage.ISP)
	}
}
