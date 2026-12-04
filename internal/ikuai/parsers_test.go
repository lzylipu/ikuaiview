package ikuai

import (
	"testing"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func TestParseRatioAcceptsFirmwareVariants(t *testing.T) {
	cases := []struct {
		value any
		want  float64
	}{
		{"15%", 0.15},
		{"15", 0.15},
		{15.0, 0.15},
		{map[string]any{"usage": "8%"}, 0.08},
		{map[string]any{"value": "20"}, 0.20},
	}
	for _, test := range cases {
		got := ParseRatio(test.value)
		if got == nil {
			t.Fatalf("ParseRatio(%#v) returned nil", test.value)
		}
		if *got < test.want-0.0001 || *got > test.want+0.0001 {
			t.Fatalf("ParseRatio(%#v) = %v, want %v", test.value, *got, test.want)
		}
	}
}

func TestParseBytesAcceptsUnitsAndFields(t *testing.T) {
	total := ParseBytes("512 MiB")
	if total == nil || *total != 512*1024*1024 {
		t.Fatalf("unexpected bytes: %#v", total)
	}
	available := ParseBytes(map[string]any{"available": "128MB"})
	if available == nil || *available != 128*1024*1024 {
		t.Fatalf("unexpected available bytes: %#v", available)
	}
}

func TestApplySystemStat(t *testing.T) {
	snapshot := domain.Snapshot{}
	applySystemStat(&snapshot, map[string]any{
		"results": map[string]any{
			"verinfo": map[string]any{"version": "4.3.6", "arch": "x86_64"},
			"cpu":     map[string]any{"cpu0": "10%", "cpu1": "20%"},
			"memory":  map[string]any{"total": "1GB", "available": "512MB"},
			"stream":  map[string]any{"tcp_connect_num": 3, "udp_connect_num": 2},
		},
	})
	if snapshot.System.Version != "4.3.6" || snapshot.System.TotalMemory != 1024*1024*1024 {
		t.Fatalf("unexpected system snapshot: %#v", snapshot.System)
	}
	if snapshot.System.CPULoad < 0.149 || snapshot.System.CPULoad > 0.151 {
		t.Fatalf("unexpected cpu load: %v", snapshot.System.CPULoad)
	}
	if snapshot.Connections.TCP != 3 || snapshot.Connections.UDP != 2 {
		t.Fatalf("unexpected connections: %#v", snapshot.Connections)
	}
}
